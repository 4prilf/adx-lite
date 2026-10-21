package appaccount

import (
	"adx-lite/internal/domain"
	domainaccount "adx-lite/internal/domain/account"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"adx-lite/internal/application"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

// AuthService 负责注册、登录、令牌解析与吊销。
type AuthService struct {
	accounts domainaccount.Repository
	// revoker 是吊销名单。无状态 JWT 本身不能失效，退出登录要靠它。
	// 必需依赖（位置参数）：忘了传就等于"退出登录静默失效"，这是不能接受的。
	revoker application.TokenRevoker
	secret  []byte
	ttl     time.Duration
	now     func() time.Time
}

// NewAuthService 创建认证服务。
func NewAuthService(accounts domainaccount.Repository, revoker application.TokenRevoker, secret string, options ...application.Option) *AuthService {
	o := application.NewOptions(options...)
	return &AuthService{
		accounts: accounts,
		revoker:  revoker,
		secret:   []byte(secret),
		ttl:      o.TokenTTL,
		now:      o.Now,
	}
}

// Register 注册广告主。
func (s *AuthService) Register(ctx context.Context, username string, password string) (*domainaccount.Account, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	if len(username) < 3 || len(username) > 32 {
		return nil, fmt.Errorf("%w: 用户名长度 3-32", application.ErrInvalidInput)
	}
	if len(password) < 8 {
		return nil, application.ErrWeakPassword
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	account := &domainaccount.Account{
		Username:     username,
		PasswordHash: string(hash),
		CreatedAt:    s.now(),
	}
	if err := s.accounts.Create(ctx, account); err != nil {
		if errors.Is(err, domain.ErrDuplicate) {
			return nil, application.ErrUsernameTaken
		}
		return nil, err
	}
	return account, nil
}

// Login 校验密码并签发 JWT。
func (s *AuthService) Login(ctx context.Context, username string, password string) (string, *domainaccount.Account, error) {
	account, err := s.accounts.FindByUsername(ctx, strings.ToLower(strings.TrimSpace(username)))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			// 刻意不区分"用户不存在"和"密码错误"：否则等于给攻击者一个账号枚举接口。
			return "", nil, application.ErrInvalidCredentials
		}
		return "", nil, err
	}
	if err := bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(password)); err != nil {
		return "", nil, application.ErrInvalidCredentials
	}

	now := s.now()
	claims := jwt.RegisteredClaims{
		Subject:   strconv.FormatInt(account.ID, 10),
		Issuer:    "adx-lite",
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(s.ttl)),
		// jti 是令牌的唯一 ID，也是"退出登录"能生效的前提：
		// 服务端不存令牌，只能靠这个 ID 把"某一个令牌"标记为失效。
		ID: newTokenID(),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
	if err != nil {
		return "", nil, err
	}
	return token, account, nil
}

// ExpiresIn 返回令牌有效期（登录响应里的 expires_in 用它）。
func (s *AuthService) ExpiresIn() time.Duration { return s.ttl }

// ParseToken 校验令牌并返回账户 ID。
//
// 三步：验签（含算法白名单与 exp）→ 解析 Subject → **查吊销名单**。
// 第三步是"退出登录"能立即生效的原因；它只查"已吊销"的少数 jti，
// 正常情况下名单是空的，成本就是一次 EXISTS。
func (s *AuthService) ParseToken(ctx context.Context, raw string) (int64, error) {
	claims, err := s.parseClaims(raw)
	if err != nil {
		return 0, err
	}
	// 吊销检查：没有被吊销的令牌（绝大多数）不受影响。
	if claims.ID != "" {
		revoked, revokeErr := s.revoker.IsRevoked(ctx, claims.ID)
		if revokeErr != nil {
			// 吊销名单读不到时**拒绝**：与预算/频控的"读失败放行"相反。
			// 理由不同：那边放行是"宁可少赚"，这边放行是"让已退出的令牌继续可用"，
			// 属于安全降级方向错误，所以选择失败关闭（fail closed）。
			return 0, application.ErrInvalidCredentials
		}
		if revoked {
			return 0, application.ErrInvalidCredentials
		}
	}
	accountID, err := strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil {
		return 0, application.ErrInvalidCredentials
	}
	return accountID, nil
}

// Logout 把当前令牌加入吊销名单（退出登录）。
//
// 为什么需要它：JWT 是自包含的，服务端没有"会话"可删——所谓退出登录，
// 只能是"记住这个令牌已作废"，让后续请求被 ParseToken 拒绝。
//
// 两个细节：
//   - 名单 TTL 取**剩余有效期**（exp - now），不是完��� TTL：过了 exp 的令牌本来就无效，
//     再记就是浪费；而且这样名单不会无限增长。
//   - 已过期的令牌直接返回成功（幂等）：退出登录不需要"令牌还有效"这个前提，
//     用户点两次退出、或令牌刚过期，都不该报错。
func (s *AuthService) Logout(ctx context.Context, raw string) error {
	claims, err := s.parseClaims(raw)
	if err != nil {
		// 令牌本身就无效（签名错/过期）：对调用方来说"已经退出了"，按幂等处理。
		return nil
	}
	if claims.ID == "" {
		return nil
	}
	ttl := time.Until(claims.ExpiresAt.Time)
	if ttl <= 0 {
		return nil
	}
	return s.revoker.Revoke(ctx, claims.ID, ttl)
}

// parseClaims 是 ParseToken 与 Logout 共用的"验签 + 解出声明"。
func (s *AuthService) parseClaims(raw string) (*jwt.RegisteredClaims, error) {
	claims := &jwt.RegisteredClaims{}
	// 显式限定签名算法：不限定的话，攻击者可以把 alg 改成 none 或换算法绕过校验。
	token, err := jwt.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) {
		return s.secret, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	if err != nil || !token.Valid {
		return nil, application.ErrInvalidCredentials
	}
	return claims, nil
}

// newTokenID 生成 jti（令牌唯一 ID）。
//
// 用 crypto/rand 而不是自增：jti 只是"吊销名单的键"，不需要可预测或有序，
// 而随机值不会泄漏"系统一共签发过多少令牌"。
func newTokenID() string {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(buffer)
}

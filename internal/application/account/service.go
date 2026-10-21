package appaccount

import (
	"adx-lite/internal/domain"
	domainaccount "adx-lite/internal/domain/account"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"adx-lite/internal/application"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

// AuthService 负责注册、登录与令牌解析。
type AuthService struct {
	accounts domainaccount.Repository
	secret   []byte
	ttl      time.Duration
	now      func() time.Time
}

// NewAuthService 创建认证服务。
func NewAuthService(accounts domainaccount.Repository, secret string, options ...application.Option) *AuthService {
	o := application.NewOptions(options...)
	return &AuthService{
		accounts: accounts,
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
func (s *AuthService) ParseToken(raw string) (int64, error) {
	claims := &jwt.RegisteredClaims{}
	// 显式限定签名算法：不限定的话，攻击者可以把 alg 改成 none 或换算法绕过校验。
	token, err := jwt.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) {
		return s.secret, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	if err != nil || !token.Valid {
		return 0, application.ErrInvalidCredentials
	}
	accountID, err := strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil {
		return 0, application.ErrInvalidCredentials
	}
	return accountID, nil
}

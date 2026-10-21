// Package middleware 是 HTTP 的横切关注点（日志、CORS、鉴权）。
//
// 为什么放在 infra 而不是 httpapi：
// 中间件不是业务接口的一部分，而是**传输层的基础设施**——它和 Redis 客户端、
// 数据库连接一样，是"替所有请求做同一件事"的适配层代码。放到 infra 后，
// httpapi 里只剩"业务端点"，读 handler 文件不会被 Recovery/CORS/日志淹没。
//
// 代价要说清楚：infra 因此认识了 gin（一种交付技术）。这在本项目是可接受的取舍，
// 因为 infra 本来就是"具体技术"的落点（gorm、redis、kafka 同理）。
// 如果以后要支持第二种传输协议，把 gin 相关部分再拆到 infra/httpmw 即可。
package middleware

import (
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// AccountIDKey 是放进 gin.Context 的键名。
// 用常量而不是散落的字符串字面量：写错键名是这类代码最常见的 bug。
const AccountIDKey = "accountID"

// RawTokenKey 是原始令牌在 gin.Context 里的键名。
//
// 为什么中间件要把它放进 context：退出登录需要拿到 token 本体（才能读出 jti 去吊销）。
// 只放 accountID 不够——同一个账户可能有多个令牌，退出登录只该吊销"当前这一个"。
const RawTokenKey = "rawToken"

// TokenParser 是鉴权中间件需要的能力（端口）。
//
// 只声明"解析令牌"这一个方法，而不是直接依赖 *appaccount.AuthService：
// 这样 infra 不 import application/service，依赖方向保持"外层 → 内层"，
// 同时测试里塞一个假解析器就能覆盖中间件的全部逻辑。
//
// 带 ctx 是因为实现方要查吊销名单（Redis）——这是"无状态 JWT 想支持退出登录"
// 必付的成本：每次鉴权多一次 EXISTS。
type TokenParser interface {
	ParseToken(ctx context.Context, token string) (int64, error)
}

// Auth 是**装饰器（中间件）**：在业务 handler 之前完成鉴权。
//
// 好处是"鉴权"这件事只写一次、只测一次，所有需要登录的路由自动获得，
// handler 里不再出现任何 token 解析代码。
func Auth(parser TokenParser) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "缺少 Bearer 令牌"})
			return
		}
		raw := strings.TrimPrefix(header, "Bearer ")
		accountID, err := parser.ParseToken(c.Request.Context(), raw)
		if err != nil {
			// 注意：令牌被吊销也走这条分支——对外仍是"无效或已过期"，
			// 不告诉调用方"你的令牌是被登出掉的"（那是无用的信息泄露）。
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "令牌无效或已过期"})
			return
		}
		c.Set(AccountIDKey, accountID)
		c.Set(RawTokenKey, raw)
		c.Next()
	}
}

// AccountID 取出当前登录账户（只有经过 Auth 的路由才有）。
func AccountID(c *gin.Context) int64 {
	value, exists := c.Get(AccountIDKey)
	if !exists {
		return 0
	}
	id, _ := value.(int64)
	return id
}

// RawToken 取出当前请求携带的原始令牌（退出登录用）。
func RawToken(c *gin.Context) string {
	value, exists := c.Get(RawTokenKey)
	if !exists {
		return ""
	}
	token, _ := value.(string)
	return token
}

// RequestLog 记录每个请求的耗时。
//
// 生产环境应该用结构化日志（zap/slog）并接入 trace id；
// 这里保持简单，但它演示了"横切关注点用中间件"的用法。
func RequestLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		log.Printf("[http] %s %s -> %d in %s", c.Request.Method, c.Request.URL.Path,
			c.Writer.Status(), time.Since(start).Round(time.Microsecond))
	}
}

// CORS 允许浏览器直连（本地开发/演示用）。
//
// 注意：这里放开 * 只是为了让演示页面能跑，生产环境必须白名单。
func CORS() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PATCH, OPTIONS")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

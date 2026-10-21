package middleware_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"adx-lite/internal/infra/middleware"
)

// fakeParser 满足 middleware.TokenParser —— 这正是"端口"的价值：
// 中间件测试不需要 service、不需要 JWT 密钥、不需要时钟。
type fakeParser struct {
	accountID int64
	err       error
}

func (f fakeParser) ParseToken(_ context.Context, token string) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	return f.accountID, nil
}

func newEngine(parser middleware.TokenParser) *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/me", middleware.Auth(parser), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"account_id": middleware.AccountID(c)})
	})
	// 不挂鉴权的路由：AccountID 应该返回 0 而不是 panic。
	engine.GET("/public", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"account_id": middleware.AccountID(c)})
	})
	return engine
}

func do(engine *gin.Engine, path string, header string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, path, nil)
	if header != "" {
		request.Header.Set("Authorization", header)
	}
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	return recorder
}

func TestAuthRejectsMissingOrBadToken(t *testing.T) {
	engine := newEngine(fakeParser{accountID: 42})

	if got := do(engine, "/me", "").Code; got != http.StatusUnauthorized {
		t.Fatalf("缺少 Authorization 应 401，实际 %d", got)
	}
	if got := do(engine, "/me", "Basic abc").Code; got != http.StatusUnauthorized {
		t.Fatalf("非 Bearer 方案应 401，实际 %d", got)
	}

	broken := newEngine(fakeParser{err: errors.New("expired")})
	if got := do(broken, "/me", "Bearer whatever").Code; got != http.StatusUnauthorized {
		t.Fatalf("解析失败应 401，实际 %d", got)
	}
}

func TestAuthInjectsAccountID(t *testing.T) {
	engine := newEngine(fakeParser{accountID: 42})
	recorder := do(engine, "/me", "Bearer good-token")
	if recorder.Code != http.StatusOK {
		t.Fatalf("应 200，实际 %d", recorder.Code)
	}
	if body := recorder.Body.String(); body != `{"account_id":42}` {
		t.Fatalf("账户 ID 没被注入，实际 %s", body)
	}
}

// 未经过 Auth 的路由读到 0：调用方据此拒绝，而不是拿到一个随机值。
func TestAccountIDWithoutAuthIsZero(t *testing.T) {
	engine := newEngine(fakeParser{accountID: 42})
	recorder := do(engine, "/public", "")
	if body := recorder.Body.String(); body != `{"account_id":0}` {
		t.Fatalf("未鉴权路由的账户 ID 应为 0，实际 %s", body)
	}
}

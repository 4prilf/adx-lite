// Package account 是账户相关的 HTTP 端点：注册、登录。
//
// 每个资源一个子包（account/ad/delivery/report），包内 dto.go 放契约、
// handler.go 放执行。这样改一个接口只需要打开一个目录。
package account

import (
	"net/http"

	"github.com/gin-gonic/gin"

	appaccount "adx-lite/internal/application/account"
	"adx-lite/internal/infra/middleware"
	"adx-lite/internal/interfaces/http/respond"
)

// Handler 只持有它需要的那个 service——不需要的依赖就不要传进来。
type Handler struct {
	auth *appaccount.AuthService
}

// New 创建账户端点。
func New(auth *appaccount.AuthService) *Handler {
	return &Handler{auth: auth}
}

// Register 注册广告主。
func (h *Handler) Register(c *gin.Context) {
	var request registerRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		respond.BadRequest(c, "请求体格式错误")
		return
	}
	account, err := h.auth.Register(c.Request.Context(), request.Username, request.Password)
	if err != nil {
		respond.Failure(c, err)
		return
	}
	c.JSON(http.StatusCreated, accountResponse{
		ID:         account.ID,
		Username:   account.Username,
		BalanceFen: account.BalanceFen,
	})
}

// Login 登录并返回 JWT。
func (h *Handler) Login(c *gin.Context) {
	var request loginRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		respond.BadRequest(c, "请求体格式错误")
		return
	}
	token, account, err := h.auth.Login(c.Request.Context(), request.Username, request.Password)
	if err != nil {
		respond.Failure(c, err)
		return
	}
	c.JSON(http.StatusOK, loginResponse{
		AccessToken: token,
		TokenType:   "Bearer",
		ExpiresIn:   int(h.auth.ExpiresIn().Seconds()),
		Account:     accountBrief{ID: account.ID, Username: account.Username},
	})
}

// Logout 退出登录：把当前令牌加入吊销名单。
//
// 为什么需要这个端点：JWT 是自包含的，服务端不存令牌，所以"退出登录"没法靠删会话实现。
// 做法是记住"这个令牌已作废"（jti + Redis 名单），让后续携带它的请求被 ParseToken 拒绝。
//
// 三个语义选择：
//   - 挂在 authed 组：退出登录的前提是"你确实是这个令牌的持有者"；
//   - 返回 204 No Content：没有响应体可言；
//   - **幂等**：重复退出、令牌刚好过期、令牌已被吊销，一律 204——客户端不必因此报错。
func (h *Handler) Logout(c *gin.Context) {
	// 令牌已由中间件验签并放进 context；这里只负责吊销，不重复鉴权。
	raw := middleware.RawToken(c)
	if err := h.auth.Logout(c.Request.Context(), raw); err != nil {
		respond.Failure(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

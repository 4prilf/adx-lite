// Package account 是账户相关的 HTTP 端点：注册、登录。
//
// 每个资源一个子包（account/ad/delivery/report），包内 dto.go 放契约、
// handler.go 放执行。这样改一个接口只需要打开一个目录。
package account

import (
	"net/http"

	"github.com/gin-gonic/gin"

	appaccount "adx-lite/internal/application/account"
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

// Package delivery 是投放与点击端点。
//
// 这两个接口不挂 JWT：它们由媒体/客户端调用（真实系统会用内网或媒体签名），
// 而点击链路天生是公开的。路由分组在 router 里表达，这里只管翻译。
package delivery

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"adx-lite/internal/application"
	appdelivery "adx-lite/internal/application/delivery"
	"adx-lite/internal/interfaces/http/respond"
)

// Handler 只持有投放服务。
type Handler struct {
	delivery *appdelivery.DeliveryService
	now      func() time.Time
}

// New 创建投放端点。
func New(delivery *appdelivery.DeliveryService, options ...Option) *Handler {
	h := &Handler{delivery: delivery, now: func() time.Time { return time.Now().UTC() }}
	for _, option := range options {
		option(h)
	}
	return h
}

// Option 是构造选项（测试注入固定时钟）。
type Option func(*Handler)

// WithClock 注入时钟。
func WithClock(now func() time.Time) Option {
	return func(h *Handler) { h.now = now }
}

// Select 处理一次广告请求。
//
// 没有广告可投时返回 200 + filled=false：空结果是正常业务结果，
// 用 404 或 5xx 会让监控把它算成错误率。
func (h *Handler) Select(c *gin.Context) {
	var request selectRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		respond.BadRequest(c, "city 必填")
		return
	}
	result, err := h.delivery.Select(c.Request.Context(), appdelivery.Request{
		UserID: request.UserID,
		City:   request.City,
		Device: request.Device,
		Now:    h.now(),
	})
	if err != nil {
		if errors.Is(err, application.ErrNoAdFill) {
			// 把过滤原因一起返回：调用方（和排查的人）能立刻看到
			// 是"没广告在投"还是"地域/预算/频控把它拦掉了"。
			skipped := map[string]int{}
			if result != nil {
				skipped = result.Skipped
			}
			c.JSON(http.StatusOK, noFillResponse{Filled: false, Skipped: skipped})
			return
		}
		respond.Failure(c, err)
		return
	}
	c.JSON(http.StatusOK, selectResponse{
		Filled:     true,
		AdID:       result.AdID,
		Title:      result.Title,
		LandingURL: result.LandingURL,
		ClickURL:   result.ClickURL,
		PriceFen:   result.PriceFen,
		ChargeFen:  result.ChargeFen,
		BidType:    string(result.BidType),
		Score:      result.Score,
		Skipped:    result.Skipped,
	})
}

// Click 处理点击：记录事件后 302 跳转到落地页。
//
// 302 而不是 200 + 前端跳转：少一次渲染，且落地页的 referer 能带上本站信息
// （有些广告主的统计依赖它）。
func (h *Handler) Click(c *gin.Context) {
	clickID := c.Query("click_id")
	if clickID == "" {
		respond.BadRequest(c, "缺少 click_id")
		return
	}
	token, _, err := h.delivery.Click(c.Request.Context(), clickID)
	if err != nil {
		// 凭证无效/过期：给广告主一个可读的提示，而不是 404 空白页。
		c.String(http.StatusGone, "广告链接已失效")
		return
	}
	c.Redirect(http.StatusFound, token.LandingURL)
}

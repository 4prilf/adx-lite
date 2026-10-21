// Package router 装配 HTTP 路由：把各资源端点挂到路径上，并选择中间件。
//
// 它是 HTTP 这一侧的"组合根"：只有它同时认识所有资源包与中间件，
// 资源包之间互不引用。命令入口（cmd/server）只调这一个函数。
package router

import (
	"net/http"

	"github.com/gin-gonic/gin"

	appaccount "adx-lite/internal/application/account"
	appad "adx-lite/internal/application/ad"
	appdelivery "adx-lite/internal/application/delivery"
	appreport "adx-lite/internal/application/report"
	"adx-lite/internal/infra/middleware"
	"adx-lite/internal/interfaces/http/account"
	"adx-lite/internal/interfaces/http/ad"
	"adx-lite/internal/interfaces/http/delivery"
	"adx-lite/internal/interfaces/http/report"
)

// New 组装完整的 HTTP 引擎。
func New(
	auth *appaccount.AuthService,
	ads *appad.AdService,
	deliverySvc *appdelivery.DeliveryService,
	reports *appreport.ReportService,
) *gin.Engine {
	engine := gin.New()
	// 顺序有语义：Recovery 必须最外层，否则 panic 没人接。
	engine.Use(gin.Recovery(), middleware.RequestLog(), middleware.CORS())

	engine.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	// 公开接口：注册与登录。
	accountHandler := account.New(auth)
	public := engine.Group("/api/v1")
	{
		public.POST("/accounts", accountHandler.Register)
		public.POST("/sessions", accountHandler.Login)
	}

	// 需要登录的接口（广告主后台）。
	authed := engine.Group("/api/v1", middleware.Auth(auth))
	{
		adHandler := ad.New(ads)
		authed.POST("/ads", adHandler.CreateAd)
		authed.GET("/ads", adHandler.ListAds)
		authed.GET("/ads/:id", adHandler.GetAd)
		authed.POST("/ads/:id/status", adHandler.SetAdStatus)
		// 报表：只有"今天"（service 里用当前时钟算自然日边界，没有 date 参数）。
		// 数据来自 events 表，而 events 是 worker 异步落库的 —— 所以这里读到的是**最终一致**的结果。
		authed.GET("/ads/:id/report", report.New(reports).Report)

		// 退出登录：把当前令牌的 jti 写进吊销名单，之后携带它的请求即被 401。
		// 为什么挂在 authed 组而不是公开组：必须先证明"你持有这个令牌"，
		// 否则任何人都能拿别人的 token 去吊销（虽然需要先有 token，但语义上仍应要求鉴权）。
		authed.POST("/sessions/logout", accountHandler.Logout)
	}

	// 投放与点击：给媒体/客户端调用，不校验 JWT。
	//
	// 真实系统里这两个接口要么放在内网、要么校验媒体方的签名（app_id + secret + 时间戳），
	// 学习版保持简单；但"为什么不挂 JWT"必须写清楚，否则就是安全隐患。
	deliveryHandler := delivery.New(deliverySvc)
	engine.POST("/api/v1/delivery/select", deliveryHandler.Select)
	engine.GET("/click", deliveryHandler.Click)

	return engine
}

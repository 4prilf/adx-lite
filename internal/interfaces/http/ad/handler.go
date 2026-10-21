// Package ad 是广告管理端点：创建、列表、详情、状态。
package ad

import (
	domainad "adx-lite/internal/domain/ad"
	"net/http"

	"github.com/gin-gonic/gin"

	appad "adx-lite/internal/application/ad"
	"adx-lite/internal/infra/middleware"
	"adx-lite/internal/interfaces/http/respond"
)

// Handler 只持有广告服务。
type Handler struct {
	ads *appad.AdService
}

// New 创建广告端点。
func New(ads *appad.AdService) *Handler {
	return &Handler{ads: ads}
}

// newAdResponse 把实体转成对外契约。
func newAdResponse(entity *domainad.Ad) adResponse {
	return adResponse{
		ID:             entity.ID,
		Title:          entity.Title,
		LandingURL:     entity.LandingURL,
		BidType:        string(entity.BidType),
		BidFen:         entity.BidFen,
		DailyBudgetFen: entity.DailyBudgetFen,
		Cities:         entity.Cities,
		Status:         string(entity.Status),
	}
}

// CreateAd 创建广告（默认草稿态，需要显式开启才会投放）。
func (h *Handler) CreateAd(c *gin.Context) {
	var request createAdRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		respond.BadRequest(c, "请求体格式错误：title/landing_url/bid_type/bid_fen 必填")
		return
	}
	entity, err := h.ads.Create(c.Request.Context(), appad.CreateAdInput{
		AdvertiserID:   middleware.AccountID(c),
		Title:          request.Title,
		LandingURL:     request.LandingURL,
		BidType:        domainad.BidType(request.BidType),
		BidFen:         request.BidFen,
		DailyBudgetFen: request.DailyBudgetFen,
		Cities:         request.Cities,
	})
	if err != nil {
		respond.Failure(c, err)
		return
	}
	c.JSON(http.StatusCreated, newAdResponse(entity))
}

// ListAds 列出当前广告主的广告。
func (h *Handler) ListAds(c *gin.Context) {
	ads, err := h.ads.List(c.Request.Context(), middleware.AccountID(c))
	if err != nil {
		respond.Failure(c, err)
		return
	}
	items := make([]adResponse, 0, len(ads))
	for _, entity := range ads {
		items = append(items, newAdResponse(entity))
	}
	c.JSON(http.StatusOK, adListResponse{Items: items, Total: len(items)})
}

// GetAd 查询单条广告。
func (h *Handler) GetAd(c *gin.Context) {
	adID, ok := respond.PathID(c, "id")
	if !ok {
		return
	}
	entity, err := h.ads.Get(c.Request.Context(), middleware.AccountID(c), adID)
	if err != nil {
		respond.Failure(c, err)
		return
	}
	c.JSON(http.StatusOK, newAdResponse(entity))
}

// SetAdStatus 开启或暂停广告。
func (h *Handler) SetAdStatus(c *gin.Context) {
	adID, ok := respond.PathID(c, "id")
	if !ok {
		return
	}
	var request statusRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		respond.BadRequest(c, "请求体格式错误")
		return
	}
	entity, err := h.ads.SetStatus(c.Request.Context(), middleware.AccountID(c), adID, domainad.AdStatus(request.Status))
	if err != nil {
		respond.Failure(c, err)
		return
	}
	c.JSON(http.StatusOK, newAdResponse(entity))
}

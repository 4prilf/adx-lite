package appad

import (
	"adx-lite/internal/application"
	"adx-lite/internal/application/pricing"
	"adx-lite/internal/domain"
	domainad "adx-lite/internal/domain/ad"
	"context"
	"fmt"
	"time"
)

// AdService 管理广告的创建与状态。
type AdService struct {
	ads domainad.Repository
	now func() time.Time
}

// NewAdService 创建广告服务。
func NewAdService(ads domainad.Repository, options ...application.Option) *AdService {
	o := application.NewOptions(options...)
	return &AdService{ads: ads, now: o.Now}
}

// CreateAdInput 是创建广告的入参。
//
// 用独立的入参结构而不是直接收 domainad.Ad：
// 调用方不该能设置 ID、创建时间这些字段（那些由服务端决定）。
type CreateAdInput struct {
	AdvertiserID   int64
	Title          string
	LandingURL     string
	BidType        domainad.BidType
	BidFen         int64
	DailyBudgetFen int64
	Cities         []string
}

// Create 创建广告。
//
// 这里不再抄一遍字段校验：构造一条合法广告是 domainad.NewAd 的职责，
// 服务只负责"编排"（调工厂判定计费方式、取时钟、落库）。
// 对外错误仍是 application.ErrInvalidInput，HTTP/gRPC 的错误映射不受影响。
func (s *AdService) Create(ctx context.Context, input CreateAdInput) (*domainad.Ad, error) {
	ad, err := domainad.NewAd(input.AdvertiserID, input.Title, input.LandingURL,
		input.BidType, input.BidFen, input.DailyBudgetFen, input.Cities)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", application.ErrInvalidInput, err)
	}

	// 计费方式是否受支持，只由工厂回答（"支持哪些方式"没有第二处白名单）。
	if _, err := pricing.NewPricing(ad.BidType); err != nil {
		return nil, err
	}

	ad.CreatedAt = s.now()
	if err := s.ads.Create(ctx, ad); err != nil {
		return nil, err
	}
	return ad, nil
}

// List 返回某广告主的所有广告。
func (s *AdService) List(ctx context.Context, advertiserID int64) ([]*domainad.Ad, error) {
	return s.ads.ListByAdvertiser(ctx, advertiserID)
}

// Get 返回单条广告（校验归属）。
func (s *AdService) Get(ctx context.Context, advertiserID int64, adID int64) (*domainad.Ad, error) {
	ad, err := s.ads.FindByID(ctx, adID)
	if err != nil {
		if err == domain.ErrNotFound {
			return nil, application.ErrAdNotFound
		}
		return nil, err
	}
	if ad.AdvertiserID != advertiserID {
		// 返回"无权"而不是"不存在"：资源确实存在，只是不属于你。
		// 用 403 而不是 404，便于排查（也符合 REST 语义）。
		return nil, application.ErrForbidden
	}
	return ad, nil
}

// SetStatus 开启或暂停广告。
func (s *AdService) SetStatus(ctx context.Context, advertiserID int64, adID int64, status domainad.AdStatus) (*domainad.Ad, error) {
	switch status {
	case domainad.AdRunning, domainad.AdPaused:
	default:
		return nil, fmt.Errorf("%w: 不支持的状态 %q", application.ErrInvalidInput, status)
	}
	ad, err := s.Get(ctx, advertiserID, adID)
	if err != nil {
		return nil, err
	}
	if err := s.ads.UpdateStatus(ctx, ad.ID, status); err != nil {
		return nil, err
	}
	ad.Status = status
	return ad, nil
}

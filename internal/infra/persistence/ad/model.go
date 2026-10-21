package persistencead

import (
	"strings"
	"time"

	domainad "adx-lite/internal/domain/ad"
)

// AdModel 映射 ads 表（持久化模型：只有存储关注点）。
type AdModel struct {
	ID             int64     `gorm:"column:id;primaryKey;autoIncrement"`
	AdvertiserID   int64     `gorm:"column:advertiser_id;index;not null"`
	Title          string    `gorm:"column:title;size:128;not null"`
	LandingURL     string    `gorm:"column:landing_url;size:512;not null"`
	BidType        string    `gorm:"column:bid_type;size:8;not null"`
	BidFen         int64     `gorm:"column:bid_fen;not null"`
	DailyBudgetFen int64     `gorm:"column:daily_budget_fen;not null;default:0"`
	Cities         string    `gorm:"column:cities;size:512;not null;default:''"`
	Status         string    `gorm:"column:status;size:16;not null;index"`
	CreatedAt      time.Time `gorm:"column:created_at;autoCreateTime"`
}

func (AdModel) TableName() string { return "ads" }

func adToModel(ad *domainad.Ad) *AdModel {
	return &AdModel{
		ID:             ad.ID,
		AdvertiserID:   ad.AdvertiserID,
		Title:          ad.Title,
		LandingURL:     ad.LandingURL,
		BidType:        string(ad.BidType),
		BidFen:         ad.BidFen,
		DailyBudgetFen: ad.DailyBudgetFen,
		// 存储表示：逗号串。领域只认识 []string。
		Cities:    strings.Join(ad.Cities, ","),
		Status:    string(ad.Status),
		CreatedAt: ad.CreatedAt,
	}
}

func adFromModel(m *AdModel) *domainad.Ad {
	return &domainad.Ad{
		ID:             m.ID,
		AdvertiserID:   m.AdvertiserID,
		Title:          m.Title,
		LandingURL:     m.LandingURL,
		BidType:        domainad.BidType(m.BidType),
		BidFen:         m.BidFen,
		DailyBudgetFen: m.DailyBudgetFen,
		Cities:         splitCities(m.Cities),
		Status:         domainad.AdStatus(m.Status),
		CreatedAt:      m.CreatedAt,
	}
}

// splitCities 是存储表示的逆变换：空串表示"不限"，返回 nil。
func splitCities(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

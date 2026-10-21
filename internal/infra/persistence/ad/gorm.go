package persistencead

import (
	"context"

	"gorm.io/gorm"

	domainad "adx-lite/internal/domain/ad"
	"adx-lite/internal/infra/persistence"
)

// Ads 是 domainad.Repository 的 GORM 实现。
type Ads struct{ db *gorm.DB }

// NewAds 创建广告仓储。
func NewAds(db *gorm.DB) *Ads { return &Ads{db: db} }

// Migrate 建表/加列。
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(&AdModel{})
}

// Create 插入广告，并把自增 ID 与创建时间回填到实体。
func (r *Ads) Create(ctx context.Context, ad *domainad.Ad) error {
	model := adToModel(ad)
	if err := r.db.WithContext(ctx).Create(model).Error; err != nil {
		return persistence.Translate(err)
	}
	ad.ID = model.ID
	ad.CreatedAt = model.CreatedAt
	return nil
}

// FindByID 按主键查询。
func (r *Ads) FindByID(ctx context.Context, id int64) (*domainad.Ad, error) {
	var model AdModel
	if err := r.db.WithContext(ctx).First(&model, id).Error; err != nil {
		return nil, persistence.Translate(err)
	}
	return adFromModel(&model), nil
}

// ListByAdvertiser 查询某广告主的全部广告。
func (r *Ads) ListByAdvertiser(ctx context.Context, advertiserID int64) ([]*domainad.Ad, error) {
	var models []AdModel
	err := r.db.WithContext(ctx).
		Where("advertiser_id = ?", advertiserID).
		Order("id DESC").
		Find(&models).Error
	if err != nil {
		return nil, persistence.Translate(err)
	}
	return adsFromModels(models), nil
}

// ListRunning 返回可投广告，按出价从高到低。
//
// 排序放在数据库里做（而不是取回来再排）：投放是热路径，
// 让它只搬"真正要用的那几条"。
func (r *Ads) ListRunning(ctx context.Context, limit int) ([]*domainad.Ad, error) {
	if limit <= 0 {
		limit = 200
	}
	var models []AdModel
	err := r.db.WithContext(ctx).
		Where("status = ? AND bid_fen > 0", string(domainad.AdRunning)).
		Order("bid_fen DESC, id ASC").
		Limit(limit).
		Find(&models).Error
	if err != nil {
		return nil, persistence.Translate(err)
	}
	return adsFromModels(models), nil
}

// UpdateStatus 更新状态。
func (r *Ads) UpdateStatus(ctx context.Context, id int64, status domainad.AdStatus) error {
	result := r.db.WithContext(ctx).Model(&AdModel{}).
		Where("id = ?", id).
		Update("status", string(status))
	if result.Error != nil {
		return persistence.Translate(result.Error)
	}
	if result.RowsAffected == 0 {
		return persistence.Translate(gorm.ErrRecordNotFound)
	}
	return nil
}

func adsFromModels(models []AdModel) []*domainad.Ad {
	ads := make([]*domainad.Ad, 0, len(models))
	for i := range models {
		ads = append(ads, adFromModel(&models[i]))
	}
	return ads
}

var _ domainad.Repository = (*Ads)(nil)

package persistenceevent

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	domainevent "adx-lite/internal/domain/event"
	"adx-lite/internal/infra/persistence"
)

// Events 是 domainevent.Repository 的 GORM 实现。
type Events struct{ db *gorm.DB }

// NewEvents 创建事件仓储。
func NewEvents(db *gorm.DB) *Events { return &Events{db: db} }

// Migrate 建表/加列。
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(&EventModel{})
}

// Insert 幂等写入：主键冲突时忽略，不当作错误。
//
// Kafka 至少投递一次，重复消费是常态。这里用 `ON DUPLICATE KEY UPDATE id=id`
// 把重复变成"无副作用"，比在应用层先查再写好得多（少一次往返，且没有竞态）。
func (r *Events) Insert(ctx context.Context, event *domainevent.Event) error {
	return persistence.Translate(r.db.WithContext(ctx).Clauses(clause.OnConflict{
		DoNothing: true,
	}).Create(eventToModel(event)).Error)
}

// Stats 聚合时间窗口内的曝光/点击/消耗。
func (r *Events) Stats(ctx context.Context, adID int64, since time.Time) (domainevent.Stats, error) {
	type row struct {
		Impressions int64
		Clicks      int64
		CostFen     int64
	}
	var result row
	err := r.db.WithContext(ctx).Model(&EventModel{}).
		Select(`COALESCE(SUM(CASE WHEN type = 'impression' THEN 1 ELSE 0 END), 0) AS impressions,
		        COALESCE(SUM(CASE WHEN type = 'click' THEN 1 ELSE 0 END), 0) AS clicks,
		        COALESCE(SUM(price_fen), 0) AS cost_fen`).
		Where("ad_id = ? AND occurred_at >= ?", adID, since).
		Scan(&result).Error
	if err != nil {
		return domainevent.Stats{}, persistence.Translate(err)
	}
	return domainevent.Stats{Impressions: result.Impressions, Clicks: result.Clicks, CostFen: result.CostFen}, nil
}

var _ domainevent.Repository = (*Events)(nil)

package domainevent

import (
	"context"
	"time"
)

// Repository 是事件仓储（端口）：只追加，不修改。
type Repository interface {
	// Insert 幂等：主键冲突视为已写入。Kafka 会重复投递，这一步必须幂等。
	Insert(ctx context.Context, event *Event) error
	// Stats 返回某广告在时间窗口内的曝光、点击、消耗。
	Stats(ctx context.Context, adID int64, since time.Time) (Stats, error)
}

// Stats 是一段时间内的聚合结果。
type Stats struct {
	Impressions int64
	Clicks      int64
	CostFen     int64
}

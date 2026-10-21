package domainad

import "context"

// Repository 是广告仓储（端口）。实现留在 infra/persistence/ad。
type Repository interface {
	Create(ctx context.Context, ad *Ad) error
	FindByID(ctx context.Context, id int64) (*Ad, error)
	ListByAdvertiser(ctx context.Context, advertiserID int64) ([]*Ad, error)
	// ListRunning 返回可投的广告，按出价从高到低——投放侧的"召回"就是它。
	ListRunning(ctx context.Context, limit int) ([]*Ad, error)
	UpdateStatus(ctx context.Context, id int64, status AdStatus) error
}

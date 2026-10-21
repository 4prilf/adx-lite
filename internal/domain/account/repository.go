package domainaccount

import "context"

// Repository 是账户仓储（端口）。实现留在 infra/persistence/account。
type Repository interface {
	Create(ctx context.Context, account *Account) error
	FindByUsername(ctx context.Context, username string) (*Account, error)
	FindByID(ctx context.Context, id int64) (*Account, error)
	// AddBalance 原子加款，返回最新余额。
	AddBalance(ctx context.Context, id int64, deltaFen int64) (int64, error)
}

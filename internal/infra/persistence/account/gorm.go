package persistenceaccount

import (
	"context"

	"gorm.io/gorm"

	domainaccount "adx-lite/internal/domain/account"
	"adx-lite/internal/infra/persistence"
)

// Accounts 是 domainaccount.Repository 的 GORM 实现。
//
// 这一层只做"对象 ↔ 表"的翻译，不做业务判断、不吞错误、不加缓存。
type Accounts struct{ db *gorm.DB }

// NewAccounts 创建账户仓储。
func NewAccounts(db *gorm.DB) *Accounts { return &Accounts{db: db} }

// Migrate 建表/加列。调用方是组合根（cmd/server），不是 Open。
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(&AccountModel{})
}

func accountFromModel(m *AccountModel) *domainaccount.Account {
	return &domainaccount.Account{
		ID:           m.ID,
		Username:     m.Username,
		PasswordHash: m.PasswordHash,
		BalanceFen:   m.BalanceFen,
		CreatedAt:    m.CreatedAt,
	}
}

// Create 插入账户；用户名重复时返回 domain.ErrDuplicate。
func (r *Accounts) Create(ctx context.Context, account *domainaccount.Account) error {
	model := &AccountModel{
		Username:     account.Username,
		PasswordHash: account.PasswordHash,
		BalanceFen:   account.BalanceFen,
		CreatedAt:    account.CreatedAt,
	}
	if err := r.db.WithContext(ctx).Create(model).Error; err != nil {
		return persistence.Translate(err)
	}
	// 把数据库生成的 ID / 时间回填到领域对象：调用方拿到的是"已存在的实体"。
	account.ID = model.ID
	account.CreatedAt = model.CreatedAt
	return nil
}

// FindByUsername 按用户名查询。
func (r *Accounts) FindByUsername(ctx context.Context, username string) (*domainaccount.Account, error) {
	var model AccountModel
	if err := r.db.WithContext(ctx).Where("username = ?", username).First(&model).Error; err != nil {
		return nil, persistence.Translate(err)
	}
	return accountFromModel(&model), nil
}

// FindByID 按主键查询。
func (r *Accounts) FindByID(ctx context.Context, id int64) (*domainaccount.Account, error) {
	var model AccountModel
	if err := r.db.WithContext(ctx).First(&model, id).Error; err != nil {
		return nil, persistence.Translate(err)
	}
	return accountFromModel(&model), nil
}

// AddBalance 原子加款：用 SQL 表达式而不是"先读再写"，避免并发覆盖。
func (r *Accounts) AddBalance(ctx context.Context, id int64, deltaFen int64) (int64, error) {
	if err := r.db.WithContext(ctx).Model(&AccountModel{}).
		Where("id = ?", id).
		Update("balance_fen", gorm.Expr("balance_fen + ?", deltaFen)).Error; err != nil {
		return 0, persistence.Translate(err)
	}
	account, err := r.FindByID(ctx, id)
	if err != nil {
		return 0, err
	}
	return account.BalanceFen, nil
}

var _ domainaccount.Repository = (*Accounts)(nil)

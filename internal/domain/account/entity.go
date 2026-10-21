package domainaccount

import "time"

// Account 是广告主账户。
//
// 与 Ad 一样：这里是领域视图，表结构（列宽/索引/表名）在 infra/persistence/model.go。
type Account struct {
	ID           int64
	Username     string
	PasswordHash string
	// BalanceFen 用"分"存整数：金额用 float64 迟早出对账事故。
	BalanceFen int64
	CreatedAt  time.Time
}

// CanAfford 判断余额是否够付这笔钱。
func (a *Account) CanAfford(amountFen int64) bool {
	return a != nil && a.BalanceFen >= amountFen
}

package domainad

import "errors"

// 广告聚合用自己的错误：调用方只判断这些哨兵，
// 不需要知道具体是哪条规则不满足（细节在 error 文案里）。
var (
	// ErrInvalidAd 表示广告的字段级不变量被破坏（标题/落地页/出价/预算）。
	ErrInvalidAd = errors.New("invalid ad")

	// ErrBudgetExhausted 表示预算不足（预扣被拒）。
	// 它是"这笔钱还能不能花"的业务判断，只是恰好由 Redis 原子脚本执行。
	ErrBudgetExhausted = errors.New("budget exhausted")

	// ErrClickTokenMissing 表示点击凭证不存在或已过期（这次点击无法归因）。
	ErrClickTokenMissing = errors.New("click token missing")
)

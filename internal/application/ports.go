package application

import (
	"context"
	"time"

	domainad "adx-lite/internal/domain/ad"
	domainevent "adx-lite/internal/domain/event"
)

// 本文件放"应用层需要、由外层实现"的端口。
//
// 端口定义在**使用方**（application）而不是实现方（infra/*）：
// 这样应用层不 import infra，而 infra 只要方法签名对上就自然满足（Go 接口是隐式实现）。
//
// 这些端口是所有切片共用的（投放/报表都会碰预算与事件），所以留在父包，
// 由各切片 import 使用——这是"层内共享词汇"，不是上帝对象。

// BudgetStore 是预算读取端口（由 infra/cache 实现）。
type BudgetStore interface {
	SpentToday(ctx context.Context, adID int64, date string) (int64, error)
}

// BudgetSpender 是扣预算的端口（由 infra/cache 用 Lua 原子实现）。
type BudgetSpender interface {
	// SpendBudget 原子扣减预算，返回 (扣减后当日已消耗, 是否幂等命中, error)。
	//
	// dedupeKey 非空时启用幂等：同一个 key 的第二次扣减返回 (_, true, nil)，
	// 不扣钱也不报错。点击链路用它保证"同一张门票只计一次费"；
	// 投放（曝光）链路传空字符串，语义与不做幂等时完全一致。
	SpendBudget(ctx context.Context, adID int64, date string, budgetFen int64, amountFen int64, dedupeKey string) (int64, bool, error)
}

// ClickDeduper 按点击门票派生幂等 key。
//
// 单独一个端口是为了让"幂等 key 怎么算"只实现一次：点击链路（application）需要它，
// 而具体格式是存储细节（前缀、TTL 窗口），所以交给 infra 提供。
type ClickDeduper interface {
	ClickDedupeKey(clickID string) string
}

// ClickStore 是点击凭证的存取端口。
type ClickStore interface {
	SaveClick(ctx context.Context, clickID string, token domainad.ClickToken, ttl time.Duration) error
	LoadClick(ctx context.Context, clickID string) (domainad.ClickToken, error)
}

// FrequencyLimiter 是频控端口。
type FrequencyLimiter interface {
	AllowImpression(ctx context.Context, userID int64, adID int64, limit int) (bool, error)
}

// EventPublisher 把已计费的事件投递出去。
//
// 应用层要知道的只有"有个地方能收事件"，Kafka/内存/日志都只是它的实现。
type EventPublisher interface {
	Publish(ctx context.Context, event domainevent.Event) error
}

// TokenRevoker 是 JWT 的**吊销名单**端口（由 infra/cache 用 Redis 实现）。
//
// 为什么无状态 JWT 还需要它：签名只证明"这令牌是我签的"，它**不自带失效能力**——
// 服务端不存令牌，也就没有"删除"这个动作。于是"退出登录""改密后踢下线"只能靠
// 一份**短期的吊销名单**：签发时给每个令牌一个唯一 ID（jti），吊销时把 jti 写进名单，
// 鉴权时查一次"这个 jti 是否在名单里"。
//
// 两个刻意的设计：
//   - 名单只存**已吊销**的令牌（而不是所有有效令牌），所以正常情况下它几乎是空的；
//   - 名单条目的 TTL = 该令牌的**剩余有效期**。过了 exp 的令牌天然无效，不必再记，
//     否则名单会无限增长。
type TokenRevoker interface {
	// Revoke 把某个令牌 ID 加入吊销名单，ttl 应等于该令牌的剩余有效期。
	Revoke(ctx context.Context, tokenID string, ttl time.Duration) error
	// IsRevoked 判断某个令牌 ID 是否已被吊销。
	IsRevoked(ctx context.Context, tokenID string) (bool, error)
}

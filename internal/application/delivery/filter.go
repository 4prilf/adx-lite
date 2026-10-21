package appdelivery

import (
	"adx-lite/internal/application"
	domainad "adx-lite/internal/domain/ad"
	"context"
	"time"
)

// Filter 是投放**责任链**上的一环。
//
// 为什么用责任链：投放过滤条件是会持续增加的东西（状态、地域、设备、时段、
// 预算、频控、人群包、黑名单…）。每个条件单独一个实现的好处是：
//   - 每个条件都能被单独测试（传一个 ad 进去看结果）；
//   - 加条件是新增文件，不用改已有逻辑；
//   - 顺序可调整，而顺序就是成本顺序（便宜的判断放前面）。
type Filter interface {
	// Name 返回过滤器名字，用于日志与"为什么没投出去"的解释。
	Name() string
	// Check 返回 (是否通过, 不通过的原因)。
	Check(ctx context.Context, ad *domainad.Ad, req Request) (bool, string)
}

// Request 是投放请求（只放过滤器需要的东西，不放 HTTP 相关字段）。
type Request struct {
	UserID int64
	City   string
	Device string
	Now    time.Time
}

// statusFilter 只投"运行中且配置完整"的广告。
type statusFilter struct{}

func (statusFilter) Name() string { return "status" }

func (statusFilter) Check(_ context.Context, ad *domainad.Ad, _ Request) (bool, string) {
	if !ad.CanServe() {
		return false, "广告不在投放状态或配置不完整"
	}
	return true, ""
}

// cityFilter 做地域定向。
type cityFilter struct{}

func (cityFilter) Name() string { return "city" }

func (cityFilter) Check(_ context.Context, ad *domainad.Ad, req Request) (bool, string) {
	if !ad.MatchesCity(req.City) {
		return false, "地域不匹配"
	}
	return true, ""
}

// budgetFilter 拦住今天预算已耗尽的广告。
type budgetFilter struct {
	budget application.BudgetStore
}

func (budgetFilter) Name() string { return "budget" }

func (f budgetFilter) Check(ctx context.Context, ad *domainad.Ad, req Request) (bool, string) {
	if f.budget == nil || ad.DailyBudgetFen <= 0 {
		return true, "" // 未配置预算中心，或该广告不限预算
	}
	spent, err := f.budget.SpentToday(ctx, ad.ID, req.Now.Format("2006-01-02"))
	if err != nil {
		// 预算读不到时放行：宁可少赚，也不要在缓存故障时全站不投放。
		return true, ""
	}
	if spent >= ad.DailyBudgetFen {
		return false, "预算已耗尽"
	}
	return true, ""
}

// freqFilter 做频控（同一用户在同一广告上的小时级上限）。
type freqFilter struct {
	limiter application.FrequencyLimiter
	limit   int
}

func (freqFilter) Name() string { return "frequency" }

func (f freqFilter) Check(ctx context.Context, ad *domainad.Ad, req Request) (bool, string) {
	if f.limiter == nil || req.UserID <= 0 {
		return true, "" // 没有用户标识就不做频控（匿名请求）
	}
	allowed, err := f.limiter.AllowImpression(ctx, req.UserID, ad.ID, f.limit)
	if err != nil {
		return true, ""
	}
	if !allowed {
		return false, "触发频控"
	}
	return true, ""
}

// Chain 按顺序执行过滤器，返回第一个不通过的原因。
type Chain struct {
	filters []Filter
}

// NewChain 组装责任链。顺序即成本顺序：内存判断在前，要查 Redis 的在后。
func NewChain(filters ...Filter) *Chain {
	return &Chain{filters: filters}
}

// Check 返回 (是否通过, 不通过的原因)。通过时原因为空。
func (c *Chain) Check(ctx context.Context, ad *domainad.Ad, req Request) (bool, string) {
	if c == nil {
		return true, ""
	}
	for _, filter := range c.filters {
		ok, reason := filter.Check(ctx, ad, req)
		if !ok {
			return false, filter.Name() + ": " + reason
		}
	}
	return true, ""
}

// NewStatusFilter 返回状态过滤器。
//
// 这些构造器是导出的：既让 DefaultChain 组装，也让调用方按需自建链
// （例如某个业务场景不想做频控），测试里还能只测单环而不必跑整条链。
func NewStatusFilter() Filter { return statusFilter{} }

// NewCityFilter 返回地域过滤器。
func NewCityFilter() Filter { return cityFilter{} }

// NewBudgetFilter 返回预算过滤器。
func NewBudgetFilter(store application.BudgetStore) Filter { return budgetFilter{budget: store} }

// NewFrequencyFilter 返回频控过滤器。
func NewFrequencyFilter(limiter application.FrequencyLimiter, limit int) Filter {
	return freqFilter{limiter: limiter, limit: limit}
}

// DefaultChain 是生产使用的过滤链。
func DefaultChain(budget application.BudgetStore, limiter application.FrequencyLimiter, freqLimit int) *Chain {
	return NewChain(
		statusFilter{},               // 纯内存，最便宜
		cityFilter{},                 // 纯内存
		budgetFilter{budget: budget}, // 一次 Redis GET
		freqFilter{limiter: limiter, limit: freqLimit}, // 一次 Redis INCR
	)
}

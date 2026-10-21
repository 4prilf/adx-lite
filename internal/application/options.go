package application

import "time"

// Options 是各服务共用的可选配置。
//
// 选项模式（functional options）解决的痛点：
//   - 构造函数不想变成 8 个参数的长列表；
//   - 又不想为"测试要注入固定时钟"专门开一个 mock 构造函数；
//   - 新增一个可选项时不破坏已有调用方。
//
// 关键设计：**一个 Options 结构给所有服务共用**（它是应用层的共享词汇）。
// 如果每个切片各写一套 Option，调用方就要记 N 套 WithXxx，选项模式的好处会被抵消。
//
// 代价要说清楚：**共用 = 类型上不设防**。把 WithTokenTTL 传给 AdService 是合法的，
// 只会被静默忽略（不 panic、不报错）。这在当前规模下可接受——装配点只有 cmd/server 一处，
// 且每个字段的消费方在下面各字段注释里写明了。若 service 数量增长到"每个 service 关心的
// 选项几乎不重叠"，才值得改成每服务独立 Options（那时编译期约束的收益才会超过记忆成本）。
type Options struct {
	// Now 是时钟，测试注入固定时间后断言不依赖真实时间。
	// 消费方：**全部四个 service**（AuthService / AdService / DeliveryService / ReportService）——
	// 每个都要算"此刻/今天"，所以它是这个共享结构成立的根本理由。
	Now func() time.Time
	// TokenTTL 是 JWT 有效期。
	// 消费方：仅 AuthService（签发令牌时用；handler 侧通过 ExpiresIn() 读出来回给客户端）。
	TokenTTL time.Duration
	// ClickTTL 是点击凭证有效期。
	// 消费方：仅 DeliveryService（签发门票时作为 Redis 的 EX）。
	ClickTTL time.Duration
	// RecallLimit 是单次投放最多召回多少条候选。
	// 消费方：仅 DeliveryService（Select 里传给 ads.ListRunning 的 limit）。
	// 注意：目前没有生产调用方覆盖它，一直用默认值 200。
	RecallLimit int
	// FreqLimit 是单用户小时级曝光上限。
	//
	// ⚠️ 目前**没有任何代码消费它**（连 DeliveryService 都没有把它存进结构体）。
	// 频控上限的实际传递路径是位置参数：
	//
	//	appdelivery.DefaultChain(budget, limiter, cfg.BurstLimit)   ← 生产走这条
	//	    └─ NewFrequencyFilter(limiter, freqLimit) → freqFilter{limit}
	//
	// 保留这个字段是为了让"选项模式"的示例完整（它出现在测试与契约测试里），
	// 但**不要以为改它就能调频控**——那样会静默无效。真要改，动 cfg.BurstLimit 或 DefaultChain 的入参。
	FreqLimit int
}

// Option 是所有服务共用的可选项类型。
type Option func(*Options)

// WithClock 注入时钟。
func WithClock(now func() time.Time) Option {
	return func(o *Options) { o.Now = now }
}

// WithTokenTTL 设置 JWT 有效期。
func WithTokenTTL(ttl time.Duration) Option {
	return func(o *Options) { o.TokenTTL = ttl }
}

// WithClickTTL 设置点击凭证有效期。
func WithClickTTL(ttl time.Duration) Option {
	return func(o *Options) { o.ClickTTL = ttl }
}

// WithRecallLimit 设置单次投放最多召回多少条候选。
// 消费方：DeliveryService（默认 200）。目前没有生产调用方覆盖它。
func WithRecallLimit(limit int) Option {
	return func(o *Options) { o.RecallLimit = limit }
}

// WithFreqLimit 设置单用户小时级曝光上限。
//
// ⚠️ 当前无人消费（见 Options.FreqLimit 的说明）：频控上限实际由位置参数
// appdelivery.DefaultChain(budget, limiter, cfg.BurstLimit) 传入 freqFilter。
// 传这个选项不会改变频控行为——改频控请动 cfg.BurstLimit。
func WithFreqLimit(limit int) Option {
	return func(o *Options) { o.FreqLimit = limit }
}

// NewOptions 返回默认值，option 在这里逐个覆盖。
func NewOptions(opts ...Option) Options {
	o := &Options{
		Now:         func() time.Time { return time.Now().UTC() },
		TokenTTL:    2 * time.Hour,
		ClickTTL:    30 * time.Minute,
		RecallLimit: 200,
		FreqLimit:   3,
	}
	for _, option := range opts {
		option(o)
	}
	return *o
}

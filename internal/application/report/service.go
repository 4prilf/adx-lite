// Package appreport 是报表能力：**同一个包同时承担这条链路的写侧与读侧**。
//
// 两个入口、两个进程，别搞反主次：
//
//	写侧 ConsumeEvent ← cmd/worker 的 Kafka 消费循环（事件异步落库，frame 里没有 HTTP）
//	读侧 Daily        ← GET /api/v1/ads/:id/report（广告主查报表，这是本包的主用途）
//
// 之所以放在一个包里：两者操作的是**同一份数据**（events 表），
// 写侧把"发生了什么"记成事实，读侧把事实聚合成指标——是"事件 → 可统计事实"这一个概念的两端。
//
// 为什么不拆成两个包：拆分的判据是"新增一个包能不能让某块独立演进"（见 docs/patterns.md 13.5）。
// 现在写侧只有 1 个方法、1 行实现、不依赖额外的东西，拆出去只会多一个包、多一次装配，
// 拿不到任何收益。**触发拆分的条件**（满足任一条再拆）：
//   - 消费侧动作从"1 行 Insert"变成多个（落库 + 告警 + 更新计数器 + 触发归因…）；
//   - 消费侧需要独立部署/独立负责人；
//   - 消费侧开始依赖与本包不同的东西（发 Kafka、调外部 API）。
package appreport

import (
	"adx-lite/internal/application"
	"adx-lite/internal/domain"
	domainad "adx-lite/internal/domain/ad"
	domainevent "adx-lite/internal/domain/event"
	"context"
	"time"
)

// ReportService 提供投放效果的日维度报表。
//
// ads 只被读侧的 Daily 使用（校验广告存在与归属）；
// events 两个方法都用（Daily 聚合它，ConsumeEvent 写它）。
// 所以 cmd/worker 装配时传进来的 ads 其实用不到——这是构造函数要求两个仓储带来的多余装配，
// 真要用到 ads 的是 Daily，而它只在 server 侧被调用。
type ReportService struct {
	ads    domainad.Repository
	events domainevent.Repository
	now    func() time.Time
}

// NewReportService 创建报表服务。
func NewReportService(ads domainad.Repository, events domainevent.Repository, options ...application.Option) *ReportService {
	o := application.NewOptions(options...)
	return &ReportService{ads: ads, events: events, now: o.Now}
}

// Report 是一个广告当天的效果数据。
//
// CTR / CPC 在结构体里算好再返回，而不是让每个调用方自己除：
// **口径只实现一次**，否则 HTTP 和 gRPC 两个入口迟早算得不一样（分母用曝光还是请求数？）。
type Report struct {
	AdID        int64
	Date        string
	Impressions int64
	Clicks      int64
	CostFen     int64
	CTR         float64 // 点击率 = 点击 / 曝光
	CPC         float64 // 平均点击成本（分）= 消耗 / 点击
}

// Daily 返回某广告当天的报表（校验归属）。
//
// 触发方：GET /api/v1/ads/:id/report → report.Handler.Report（HTTP，需登录）。
// 这条链路只读 MySQL（ads + events 聚合），不碰 Redis、不发 Kafka。
//
// 两个决策写在这里而不是 handler 里：
//   - 归属校验（ad.AdvertiserID != advertiserID → ErrForbidden/403）放在 service，
//     所以 HTTP 与 gRPC 入口不可能各写一套、也不可能漏一个；
//   - CTR/CPC 在返回前算好（口径只实现一次），否则调用方各自除，
//     迟早出现"分母用曝光还是请求数"的不一致。
func (s *ReportService) Daily(ctx context.Context, advertiserID int64, adID int64) (*Report, error) {
	ad, err := s.ads.FindByID(ctx, adID)
	if err != nil {
		if err == domain.ErrNotFound {
			return nil, application.ErrAdNotFound
		}
		return nil, err
	}
	if ad.AdvertiserID != advertiserID {
		return nil, application.ErrForbidden
	}

	now := s.now()
	// 从当天 00:00 开始统计：报表按"广告主所在时区的一天"看，而不是滚动 24 小时。
	//
	// 注意这里**没有日期参数**：startOfDay 由"当前时钟"算出来，所以只能查"今天"。
	// 想查历史某天，要在这里加一个 date 入参（数据是齐的，events 里有精确时间戳）。
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	stats, err := s.events.Stats(ctx, adID, startOfDay)
	if err != nil {
		return nil, err
	}

	report := &Report{
		AdID:        adID,
		Date:        now.Format("2006-01-02"),
		Impressions: stats.Impressions,
		Clicks:      stats.Clicks,
		CostFen:     stats.CostFen,
	}
	// 除零保护用"仅当分母 > 0"而不是产生 NaN：没曝光时 CTR 就是 0，调用方不需要特殊判断。
	if report.Impressions > 0 {
		report.CTR = float64(report.Clicks) / float64(report.Impressions)
	}
	if report.Clicks > 0 {
		report.CPC = float64(report.CostFen) / float64(report.Clicks)
	}
	return report, nil
}

// ConsumeEvent 把一条事件落库（触发方：cmd/worker 的 Kafka 消费循环）。
//
// 这是本包的**写侧**（Daily 是读侧），也是 ReportService 被挂在 worker 进程里的原因。
//
// 放在 ReportService 里有点别扭？它的本质是"事件 → 可统计的事实"，
// 而这正是报表链路的入口（见包注释里"什么条件下该拆出去"）。
//
// 幂等由下游保证，不在这里判断：events.Insert 用 `ON DUPLICATE KEY DO NOTHING`，
// 主键是**业务生成的事件 ID**。所以：
//   - 同一条 Kafka 消息被重复投递 → 主键相同 → 第二次被忽略（不重复计数）；
//   - 而"同一张点击门票被点两次"产生的是**同一个派生 ID**（clk-ev-<clickID>），同样被去重。
//
// 这里刻意不做"先查再插"：那会多一次往返，而且并发下有竞态。
func (s *ReportService) ConsumeEvent(ctx context.Context, event domainevent.Event) error {
	return s.events.Insert(ctx, &event)
}

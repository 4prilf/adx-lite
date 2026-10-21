package appdelivery

import (
	"adx-lite/internal/application"
	"adx-lite/internal/application/pricing"
	domainad "adx-lite/internal/domain/ad"
	domainevent "adx-lite/internal/domain/event"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"time"
)

// defaultPCTR 是预估点击率的默认值。
//
// 真实系统这里是一个模型（特征工程 + LR/GBDT/深度模型）。
// 学习版用常数，好处是可以专心看链路；但它会直接决定 CPC 广告的排序分，
// 所以我把推导写清楚：eCPM = 出价 × pCTR × 1000。
const defaultPCTR = 0.02

// DeliveryService 是投放服务：一个请求进来，选一条广告出去。
type DeliveryService struct {
	ads       domainad.Repository
	chain     *Chain
	budget    application.BudgetSpender
	deduper   application.ClickDeduper
	clicks    application.ClickStore
	publisher application.EventPublisher
	now       func() time.Time
	recall    int
	clickTTL  time.Duration
}

// NewDeliveryService 创建投放服务。
//
// 依赖全部以接口/参数传入，没有全局变量：这让"投放到底依赖了什么"一眼可见，
// 也让测试可以只替换其中一个依赖（例如把 Publisher 换成记录型假实现）。
//
// budget 与 deduper 通常由同一个 Redis 适配器实现：前者负责"原子扣减"，
// 后者负责"点击幂等 key 怎么算"。分开两个端口是因为它们是两件不同的能力——
// 扣预算的调用方（投放）不需要知道幂等 key 的存在。
func NewDeliveryService(
	ads domainad.Repository,
	chain *Chain,
	budget application.BudgetSpender,
	deduper application.ClickDeduper,
	clicks application.ClickStore,
	publisher application.EventPublisher,
	options ...application.Option,
) *DeliveryService {
	o := application.NewOptions(options...)
	return &DeliveryService{
		ads:       ads,
		chain:     chain,
		budget:    budget,
		deduper:   deduper,
		clicks:    clicks,
		publisher: publisher,
		now:       o.Now,
		recall:    o.RecallLimit,
		clickTTL:  o.ClickTTL,
	}
}

// SelectResult 是一次投放的结果。
type SelectResult struct {
	AdID         int64
	AdvertiserID int64
	Title        string
	LandingURL   string
	ClickID      string
	ClickURL     string
	BidType      domainad.BidType
	// PriceFen 是这条广告在这次请求里的计费价（CPC=点击价，CPM=千次价）。
	PriceFen int64
	// ChargeFen 是本次请求**立即**扣掉的钱（CPM 才有；CPC 是 0，等点击再扣）。
	ChargeFen int64
	// Score 是排序分（eCPM），出问题时能直接看出"它为什么赢了"。
	Score float64
	// Skipped 记录每个被过滤原因的条数：这是"广告为什么没投出去"的答案。
	Skipped map[string]int
}

// Select 执行一次投放：召回 → 过滤（责任链）→ 排序（策略）→ 扣预算 → 签发凭证 → 发事件。
func (s *DeliveryService) Select(ctx context.Context, req Request) (*SelectResult, error) {
	candidates, err := s.ads.ListRunning(ctx, s.recall)
	if err != nil {
		return nil, err
	}

	skipped := make(map[string]int, 4)
	type candidate struct {
		ad      *domainad.Ad
		pricing pricing.Pricing
		score   float64
	}
	ranked := make([]candidate, 0, len(candidates))

	for _, ad := range candidates {
		if ok, reason := s.chain.Check(ctx, ad, req); !ok {
			skipped[reason]++
			continue
		}
		pricing, err := pricing.NewPricing(ad.BidType)
		if err != nil {
			skipped["不支持的计费方式"]++
			continue
		}
		ranked = append(ranked, candidate{ad: ad, pricing: pricing, score: pricing.ECPM(ad, defaultPCTR)})
	}

	// 按 eCPM 倒序：出价与预估点击率都折算到"每千次曝光期望收入"再比较。
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].ad.ID < ranked[j].ad.ID // 同分时按 ID 保证结果稳定（便于测试）
	})

	date := req.Now.Format("2006-01-02")
	for _, item := range ranked {
		// 曝光立刻计费的（CPM）先扣钱；扣不到就顺延下一条——这就是最简单的"补位"。
		//
		// 这里传空的 dedupeKey：曝光不是"同一张票被重复使用"的场景，
		// 每次曝光都是一次新的、应该独立计费的事件，所以不做幂等。
		charge := item.pricing.ImpressionPrice(item.ad)
		if charge > 0 {
			if _, _, err := s.budget.SpendBudget(ctx, item.ad.ID, date, item.ad.DailyBudgetFen, charge, ""); err != nil {
				if errors.Is(err, domainad.ErrBudgetExhausted) {
					skipped["预算并发耗尽"]++
					continue
				}
				return nil, err
			}
		}

		clickID := newID("clk")
		token := domainad.ClickToken{
			AdID:         item.ad.ID,
			AdvertiserID: item.ad.AdvertiserID,
			PriceFen:     item.pricing.ClickPrice(item.ad), // 点击时该收多少，签发时就定死
			City:         req.City,
			Device:       req.Device,
			LandingURL:   item.ad.LandingURL,
			BidType:      string(item.ad.BidType),
			BudgetFen:    item.ad.DailyBudgetFen,
		}
		if err := s.clicks.SaveClick(ctx, clickID, token, s.clickTTL); err != nil {
			return nil, err
		}

		// 事件投递失败不让投放失败：广告已经花出去了，丢一条曝光事件是可以接受的损失，
		// 让用户看不到广告是更大的损失。（生产环境应该加本地重试/补偿。）
		_ = s.publisher.Publish(ctx, domainevent.Event{
			ID:           newID("imp"),
			AdID:         item.ad.ID,
			AdvertiserID: item.ad.AdvertiserID,
			Type:         domainevent.EventImpression,
			City:         req.City,
			Device:       req.Device,
			PriceFen:     charge,
			OccurredAt:   req.Now,
		})

		return &SelectResult{
			AdID:         item.ad.ID,
			AdvertiserID: item.ad.AdvertiserID,
			Title:        item.ad.Title,
			LandingURL:   item.ad.LandingURL,
			ClickID:      clickID,
			ClickURL:     "/click?click_id=" + clickID,
			BidType:      item.ad.BidType,
			PriceFen:     item.pricing.ClickPrice(item.ad) + charge,
			ChargeFen:    charge,
			Score:        item.score,
			Skipped:      skipped,
		}, nil
	}

	// 关键细节：即使没有广告可投，也要把 skipped 带出去。
	// "没投出去"恰恰是最需要诊断的时候，这时把原因丢掉等于把排查线索丢了。
	return &SelectResult{Skipped: skipped}, application.ErrNoAdFill
}

// Click 处理一次点击：读凭证 → 扣点击费 → 发点击事件 → 返回落地页。
//
// 即使用户点得再多、预算不够，也要把用户送回落地页：
// 把人拦下来既没意义（预算问题不该让用户承担），也影响体验。
//
// 幂等：同一张门票被点多次时，只有第一次真正计费。
// 判定与扣款在同一个 Redis 原子脚本里完成（见 cache.spendScript 的 SET NX 那一段），
// 所以不会出现"钱扣了两次、事件只记一次"或反过来这种账目不一致。
// 重复点击的处理是：**照常跳转、不再计费、也不再发事件**——
// 因为第一次已经记过一次点击事实了，再发一条只会让报表重复计数。
func (s *DeliveryService) Click(ctx context.Context, clickID string) (domainad.ClickToken, int64, error) {
	token, err := s.clicks.LoadClick(ctx, clickID)
	if err != nil {
		return domainad.ClickToken{}, 0, application.ErrInvalidClick
	}

	charged := int64(0)
	// alreadyBilled 表示"这笔点击以前已经计过费了"（幂等命中）。
	// 两种计费方式的取值不同：CPC 会是 true（因为真的扣过钱）；
	// CPM 的票 PriceFen=0，从来没扣过钱，所以永远是 false。
	alreadyBilled := false
	if token.PriceFen > 0 {
		now := s.now()
		spent, duplicate, spendErr := s.budget.SpendBudget(
			ctx, token.AdID, now.Format("2006-01-02"), token.BudgetFen, token.PriceFen,
			s.deduper.ClickDedupeKey(clickID))
		_ = spent
		switch {
		case spendErr == nil && !duplicate:
			charged = token.PriceFen
		case spendErr == nil && duplicate:
			// 重复点击：以前收过钱了，这次既不计费也不发事件。
			alreadyBilled = true
		case errors.Is(spendErr, domainad.ErrBudgetExhausted):
			// 预算刚好用完：照常跳转，但这一条不计费（正常业务边界，不是故障）。
			charged = 0
		default:
			return domainad.ClickToken{}, 0, spendErr
		}
	}

	// 事件 ID 由门票派生（而不是随机）：这样即使因为重试/重放发出了两条，
	// worker 落库时也会被同一个主键挡掉，报表不会重复计数。
	if !alreadyBilled {
		_ = s.publisher.Publish(ctx, domainevent.Event{
			ID:           "clk-ev-" + clickID,
			AdID:         token.AdID,
			AdvertiserID: token.AdvertiserID,
			Type:         domainevent.EventClick,
			City:         token.City,
			Device:       token.Device,
			PriceFen:     charged,
			OccurredAt:   s.now(),
		})
	}
	return token, charged, nil
}

// newID 生成带前缀的随机 ID。
func newID(prefix string) string {
	buffer := make([]byte, 8)
	if _, err := rand.Read(buffer); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return prefix + "-" + hex.EncodeToString(buffer)
}

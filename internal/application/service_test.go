package application_test

import (
	domainad "adx-lite/internal/domain/ad"
	domainevent "adx-lite/internal/domain/event"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"adx-lite/internal/application"
	appaccount "adx-lite/internal/application/account"
	appad "adx-lite/internal/application/ad"
	appdelivery "adx-lite/internal/application/delivery"
	pricing "adx-lite/internal/application/pricing"
	"adx-lite/internal/testkit"
)

// recordingPublisher 记录发出的事件（不依赖 Kafka）。
type recordingPublisher struct {
	events []domainevent.Event
}

func (p *recordingPublisher) Publish(_ context.Context, event domainevent.Event) error {
	p.events = append(p.events, event)
	return nil
}

// fixedClock 固定时间，让"日期/窗口"相关的断言可复现。
func fixedClock(t time.Time) func() time.Time {
	return func() time.Time { return t }
}

func newAd(t *testing.T, repo *testkit.Ads, advertiserID int64, bidType domainad.BidType, bidFen int64, budgetFen int64, cities []string) *domainad.Ad {
	t.Helper()
	ad := &domainad.Ad{
		AdvertiserID:   advertiserID,
		Title:          "测试广告",
		LandingURL:     "https://example.com/p",
		BidType:        bidType,
		BidFen:         bidFen,
		DailyBudgetFen: budgetFen,
		Cities:         cities,
		Status:         domainad.AdRunning,
	}
	if err := repo.Create(context.Background(), ad); err != nil {
		t.Fatalf("创建广告失败: %v", err)
	}
	return ad
}

func newDelivery(t *testing.T, repo *testkit.Ads, mem *testkit.Cache, publisher *recordingPublisher, now time.Time) *appdelivery.DeliveryService {
	t.Helper()
	chain := appdelivery.DefaultChain(mem, mem, 3)
	return appdelivery.NewDeliveryService(repo, chain, mem, mem, mem, publisher,
		application.WithClock(fixedClock(now)), application.WithClickTTL(time.Minute))
}

// TestPricingStrategies 验证两种计费方式的排序分与收费口径。
//
// 一个测试覆盖三件事：eCPM 折算、曝光是否收费、点击是否收费。
// 这三件正是"策略模式"里最容易写错的地方。
func TestPricingStrategies(t *testing.T) {
	now := time.Date(2026, 10, 18, 10, 0, 0, 0, time.UTC)

	cpc, err := pricing.NewPricing(domainad.BidCPC)
	if err != nil {
		t.Fatalf("获取 cpc 策略: %v", err)
	}
	if got := cpc.ECPM(&domainad.Ad{BidFen: 200}, 0.02); got != 4000 {
		t.Fatalf("CPC eCPM 应为 200×0.02×1000=4000，实际 %v", got)
	}
	if cpc.ImpressionPrice(&domainad.Ad{BidFen: 200}) != 0 {
		t.Fatal("CPC 曝光不应收费")
	}
	if cpc.ClickPrice(&domainad.Ad{BidFen: 200}) != 200 {
		t.Fatal("CPC 点击应收出价")
	}

	cpm, err := pricing.NewPricing(domainad.BidCPM)
	if err != nil {
		t.Fatalf("获取 cpm 策略: %v", err)
	}
	if got := cpm.ECPM(&domainad.Ad{BidFen: 5000}, 0.9); got != 5000 {
		t.Fatalf("CPM eCPM 应等于出价本身，实际 %v", got)
	}
	if cpm.ImpressionPrice(&domainad.Ad{BidFen: 5000}) != 5 {
		t.Fatal("CPM 单次曝光应扣 5000/1000=5 分")
	}
	if cpm.ClickPrice(&domainad.Ad{BidFen: 5000}) != 0 {
		t.Fatal("CPM 点击不应重复收费")
	}

	if _, err := pricing.NewPricing("ocpc"); err == nil {
		t.Fatal("未支持的计费方式必须报错，而不是静默返回默认策略")
	}
	_ = now
}

// TestCPCChargesOnClickNotImpression 验证 CPC 的钱是在点击时收的。
func TestCPCChargesOnClickNotImpression(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 18, 10, 0, 0, 0, time.UTC)
	repo := testkit.NewAds()
	mem := testkit.NewCache()
	publisher := &recordingPublisher{}
	ad := newAd(t, repo, 1, domainad.BidCPC, 200, 10000, nil)

	delivery := newDelivery(t, repo, mem, publisher, now)
	result, err := delivery.Select(ctx, appdelivery.Request{UserID: 1, City: "上海", Now: now})
	if err != nil {
		t.Fatalf("投放失败: %v", err)
	}
	if result.AdID != ad.ID || result.ChargeFen != 0 {
		t.Fatalf("CPC 曝光不应扣费: %+v", result)
	}
	if spent, _ := mem.SpentToday(ctx, ad.ID, now.Format("2006-01-02")); spent != 0 {
		t.Fatalf("曝光后消耗应为 0，实际 %d", spent)
	}

	_, charged, err := delivery.Click(ctx, result.ClickID)
	if err != nil {
		t.Fatalf("点击失败: %v", err)
	}
	if charged != 200 {
		t.Fatalf("点击应扣 200 分，实际 %d", charged)
	}
	spent, _ := mem.SpentToday(ctx, ad.ID, now.Format("2006-01-02"))
	if spent != 200 {
		t.Fatalf("点击后消耗应为 200，实际 %d", spent)
	}

	// 两个事件都要发出去：曝光用于报表分母，点击用于 CTR 与计费。
	if len(publisher.events) != 2 {
		t.Fatalf("应有曝光+点击两条事件，实际 %d", len(publisher.events))
	}
	if publisher.events[0].Type != domainevent.EventImpression || publisher.events[1].Type != domainevent.EventClick {
		t.Fatalf("事件类型或顺序不对: %+v", publisher.events)
	}
}

// TestCPMChargesOnImpression 验证 CPM 在曝光时就扣钱（所以点击不再收费）。
func TestCPMChargesOnImpression(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 18, 10, 0, 0, 0, time.UTC)
	repo := testkit.NewAds()
	mem := testkit.NewCache()
	ad := newAd(t, repo, 1, domainad.BidCPM, 5000, 100000, nil)

	delivery := newDelivery(t, repo, mem, &recordingPublisher{}, now)
	result, err := delivery.Select(ctx, appdelivery.Request{UserID: 1, City: "上海", Now: now})
	if err != nil {
		t.Fatalf("投放失败: %v", err)
	}
	if result.ChargeFen != 5 {
		t.Fatalf("CPM 曝光应扣 5 分，实际 %d", result.ChargeFen)
	}
	spent, _ := mem.SpentToday(ctx, ad.ID, now.Format("2006-01-02"))
	if spent != 5 {
		t.Fatalf("曝光后消耗应为 5，实际 %d", spent)
	}
	if _, charged, err := delivery.Click(ctx, result.ClickID); err != nil || charged != 0 {
		t.Fatalf("CPM 点击不应重复收费，charged=%d err=%v", charged, err)
	}
}

// TestRepeatedClickChargesOnce 验证"同一张点击门票只计一次费"。
//
// 为什么值得单独立一条：这是从"看起来幂等"变成"真的幂等"的那个改动。
// 改动之前，事件 ID 是随机的，同一张票点两次会扣两次钱、发两条事件、
// 报表 clicks=2；而冒烟脚本却断言 clicks=1 —— 文档和实现是矛盾的。
//
// 现在幂等由 Redis 侧的原子脚本（SET NX 标记 + 扣款在同一个 Lua 里）保证，
// 内存替身用互斥锁 + billed 集合对齐同一语义。这条测试同时钉住三件事：
//  1. 第二次点击不再扣钱（预算只涨一次）；
//  2. 第二次点击不再发事件（否则报表会重复计数）；
//  3. 第二次点击仍然返回合法的 token（用户还是要被送去落地页）。
func TestRepeatedClickChargesOnce(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 18, 10, 0, 0, 0, time.UTC)
	repo := testkit.NewAds()
	mem := testkit.NewCache()
	publisher := &recordingPublisher{}
	ad := newAd(t, repo, 1, domainad.BidCPC, 200, 10000, nil)
	delivery := newDelivery(t, repo, mem, publisher, now)

	result, err := delivery.Select(ctx, appdelivery.Request{UserID: 1, City: "上海", Now: now})
	if err != nil {
		t.Fatalf("投放失败: %v", err)
	}
	if result.ChargeFen != 0 {
		t.Fatalf("CPC 曝光不应扣费，实际 %d", result.ChargeFen)
	}

	// 第一次点击：正常计费
	token, charged, err := delivery.Click(ctx, result.ClickID)
	if err != nil {
		t.Fatalf("第一次点击失败: %v", err)
	}
	if charged != 200 {
		t.Fatalf("第一次点击应扣 200，实际 %d", charged)
	}
	if token.LandingURL == "" {
		t.Fatalf("凭证里应带落地页，实际 %+v", token)
	}

	// 第二次点击同一张票：不扣钱、不发事件，但仍返回可用凭证
	token2, charged2, err := delivery.Click(ctx, result.ClickID)
	if err != nil {
		t.Fatalf("重复点击不应报错（用户仍要被送到落地页）: %v", err)
	}
	if charged2 != 0 {
		t.Fatalf("重复点击不应再计费，实际扣了 %d", charged2)
	}
	if token2.LandingURL != token.LandingURL {
		t.Fatalf("重复点击仍应返回同一落地页，实际 %q", token2.LandingURL)
	}

	// 预算只涨一次
	spent, err := mem.SpentToday(ctx, ad.ID, now.Format("2006-01-02"))
	if err != nil {
		t.Fatalf("读取消耗失败: %v", err)
	}
	if spent != 200 {
		t.Fatalf("同一张票点两次，消耗应仍是 200，实际 %d", spent)
	}

	// 事件只发两条：1 曝光 + 1 点击（第二次点击不再发事件）
	if len(publisher.events) != 2 {
		t.Fatalf("应只发 曝光+点击 两条事件，实际 %d 条: %+v", len(publisher.events), publisher.events)
	}
	if publisher.events[1].Type != domainevent.EventClick || publisher.events[1].PriceFen != 200 {
		t.Fatalf("点击事件应记 price_fen=200，实际 %+v", publisher.events[1])
	}
	// 事件 ID 由门票派生 → 即使重复投递，落库主键冲突也会挡住
	if want := "clk-ev-" + result.ClickID; publisher.events[1].ID != want {
		t.Fatalf("点击事件 ID 应由门票派生（%q），实际 %q", want, publisher.events[1].ID)
	}
}

// TestFilterChainExplainsNoFill 验证"没投出去"能说出原因。
//
// 这是整个项目最重要的可维护性设计之一：投放失败不是一个 bool，
// 而是一条能指到具体过滤器的原因。
func TestFilterChainExplainsNoFill(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 18, 10, 0, 0, 0, time.UTC)
	repo := testkit.NewAds()
	mem := testkit.NewCache()
	newAd(t, repo, 1, domainad.BidCPC, 200, 10000, []string{"上海"})

	delivery := newDelivery(t, repo, mem, &recordingPublisher{}, now)

	// 1) 地域不匹配
	result, err := delivery.Select(ctx, appdelivery.Request{UserID: 1, City: "北京", Now: now})
	if !errors.Is(err, application.ErrNoAdFill) {
		t.Fatalf("期望 ErrNoAdFill，实际 %v", err)
	}
	if result == nil || result.Skipped["city: 地域不匹配"] != 1 {
		t.Fatalf("应记录地域拦截原因，实际 %+v", result)
	}

	// 2) 广告暂停
	//
	// 注意这里断言的是"没有广告可投"，而不是"status 过滤器拦了 1 条"：
	// 被暂停的广告在**召回阶段**（ListRunning 的 SQL 条件）就被排除了，
	// 根本走不到过滤链。链里的 statusFilter 是冗余防线（防止将来有人把
	// 召回改成"取全部状态"而忘记补判断），它由下面的单测直接验证。
	if err := repo.UpdateStatus(ctx, 1, domainad.AdPaused); err != nil {
		t.Fatalf("暂停广告失败: %v", err)
	}
	result, err = delivery.Select(ctx, appdelivery.Request{UserID: 1, City: "上海", Now: now})
	if !errors.Is(err, application.ErrNoAdFill) {
		t.Fatalf("暂停后应无广告可投，实际 %v", err)
	}
	if len(result.Skipped) != 0 {
		t.Fatalf("召回阶段已排除，链里不应有拦截记录，实际 %+v", result.Skipped)
	}

	// 3) status 过滤器本身（直接测，不经过召回）
	paused := &domainad.Ad{Status: domainad.AdPaused, BidFen: 100, LandingURL: "https://e.com"}
	chain := appdelivery.NewChain(appdelivery.NewStatusFilter())
	if ok, reason := chain.Check(ctx, paused, appdelivery.Request{City: "上海", Now: now}); ok || reason == "" {
		t.Fatalf("暂停广告应被链拦下并给出原因，实际 ok=%v reason=%q", ok, reason)
	}
}

// TestFrequencyCapBlocksRepeatedImpressions 验证频控生效。
func TestFrequencyCapBlocksRepeatedImpressions(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 18, 10, 0, 0, 0, time.UTC)
	repo := testkit.NewAds()
	mem := testkit.NewCache()
	newAd(t, repo, 1, domainad.BidCPC, 200, 10000, nil)
	delivery := newDelivery(t, repo, mem, &recordingPublisher{}, now)

	for i := 0; i < 3; i++ {
		if _, err := delivery.Select(ctx, appdelivery.Request{UserID: 42, City: "上海", Now: now}); err != nil {
			t.Fatalf("第 %d 次投放应成功: %v", i+1, err)
		}
	}
	result, err := delivery.Select(ctx, appdelivery.Request{UserID: 42, City: "上海", Now: now})
	if !errors.Is(err, application.ErrNoAdFill) {
		t.Fatalf("超过频控后应无广告可投，实际 %v", err)
	}
	if result.Skipped["frequency: 触发频控"] != 1 {
		t.Fatalf("应记录频控原因，实际 %+v", result.Skipped)
	}
}

// TestBudgetExhaustedSkipsToNextAd 验证预算耗尽的广告会被跳过、由次高价补位。
func TestBudgetExhaustedSkipsToNextAd(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 18, 10, 0, 0, 0, time.UTC)
	repo := testkit.NewAds()
	mem := testkit.NewCache()

	// 高价但预算只有 5 分（一次曝光就花完），低价但预算充足。
	expensive := newAd(t, repo, 1, domainad.BidCPM, 5000, 5, nil)
	cheap := newAd(t, repo, 2, domainad.BidCPM, 1000, 100000, nil)

	delivery := newDelivery(t, repo, mem, &recordingPublisher{}, now)

	// 第一次：高价广告赢，扣掉 5 分把预算花光。
	first, err := delivery.Select(ctx, appdelivery.Request{UserID: 1, City: "上海", Now: now})
	if err != nil {
		t.Fatalf("第一次投放失败: %v", err)
	}
	if first.AdID != expensive.ID {
		t.Fatalf("第一次应由高价广告胜出，实际 %d", first.AdID)
	}

	// 第二次：高价广告被预算过滤器拦下，应该轮到低价广告（补位）。
	second, err := delivery.Select(ctx, appdelivery.Request{UserID: 2, City: "上海", Now: now})
	if err != nil {
		t.Fatalf("第二次投放失败: %v", err)
	}
	if second.AdID != cheap.ID {
		t.Fatalf("预算耗尽后应由次高价补位，实际 %d", second.AdID)
	}
	if second.Skipped["budget: 预算已耗尽"] != 1 {
		t.Fatalf("应记录预算拦截原因，实际 %+v", second.Skipped)
	}
}

// TestInvalidClickToken 验证过期/伪造凭证不会计费。
func TestInvalidClickToken(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 18, 10, 0, 0, 0, time.UTC)
	repo := testkit.NewAds()
	mem := testkit.NewCache()
	newAd(t, repo, 1, domainad.BidCPC, 200, 10000, nil)
	delivery := newDelivery(t, repo, mem, &recordingPublisher{}, now)

	if _, _, err := delivery.Click(ctx, "clk-伪造"); !errors.Is(err, application.ErrInvalidClick) {
		t.Fatalf("伪造凭证应返回 ErrInvalidClick，实际 %v", err)
	}
}

// TestAuthRegisterLogin 覆盖注册登录与令牌校验的关键路径。
func TestAuthRegisterLogin(t *testing.T) {
	ctx := context.Background()
	accounts := testkit.NewAccounts()
	auth := appaccount.NewAuthService(accounts, testkit.NewCache(), "test-secret-at-least-16-chars")

	if _, err := auth.Register(ctx, "advertiser", "short"); !errors.Is(err, application.ErrWeakPassword) {
		t.Fatalf("弱密码应被拒绝，实际 %v", err)
	}
	account, err := auth.Register(ctx, "Advertiser", "password-123")
	if err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if account.Username != "advertiser" {
		t.Fatalf("用户名应统一小写，实际 %s", account.Username)
	}
	if _, err := auth.Register(ctx, "advertiser", "password-456"); !errors.Is(err, application.ErrUsernameTaken) {
		t.Fatalf("重复注册应返回 ErrUsernameTaken，实际 %v", err)
	}

	if _, _, err := auth.Login(ctx, "advertiser", "wrong-password"); !errors.Is(err, application.ErrInvalidCredentials) {
		t.Fatalf("错误密码应返回 ErrInvalidCredentials，实际 %v", err)
	}
	token, _, err := auth.Login(ctx, "advertiser", "password-123")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}

	accountID, err := auth.ParseToken(ctx, token)
	if err != nil || accountID != account.ID {
		t.Fatalf("令牌解析应返回账户 ID=%d，实际 %d err=%v", account.ID, accountID, err)
	}
	// 篡改令牌（改签名的最后一个字符）必须失败。
	tampered := token[:len(token)-2] + "xx"
	if _, err := auth.ParseToken(ctx, tampered); err == nil {
		t.Fatal("被篡改的令牌必须校验失败")
	}
}

// TestLogoutRevokesToken 验证"退出登录"真的让令牌失效——这是无状态 JWT 唯一缺失的能力。
//
// 它同时钉住三件事：
//  1. 退出后同一个令牌立刻 401（不是等 2 小时过期）；
//  2. 退出是**幂等**的：重复退出不报错；
//  3. 只吊销"当前这一个"令牌——同一账户的其它令牌仍然有效（否则等于把"退出一个设备"
//     做成了"全部设备下线"）。
func TestLogoutRevokesToken(t *testing.T) {
	ctx := context.Background()
	accounts := testkit.NewAccounts()
	mem := testkit.NewCache()
	auth := appaccount.NewAuthService(accounts, mem, "test-secret-at-least-16-chars")

	if _, err := auth.Register(ctx, "logout_user", "password-123"); err != nil {
		t.Fatalf("注册失败: %v", err)
	}

	// 同一账户登录两次 → 两个不同的令牌（各自的 jti）
	tokenA, _, err := auth.Login(ctx, "logout_user", "password-123")
	if err != nil {
		t.Fatalf("第一次登录失败: %v", err)
	}
	tokenB, _, err := auth.Login(ctx, "logout_user", "password-123")
	if err != nil {
		t.Fatalf("第二次登录失败: %v", err)
	}
	if tokenA == tokenB {
		t.Fatal("两次登录应得到不同令牌（jti 不同），否则无法只吊销其中一个")
	}

	// 退出前两个都可用
	if _, err := auth.ParseToken(ctx, tokenA); err != nil {
		t.Fatalf("退出前 tokenA 应有效: %v", err)
	}

	if err := auth.Logout(ctx, tokenA); err != nil {
		t.Fatalf("退出登录失败: %v", err)
	}

	// ① 被吊销的那个立刻失效
	if _, err := auth.ParseToken(ctx, tokenA); !errors.Is(err, application.ErrInvalidCredentials) {
		t.Fatalf("退出后 tokenA 应失效，实际 err=%v", err)
	}

	// ② 另一个令牌不受影响
	if _, err := auth.ParseToken(ctx, tokenB); err != nil {
		t.Fatalf("tokenB 不应受影响，实际 err=%v", err)
	}

	// ③ 幂等：重复退出不报错
	if err := auth.Logout(ctx, tokenA); err != nil {
		t.Fatalf("重复退出应幂等，实际 err=%v", err)
	}

	// ④ 伪造令牌退出也不报错（已经无效了，语义上就是"已退出"）
	if err := auth.Logout(ctx, "not-a-real-token"); err != nil {
		t.Fatalf("非法令牌退出应幂等返回 nil，实际 err=%v", err)
	}
}

// TestAdValidation 覆盖建广告时的校验（这些校验是 HTTP/gRPC 共用的）。
func TestAdValidation(t *testing.T) {
	ctx := context.Background()
	ads := testkit.NewAds()
	adService := appad.NewAdService(ads)

	cases := []struct {
		name  string
		input appad.CreateAdInput
		want  error
	}{
		{"空标题", appad.CreateAdInput{LandingURL: "https://e.com", BidType: domainad.BidCPC, BidFen: 100}, application.ErrInvalidInput},
		{"非法落地页", appad.CreateAdInput{Title: "t", LandingURL: "javascript:alert(1)", BidType: domainad.BidCPC, BidFen: 100}, application.ErrInvalidInput},
		{"出价为 0", appad.CreateAdInput{Title: "t", LandingURL: "https://e.com", BidType: domainad.BidCPC, BidFen: 0}, application.ErrInvalidInput},
		{"不支持的计费方式", appad.CreateAdInput{Title: "t", LandingURL: "https://e.com", BidType: "cpa", BidFen: 100}, application.ErrInvalidInput},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := adService.Create(ctx, testCase.input); !errors.Is(err, testCase.want) {
				t.Fatalf("期望 %v，实际 %v", testCase.want, err)
			}
		})
	}

	ad, err := adService.Create(ctx, appad.CreateAdInput{
		AdvertiserID: 1, Title: "正常广告", LandingURL: "https://e.com",
		BidType: domainad.BidCPC, BidFen: 100, Cities: []string{"上海", "上海", " 北京 "},
	})
	if err != nil {
		t.Fatalf("正常广告应创建成功: %v", err)
	}
	if ad.Status != domainad.AdDraft {
		t.Fatalf("新建广告应为草稿态（避免误投），实际 %s", ad.Status)
	}
	if strings.Join(ad.Cities, ",") != "上海,北京" {
		t.Fatalf("地域应去重并去除空格，实际 %v", ad.Cities)
	}
}

// TestBudgetBoundaryExactlyOneImpression 验证"预算刚好够一次曝光"这个边界。
//
// 为什么专门写这个用例：`>` 写成 `>=` 不会 panic、不会报错，只会让广告
// **提前停投**——广告主视角是"我明明还有预算，你怎么不投了"。这类 bug
// 只能靠边界值测试拦住，功能测试（预算远大于单次扣费）永远发现不了。
func TestBudgetBoundaryExactlyOneImpression(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 18, 10, 0, 0, 0, time.UTC)
	repo := testkit.NewAds()
	mem := testkit.NewCache()
	// CPM 出价 200000 分/千次曝光 → 单次曝光 200 分；日预算正好也是 200 分。
	ad := newAd(t, repo, 1, domainad.BidCPM, 200000, 200, []string{"上海"})
	if ad.DailyBudgetFen != 200 {
		t.Fatalf("用例前提被改动：日预算应恰好为 200")
	}

	delivery := newDelivery(t, repo, mem, &recordingPublisher{}, now)

	first, err := delivery.Select(ctx, appdelivery.Request{UserID: 1, City: "上海", Now: now})
	if err != nil || first.ChargeFen != 200 {
		t.Fatalf("预算刚好够时首播应成功并扣满 200 分，实际 charge=%d err=%v", first.ChargeFen, err)
	}

	second, err := delivery.Select(ctx, appdelivery.Request{UserID: 2, City: "上海", Now: now})
	if !errors.Is(err, application.ErrNoAdFill) {
		t.Fatalf("预算用尽后应无广告可投，实际 err=%v", err)
	}
	if second == nil || second.Skipped["budget: 预算已耗尽"] != 1 {
		t.Fatalf("应记录预算拦截原因，实际 %+v", second)
	}
}

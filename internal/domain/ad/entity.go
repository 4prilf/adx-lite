package domainad

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// BidType 是计费方式。
//
// 用 string 而不是 int：日志、报表、接口里都是可读的，排查时不用查字典；
// 代价是多几字节，对这个量级的系统完全不重要。
type BidType string

const (
	// BidCPC 按点击计费：出价是"每次点击多少钱"。
	BidCPC BidType = "cpc"
	// BidCPM 按曝光计费：出价是"每一千次曝光多少钱"。
	BidCPM BidType = "cpm"
)

// AdStatus 是广告状态。
type AdStatus string

const (
	// AdDraft 草稿：建好但没开投，默认状态。
	AdDraft AdStatus = "draft"
	// AdRunning 投放中。
	AdRunning AdStatus = "running"
	// AdPaused 已暂停。
	AdPaused AdStatus = "paused"
)

// Ad 是一条广告（本项目把"计划/单元/创意"压成一条，业务简单但链路完整）。
//
// 注意：这里**没有** gorm 标签、没有存储表示（Cities 是切片而不是逗号串）。
// 表结构在 infra/persistence/model.go，两者由转换函数连接。
type Ad struct {
	ID           int64
	AdvertiserID int64
	Title        string
	LandingURL   string

	BidType        BidType
	BidFen         int64
	DailyBudgetFen int64

	// Cities 是地域定向，空切片表示不限。
	Cities []string

	Status    AdStatus
	CreatedAt time.Time
}

// NewAd 创建一条草稿广告：清洗入参、校验字段级不变量、规范化地域。
//
// 为什么构造函数放在实体上而不是 service：这些规则描述的是"一条广告能不能存在"，
// 与"谁在调用"无关。放在 service 里，任何新入口（gRPC/后台脚本/CSV 导入）都得
// 记得再调一遍；放在实体上，构造即合法。
func NewAd(advertiserID int64, title, landingURL string, bidType BidType,
	bidFen, dailyBudgetFen int64, cities []string) (*Ad, error) {

	title = strings.TrimSpace(title)
	if title == "" || len([]rune(title)) > 128 {
		return nil, fmt.Errorf("%w: 标题必填且不超过 128 字", ErrInvalidAd)
	}

	landing, err := url.Parse(strings.TrimSpace(landingURL))
	if err != nil || (landing.Scheme != "http" && landing.Scheme != "https") || landing.Host == "" {
		return nil, fmt.Errorf("%w: 落地页必须是 http/https 绝对地址", ErrInvalidAd)
	}

	if bidFen <= 0 {
		return nil, fmt.Errorf("%w: 出价必须大于 0", ErrInvalidAd)
	}
	if dailyBudgetFen < 0 {
		return nil, fmt.Errorf("%w: 日预算不能为负", ErrInvalidAd)
	}

	return &Ad{
		AdvertiserID:   advertiserID,
		Title:          title,
		LandingURL:     landing.String(),
		BidType:        bidType,
		BidFen:         bidFen,
		DailyBudgetFen: dailyBudgetFen,
		Cities:         NormalizeCities(cities),
		Status:         AdDraft,
	}, nil
}

// CanServe 判断当前是否可投。
func (a *Ad) CanServe() bool {
	return a != nil && a.Status == AdRunning && a.BidFen > 0 && a.LandingURL != ""
}

// MatchesCity 判断地域定向是否命中（空表示不限）。
func (a *Ad) MatchesCity(city string) bool {
	if a == nil {
		return false
	}
	if len(a.Cities) == 0 {
		return true
	}
	city = strings.TrimSpace(city)
	if city == "" {
		// 定了地域但请求没带地域：不投。宁可少投，也不要把外地广告投给用户。
		return false
	}
	for _, item := range a.Cities {
		if strings.EqualFold(item, city) {
			return true
		}
	}
	return false
}

// NormalizeCities 清理并去重地域列表（保序）。空结果表示"不限"。
//
// "怎么存"（逗号串）不在这里：那是 infra/persistence 的转换函数的事。
func NormalizeCities(cities []string) []string {
	seen := make(map[string]struct{}, len(cities))
	result := make([]string, 0, len(cities))
	for _, city := range cities {
		trimmed := strings.TrimSpace(city)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, trimmed)
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

// ClickToken 是点击凭证的内容。
//
// 放在 domain 而不是 cache 包：它是"一次投放产出的计费依据"，属于业务概念；
// Redis 只是它的存储介质（换成 cookie/加密参数也一样成立）。
//
// 价格在**签发时冻结**：出价之后可能被广告主改掉，
// 但"这次点击该收多少钱"在签发那一刻就定死了，否则历史账单会随改价而变。
type ClickToken struct {
	AdID         int64  `json:"ad_id"`
	AdvertiserID int64  `json:"advertiser_id"`
	PriceFen     int64  `json:"price_fen"`
	City         string `json:"city"`
	Device       string `json:"device"`
	LandingURL   string `json:"landing_url"`
	BidType      string `json:"bid_type"`
	// BudgetFen 是签发时的日预算上限（0=不限）。
	// 带上它是为了点击时少一次数据库查询——点击在延迟的关键路径上。
	// 代价：广告主在凭证有效期内（默认 30 分钟）修改预算，对已签发的凭证不生效。
	BudgetFen int64 `json:"budget_fen"`
}

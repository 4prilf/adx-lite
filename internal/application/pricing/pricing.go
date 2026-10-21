package pricing

import (
	"adx-lite/internal/application"
	domainad "adx-lite/internal/domain/ad"
	"fmt"
)

// Pricing 是**计费策略**接口。
//
// 为什么用策略模式：计费方式是会持续增加的东西（CPC → CPM → oCPC → 按转化分成…）。
// 如果写成 `switch ad.BidType { case "cpc": ... }`，每加一种就要改这个 switch，
// 而且"排序分怎么算"和"什么时候收钱"会被揉在一起。
// 拆成接口后，加一种计费 = 新增一个文件 + 注册一行，不碰已有代码（开闭原则）。
type Pricing interface {
	// Name 返回计费方式名称（日志/报表用）。
	Name() string
	// ECPM 返回排序分：每千次曝光的期望收入（分）。
	// 不同计费方式必须折算到同一量纲，否则没法放在一起比较。
	ECPM(ad *domainad.Ad, pCTR float64) float64
	// ImpressionPrice 返回曝光时就要收的钱（分）。CPC 下是 0。
	ImpressionPrice(ad *domainad.Ad) int64
	// ClickPrice 返回点击时就要收的钱（分）。CPM 下是 0。
	ClickPrice(ad *domainad.Ad) int64
}

// cpcPricing 按点击计费。
type cpcPricing struct{}

func (cpcPricing) Name() string { return "cpc" }

// ECPM = 点击出价 × 预估点击率 × 1000（把"每次点击的钱"折算成"每千次曝光的钱"）。
func (cpcPricing) ECPM(ad *domainad.Ad, pCTR float64) float64 {
	return float64(ad.BidFen) * pCTR * 1000
}

// ImpressionPrice CPC 曝光不收费。
func (cpcPricing) ImpressionPrice(*domainad.Ad) int64 { return 0 }

// ClickPrice CPC 点击收一次出价。
func (cpcPricing) ClickPrice(ad *domainad.Ad) int64 { return ad.BidFen }

// cpmPricing 按千次曝光计费。
type cpmPricing struct{}

func (cpmPricing) Name() string { return "cpm" }

// ECPM CPM 的出价本身就是千次口径，直接拿来比。
func (cpmPricing) ECPM(ad *domainad.Ad, _ float64) float64 { return float64(ad.BidFen) }

// ImpressionPrice 单次曝光收 1/1000 的千次价。
//
// 注意整数除法：budgetFen 用"分"存，1 分以下的零头会被舍掉。
// 这里刻意向下取整（平台少收），而不是四舍五入——计费宁可少收也不要多收。
func (cpmPricing) ImpressionPrice(ad *domainad.Ad) int64 { return ad.BidFen / 1000 }

// ClickPrice CPM 点击不额外收费，但事件仍然要记（CTR 需要它）。
func (cpmPricing) ClickPrice(*domainad.Ad) int64 { return 0 }

// NewPricing 是**简单工厂**：按计费方式取策略。
//
// 工厂的价值在于"把选择逻辑集中到一处"：调用方不需要知道有哪些实现、
// 也不需要在业务代码里 import 具体类型。
func NewPricing(bidType domainad.BidType) (Pricing, error) {
	switch bidType {
	case domainad.BidCPC:
		return cpcPricing{}, nil
	case domainad.BidCPM:
		return cpmPricing{}, nil
	default:
		return nil, fmt.Errorf("%w: 不支持的计费方式 %q", application.ErrInvalidInput, bidType)
	}
}

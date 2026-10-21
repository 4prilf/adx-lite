package domainad_test

import (
	"errors"
	"strings"
	"testing"

	domainad "adx-lite/internal/domain/ad"
)

// 这些测试和 service 无关：不变量住在实体里，就该能在实体层被验证。
// 之前的写法把校验放在 AdService.Create，想测"标题过长"必须构造一个 service，
// 于是这条规则实际上只能靠接口测试覆盖。

func TestNewAdRejectsInvalidInput(t *testing.T) {
	cases := []struct {
		name    string
		title   string
		landing string
		bid     int64
		budget  int64
	}{
		{name: "空标题", title: "   ", landing: "https://e.com/a", bid: 100, budget: 100},
		{name: "标题过长", title: strings.Repeat("长", 129), landing: "https://e.com/a", bid: 100, budget: 100},
		{name: "落地页为空", title: "广告", landing: " ", bid: 100, budget: 100},
		{name: "落地页不是绝对地址", title: "广告", landing: "e.com/a", bid: 100, budget: 100},
		{name: "出价为 0", title: "广告", landing: "https://e.com/a", bid: 0, budget: 100},
		{name: "预算为负", title: "广告", landing: "https://e.com/a", bid: 100, budget: -1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ad, err := domainad.NewAd(1, tc.title, tc.landing, domainad.BidCPC, tc.bid, tc.budget, nil)
			if err == nil {
				t.Fatalf("应当拒绝，实际返回 %+v", ad)
			}
			if !errors.Is(err, domainad.ErrInvalidAd) {
				t.Fatalf("错误应包装 ErrInvalidAd，实际 %v", err)
			}
		})
	}
}

func TestNewAdNormalizesAndDefaultsToDraft(t *testing.T) {
	ad, err := domainad.NewAd(7, "  春季拉新  ", " https://e.com/promo ",
		domainad.BidCPC, 200, 10000, []string{"上海", " 北京 ", "上海", ""})
	if err != nil {
		t.Fatalf("创建失败: %v", err)
	}

	if ad.Status != domainad.AdDraft {
		t.Fatalf("新广告必须是草稿态，实际 %q", ad.Status)
	}
	if ad.Title != "春季拉新" {
		t.Fatalf("标题应被 Trim，实际 %q", ad.Title)
	}
	if ad.LandingURL != "https://e.com/promo" {
		t.Fatalf("落地页应被规范化，实际 %q", ad.LandingURL)
	}
	// 去重 + 去空 + 保序：存储表示（逗号串）只在实体内部出现。
	if strings.Join(ad.Cities, ",") != "上海,北京" {
		t.Fatalf("地域应去重去空后保持顺序，实际 %v", ad.Cities)
	}
	if ad.CanServe() {
		t.Fatalf("草稿态不该可投")
	}
	if !ad.MatchesCity("上海") || ad.MatchesCity("广州") {
		t.Fatalf("定向判断不对，cities=%v", ad.Cities)
	}
}

func TestNormalizeCitiesEmptyMeansAll(t *testing.T) {
	ad, err := domainad.NewAd(1, "广告", "https://e.com/a", domainad.BidCPM, 100, 100, nil)
	if err != nil {
		t.Fatalf("创建失败: %v", err)
	}
	if len(ad.Cities) != 0 {
		t.Fatalf("未指定地域应为空（表示不限），实际 %v", ad.Cities)
	}
	if !ad.MatchesCity("任意城市") {
		t.Fatalf("空地域应匹配任何城市")
	}
}

package router_test

import (
	domainevent "adx-lite/internal/domain/event"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"adx-lite/internal/application"
	appaccount "adx-lite/internal/application/account"
	appad "adx-lite/internal/application/ad"
	appdelivery "adx-lite/internal/application/delivery"
	appreport "adx-lite/internal/application/report"
	"adx-lite/internal/interfaces/http/router"
	"adx-lite/internal/testkit"
)

// 这个文件测的是**接口契约**（JSON 键名），不是业务逻辑。
//
// 为什么值得单独测：把响应从 gin.H 改成有类型的 struct 之后，最大的风险是
// "重构时悄悄改了字段名"。业务测试发现不了（它不关心键名），
// 冒烟脚本能发现但要起完整栈。契约测试是唯一又快又准的护栏。

type noopPublisher struct{}

func (noopPublisher) Publish(context.Context, domainevent.Event) error { return nil }

type client struct {
	t      *testing.T
	router *gin.Engine
	token  string
}

func newClient(t *testing.T) *client {
	t.Helper()
	gin.SetMode(gin.TestMode)

	store := testkit.New()
	cache := testkit.NewCache()

	auth := appaccount.NewAuthService(store.AccountsStore, cache, "contract-test-secret-16", application.WithTokenTTL(time.Hour))
	ads := appad.NewAdService(store.AdsStore)
	chain := appdelivery.DefaultChain(cache, cache, 3)
	delivery := appdelivery.NewDeliveryService(store.AdsStore, chain, cache, cache, cache, noopPublisher{},
		application.WithFreqLimit(3))
	report := appreport.NewReportService(store.AdsStore, store.EventsStore)

	return &client{t: t, router: router.New(auth, ads, delivery, report)}
}

// do 发一个请求，返回状态码与解析后的 JSON 对象。
func (c *client) do(method, path string, body any) (int, map[string]any) {
	c.t.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		payload, err := json.Marshal(body)
		if err != nil {
			c.t.Fatalf("序列化请求失败: %v", err)
		}
		reader = bytes.NewReader(payload)
	}

	request := httptest.NewRequest(method, path, reader)
	request.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
	recorder := httptest.NewRecorder()
	c.router.ServeHTTP(recorder, request)

	object := map[string]any{}
	if recorder.Body.Len() > 0 {
		if err := json.Unmarshal(recorder.Body.Bytes(), &object); err != nil {
			c.t.Fatalf("%s %s 响应不是 JSON 对象: %q", method, path, recorder.Body.String())
		}
	}
	return recorder.Code, object
}

// keys 返回 JSON 对象的键（排序后），用于和期望集合比较。
func keys(object map[string]any) []string {
	result := make([]string, 0, len(object))
	for key := range object {
		result = append(result, key)
	}
	sort.Strings(result)
	return result
}

func assertKeys(t *testing.T, label string, object map[string]any, want ...string) {
	t.Helper()
	sort.Strings(want)
	got := keys(object)
	if len(got) != len(want) {
		t.Fatalf("%s 的键集合不对\n实际: %v\n期望: %v", label, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s 的键集合不对\n实际: %v\n期望: %v", label, got, want)
		}
	}
}

func TestHTTPContract(t *testing.T) {
	c := newClient(t)

	// 1) 注册
	status, body := c.do(http.MethodPost, "/api/v1/accounts",
		map[string]string{"username": "contract_user", "password": "contract12345"})
	if status != http.StatusCreated {
		t.Fatalf("注册应 201，实际 %d %v", status, body)
	}
	assertKeys(t, "注册响应", body, "id", "username", "balance_fen")

	// 2) 登录
	status, body = c.do(http.MethodPost, "/api/v1/sessions",
		map[string]string{"username": "contract_user", "password": "contract12345"})
	if status != http.StatusOK {
		t.Fatalf("登录应 200，实际 %d %v", status, body)
	}
	assertKeys(t, "登录响应", body, "access_token", "token_type", "expires_in", "account")
	account, ok := body["account"].(map[string]any)
	if !ok {
		t.Fatalf("登录响应里的 account 应该是对象，实际 %T", body["account"])
	}
	assertKeys(t, "登录响应.account", account, "id", "username")
	c.token, _ = body["access_token"].(string)

	// 3) 建广告
	status, body = c.do(http.MethodPost, "/api/v1/ads", map[string]any{
		"title": "契约测试广告", "landing_url": "https://example.com/c",
		"bid_type": "cpc", "bid_fen": 300, "daily_budget_fen": 10000, "cities": []string{"公证城"},
	})
	if status != http.StatusCreated {
		t.Fatalf("建广告应 201，实际 %d %v", status, body)
	}
	assertKeys(t, "广告响应", body, "id", "title", "landing_url", "bid_type",
		"bid_fen", "daily_budget_fen", "cities", "status")
	adID := int64(body["id"].(float64))

	// 4) 列表
	status, body = c.do(http.MethodGet, "/api/v1/ads", nil)
	if status != http.StatusOK {
		t.Fatalf("列表应 200，实际 %d %v", status, body)
	}
	assertKeys(t, "广告列表响应", body, "items", "total")

	// 5) 投放：未开启 → filled=false + 原因
	status, body = c.do(http.MethodPost, "/api/v1/delivery/select",
		map[string]any{"user_id": 1, "city": "公证城", "device": "ios"})
	if status != http.StatusOK {
		t.Fatalf("投放应 200，实际 %d %v", status, body)
	}
	assertKeys(t, "无填充响应", body, "filled", "skipped")

	// 6) 开启后投放 → 完整字段
	if status, body = c.do(http.MethodPost, "/api/v1/ads/"+itoa(adID)+"/status",
		map[string]string{"status": "running"}); status != http.StatusOK {
		t.Fatalf("开启广告应 200，实际 %d %v", status, body)
	}
	status, body = c.do(http.MethodPost, "/api/v1/delivery/select",
		map[string]any{"user_id": 2, "city": "公证城", "device": "ios"})
	if status != http.StatusOK {
		t.Fatalf("投放应 200，实际 %d %v", status, body)
	}
	if body["filled"] != true {
		t.Fatalf("应投出广告，实际 %v", body)
	}
	assertKeys(t, "投放响应", body, "filled", "ad_id", "title", "landing_url", "click_url",
		"price_fen", "charge_fen", "bid_type", "score", "skipped")

	// 7) 报表
	status, body = c.do(http.MethodGet, "/api/v1/ads/"+itoa(adID)+"/report", nil)
	if status != http.StatusOK {
		t.Fatalf("报表应 200，实际 %d %v", status, body)
	}
	assertKeys(t, "报表响应", body, "ad_id", "date", "impressions", "clicks", "cost_fen", "ctr", "cpc_fen")

	// 8) 错误体：所有非 2xx 都是 {"error": ...}
	status, body = c.do(http.MethodPost, "/api/v1/ads", map[string]any{"title": ""})
	if status != http.StatusBadRequest {
		t.Fatalf("缺字段应 400，实际 %d %v", status, body)
	}
	assertKeys(t, "错误响应", body, "error")
}

// TestLogoutContract 验证退出登录端点的契约：204 No Content + 令牌立即失效 + 幂等。
//
// 为什么单独测而不是塞进 TestHTTPContract：那个测试断言的是"JSON 键集合"，
// 而 204 没有响应体；而且"吊销后 401"是状态迁移，需要独立的调用顺序。
func TestLogoutContract(t *testing.T) {
	c := newClient(t)

	if status, _ := c.do(http.MethodPost, "/api/v1/accounts",
		map[string]string{"username": "logout_contract", "password": "logout12345"}); status != http.StatusCreated {
		t.Fatalf("注册应 201，实际 %d", status)
	}
	status, body := c.do(http.MethodPost, "/api/v1/sessions",
		map[string]string{"username": "logout_contract", "password": "logout12345"})
	if status != http.StatusOK {
		t.Fatalf("登录应 200，实际 %d %v", status, body)
	}
	c.token, _ = body["access_token"].(string)

	// 退出前：受保护接口可用
	if status, _ := c.do(http.MethodGet, "/api/v1/ads", nil); status != http.StatusOK {
		t.Fatalf("退出前 /ads 应 200，实际 %d", status)
	}

	// 退出：204 且无响应体
	status, _ = c.do(http.MethodPost, "/api/v1/sessions/logout", nil)
	if status != http.StatusNoContent {
		t.Fatalf("退出登录应 204，实际 %d", status)
	}

	// 退出后：同一个令牌立即失效（不是等 2 小时过期）
	status, body = c.do(http.MethodGet, "/api/v1/ads", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("退出后应 401，实际 %d %v", status, body)
	}
	assertKeys(t, "401 错误体", body, "error")

	// 幂等：同一个令牌再退一次仍是 204（此时它已被吊销，鉴权会先拦下？
	// 不会——中间件先验签+查吊销，被吊销会 401。所以这里断言的是 401，
	// 说明"重复退出"在协议层表现为 401，而不是 500 或 204。）
	status, _ = c.do(http.MethodPost, "/api/v1/sessions/logout", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("已吊销令牌再退出应 401（中间件先拦），实际 %d", status)
	}
}

func itoa(value int64) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 20)
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

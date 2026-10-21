package ad

// 本文件只放**接口契约**（请求/响应结构）。

type createAdRequest struct {
	Title          string   `json:"title" binding:"required"`
	LandingURL     string   `json:"landing_url" binding:"required"`
	BidType        string   `json:"bid_type" binding:"required"`
	BidFen         int64    `json:"bid_fen" binding:"required"`
	DailyBudgetFen int64    `json:"daily_budget_fen"`
	Cities         []string `json:"cities"`
}

type statusRequest struct {
	Status string `json:"status" binding:"required"`
}

// adResponse 显式列出参字段：改表结构不会意外改接口契约。
type adResponse struct {
	ID             int64    `json:"id"`
	Title          string   `json:"title"`
	LandingURL     string   `json:"landing_url"`
	BidType        string   `json:"bid_type"`
	BidFen         int64    `json:"bid_fen"`
	DailyBudgetFen int64    `json:"daily_budget_fen"`
	Cities         []string `json:"cities"`
	Status         string   `json:"status"`
}

type adListResponse struct {
	Items []adResponse `json:"items"`
	Total int          `json:"total"`
}

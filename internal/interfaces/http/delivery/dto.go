package delivery

// 本文件只放**接口契约**（请求/响应结构）。
//
// selectResponse 与 noFillResponse 分成两个类型：
// "投出去了"和"没投出去"的 JSON 形状不同，而 `charge_fen: 0` 是有意义的值
// （CPC 曝光不收费），所以不能靠 omitempty 合并成一个结构。

type selectRequest struct {
	UserID int64  `json:"user_id"`
	City   string `json:"city" binding:"required"`
	Device string `json:"device"`
}

type selectResponse struct {
	Filled     bool           `json:"filled"`
	AdID       int64          `json:"ad_id"`
	Title      string         `json:"title"`
	LandingURL string         `json:"landing_url"`
	ClickURL   string         `json:"click_url"`
	PriceFen   int64          `json:"price_fen"`
	ChargeFen  int64          `json:"charge_fen"`
	BidType    string         `json:"bid_type"`
	Score      float64        `json:"score"`
	Skipped    map[string]int `json:"skipped"`
}

type noFillResponse struct {
	Filled  bool           `json:"filled"`
	Skipped map[string]int `json:"skipped"`
}

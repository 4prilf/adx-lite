package report

// 本文件只放**接口契约**（响应结构）。

type reportResponse struct {
	AdID        int64   `json:"ad_id"`
	Date        string  `json:"date"`
	Impressions int64   `json:"impressions"`
	Clicks      int64   `json:"clicks"`
	CostFen     int64   `json:"cost_fen"`
	CTR         float64 `json:"ctr"`
	CPC         float64 `json:"cpc_fen"`
}

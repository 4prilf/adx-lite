// Package report 是报表端点。
//
// 这是 application/report 的**读侧**入口（Daily）；同一个 service 的写侧
// ConsumeEvent 跑在 cmd/worker 里（Kafka 消费落库）。所以本包只做 DTO 翻译与错误映射，
// 归属校验与 CTR/CPC 口径都在 service 里——那两个是"只该实现一次"的东西。
package report

import (
	"net/http"

	"github.com/gin-gonic/gin"

	appreport "adx-lite/internal/application/report"
	"adx-lite/internal/infra/middleware"
	"adx-lite/internal/interfaces/http/respond"
)

// Handler 只持有报表服务。
type Handler struct {
	report *appreport.ReportService
}

// New 创建报表端点。
func New(report *appreport.ReportService) *Handler {
	return &Handler{report: report}
}

// Report 返回某广告当天的效果数据。
func (h *Handler) Report(c *gin.Context) {
	adID, ok := respond.PathID(c, "id")
	if !ok {
		return
	}
	daily, err := h.report.Daily(c.Request.Context(), middleware.AccountID(c), adID)
	if err != nil {
		respond.Failure(c, err)
		return
	}
	c.JSON(http.StatusOK, reportResponse{
		AdID:        daily.AdID,
		Date:        daily.Date,
		Impressions: daily.Impressions,
		Clicks:      daily.Clicks,
		CostFen:     daily.CostFen,
		CTR:         daily.CTR,
		CPC:         daily.CPC,
	})
}

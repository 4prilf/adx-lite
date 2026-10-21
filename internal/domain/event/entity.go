package domainevent

import "time"

// EventType 是事件类型。
type EventType string

const (
	// EventImpression 曝光。
	EventImpression EventType = "impression"
	// EventClick 点击。
	EventClick EventType = "click"
)

// Event 是一条**已经计费**的广告事件。
//
// PriceFen 在事件里而不是查询时算：价格一旦发生就不该随出价调整而改变，
// 否则历史报表会跟着变（对账时这是灾难）。
type Event struct {
	ID           string
	AdID         int64
	AdvertiserID int64
	Type         EventType
	City         string
	Device       string
	PriceFen     int64
	OccurredAt   time.Time
}

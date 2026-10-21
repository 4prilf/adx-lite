package persistenceevent

import (
	"time"

	domainevent "adx-lite/internal/domain/event"
)

// EventModel 映射 events 表。事件只追加，主键是业务生成的字符串 ID。
type EventModel struct {
	ID           string    `gorm:"column:id;type:varchar(64);primaryKey"`
	AdID         int64     `gorm:"column:ad_id;index;not null"`
	AdvertiserID int64     `gorm:"column:advertiser_id;index;not null"`
	Type         string    `gorm:"column:type;size:16;not null"`
	City         string    `gorm:"column:city;size:64;not null;default:''"`
	Device       string    `gorm:"column:device;size:16;not null;default:''"`
	PriceFen     int64     `gorm:"column:price_fen;not null;default:0"`
	OccurredAt   time.Time `gorm:"column:occurred_at;index;not null"`
}

func (EventModel) TableName() string { return "events" }

func eventToModel(event *domainevent.Event) *EventModel {
	return &EventModel{
		ID:           event.ID,
		AdID:         event.AdID,
		AdvertiserID: event.AdvertiserID,
		Type:         string(event.Type),
		City:         event.City,
		Device:       event.Device,
		PriceFen:     event.PriceFen,
		OccurredAt:   event.OccurredAt,
	}
}

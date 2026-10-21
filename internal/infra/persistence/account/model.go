package persistenceaccount

import (
	"time"
)

// AccountModel 映射 accounts 表。
//
// 这里是**持久化模型（PO）**：只描述表长什么样（列宽/索引/自增），不含业务规则。
type AccountModel struct {
	ID           int64     `gorm:"column:id;primaryKey;autoIncrement"`
	Username     string    `gorm:"column:username;size:64;uniqueIndex;not null"`
	PasswordHash string    `gorm:"column:password_hash;size:100;not null"`
	BalanceFen   int64     `gorm:"column:balance_fen;not null;default:0"`
	CreatedAt    time.Time `gorm:"column:created_at;autoCreateTime"`
}

// TableName 固定表名：不依赖 GORM 的复数化规则（改名会静默改表）。
func (AccountModel) TableName() string { return "accounts" }

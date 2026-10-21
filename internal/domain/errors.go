// Package domain 只保留**跨聚合共享**的词汇：仓储层的两个哨兵错误。
//
// 每个聚合自己的实体、不变量、仓储接口都在子包里：
//   - domain/account  账户（Account + Repository）
//   - domain/ad       广告（Ad / BidType / ClickToken + Repository）
//   - domain/event    事件（Event / Stats + Repository）
//
// 为什么按聚合拆子包：一个聚合的改动（加字段、加不变量、加查询）应该只落在一个目录里；
// 而且"广告"这个概念在四层里都有，目录名一致时找代码是线性的。
package domain

var (
	// ErrNotFound 是仓储层的统一"没找到"错误。
	// 上层只判这一个值，不需要知道是 sql.ErrNoRows 还是别的。
	ErrNotFound = errNotFound{}

	// ErrDuplicate 表示唯一键冲突（把"重复写入"从错误里区分出来）。
	ErrDuplicate = errDuplicate{}
)

type errNotFound struct{}

func (errNotFound) Error() string { return "record not found" }

type errDuplicate struct{}

func (errDuplicate) Error() string { return "duplicate record" }

// Package persistence 是 GORM 这一侧的基础设施装配：连接池 + 错误翻译。
//
// 具体表的读写按聚合分在子包里：
//   - persistence/account  AccountModel + Migrate + Accounts
//   - persistence/ad       AdModel + Migrate + Ads
//   - persistence/event    EventModel + Migrate + Events
//
// 为什么建表（AutoMigrate）不放在 Open 里，而让子包各自提供 Migrate：
// 父包如果想在 Open 里迁移，就必须 import 子包的 model —— 而子包又要 import 父包
// 拿 Translate，形成环。把迁移显式提到组合根（cmd/server）既避免环，
// 也让"启动时会改表结构"这件事从隐式副作用变成可见的一步。
package persistence

import (
	"errors"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"

	"adx-lite/internal/domain"
)

// Open 建立连接池并设置池参数（不建表，见包注释）。
func Open(dsn string) (*gorm.DB, error) {
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
		// 默认事务关掉：单条写入不需要额外包事务，性能更好、行为更可预期。
		SkipDefaultTransaction: true,
	})
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(50)
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)
	return db, nil
}

// Translate 把驱动错误翻译成领域层的统一错误。
//
// 上层只需要判断 domain.ErrNotFound / domain.ErrDuplicate，不应该认识 MySQL 错误码。
// 导出是因为各聚合的仓储子包都要用它——这是 infra 内部的共享工具，不进 domain。
func Translate(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.ErrNotFound
	}
	var mysqlErr *mysqlDriver.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		return domain.ErrDuplicate
	}
	return err
}

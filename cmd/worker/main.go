// Command worker 消费 Kafka 事件并落库。
//
// 为什么和 server 分成两个进程：
//   - 消费能力要独立扩缩容（流量涨了不等于事件量按同比例涨）；
//   - 消费出问题（比如某条消息处理慢）不应该影响投放请求。
//
// 这两条是"进程隔离"带来的架构收益，比把消费者塞进 HTTP 服务里更稳。
package main

import (
	domainevent "adx-lite/internal/domain/event"
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	appreport "adx-lite/internal/application/report"
	"adx-lite/internal/infra/config"
	"adx-lite/internal/infra/mq"
	"adx-lite/internal/infra/persistence"
	persistencead "adx-lite/internal/infra/persistence/ad"
	persistenceevent "adx-lite/internal/infra/persistence/event"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("配置错误: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := persistence.Open(cfg.MySQLDSN)
	if err != nil {
		log.Fatalf("连接 MySQL 失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalf("获取连接池失败: %v", err)
	}
	defer sqlDB.Close()

	// 消费端的职责很窄：把事件幂等落库。报表/下游分析都从这里读。
	//
	// 注意 ReportService 在这里**只有写侧**被用到（ConsumeEvent）。它的读侧方法 Daily
	// 由 server 的 GET /ads/:id/report 调用——同一个 service 被两个进程从两端使用，
	// 因为"事件落库"与"按天聚合事件"是同一份数据（events 表）的两端。
	// 所以传入的 Ads 仓储在消费路径上用不到，是构造函数要求两个仓储带来的多余装配。
	//
	// 这里也**没有路由/分发**：Kafka 只有一个 handler，事件类型（impression/click）
	// 在写入侧不区分，只有读侧聚合时（Events.Stats 的 CASE WHEN）才分开统计。
	reportService := appreport.NewReportService(persistencead.NewAds(db), persistenceevent.NewEvents(db))

	consumer := mq.NewConsumer(cfg.KafkaBrokers, cfg.KafkaTopic, cfg.KafkaGroupID)
	log.Printf("开始消费 topic=%s group=%s", cfg.KafkaTopic, cfg.KafkaGroupID)

	err = consumer.Run(ctx, func(ctx context.Context, event domainevent.Event) error {
		// Insert 本身是幂等的（主键冲突忽略），所以 Kafka 重复投递不会造成重复计数。
		return reportService.ConsumeEvent(ctx, event)
	})
	if err != nil {
		log.Fatalf("消费异常退出: %v", err)
	}
	log.Println("已优雅退出")
}

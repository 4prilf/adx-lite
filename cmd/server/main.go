// Command server 启动 HTTP 与 gRPC 两个入口。
//
// 两个入口共用同一套 service：HTTP 给广告主后台用（人要调试、要方便），
// gRPC 给媒体侧流量入口用（机器调用、强类型契约）。
//
// 用法：
//
//	go run ./cmd/server           # 需要 MySQL + Redis + Kafka（见 docker-compose.yml）
package main

import (
	domainaccount "adx-lite/internal/domain/account"
	domainad "adx-lite/internal/domain/ad"
	domainevent "adx-lite/internal/domain/event"
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"adx-lite/internal/application"
	appaccount "adx-lite/internal/application/account"
	appad "adx-lite/internal/application/ad"
	appdelivery "adx-lite/internal/application/delivery"
	appreport "adx-lite/internal/application/report"
	"adx-lite/internal/infra/cache"
	"adx-lite/internal/infra/config"
	"adx-lite/internal/infra/mq"
	"adx-lite/internal/infra/persistence"
	persistenceaccount "adx-lite/internal/infra/persistence/account"
	persistencead "adx-lite/internal/infra/persistence/ad"
	persistenceevent "adx-lite/internal/infra/persistence/event"
	"adx-lite/internal/interfaces/grpc"
	"adx-lite/internal/interfaces/http/router"

	"google.golang.org/grpc"
)

func main() {
	flag.Parse() // 目前没有参数，保留是为了让 -h 可用

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("配置错误: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app, err := build(ctx, cfg)
	if err != nil {
		log.Fatalf("启动失败: %v", err)
	}
	defer app.close()

	httpServer := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           app.router,
		ReadHeaderTimeout: 5 * time.Second,
	}
	// gRPC 侧显式挂 interceptor：HTTP 有 gin.Recovery() + RequestLog()，gRPC 默认两样都没有。
	//
	// 顺序有语义（ChainUnaryInterceptor 的第一个在最外层）：
	//  1) UnaryInterceptor（recover + 访问日志）必须最外——否则鉴权里 panic 没人接；
	//  2) APIKeyInterceptor 在内层——它拒绝的请求同样会被外层记一条 Unauthenticated 日志。
	grpcServer := interfacesgrpc.NewServerInstance(
		interfacesgrpc.NewServer(app.delivery),
		grpc.ChainUnaryInterceptor(
			interfacesgrpc.UnaryInterceptor(nil),
			interfacesgrpc.APIKeyInterceptor(cfg.GRPCAPIKey),
		),
	)
	if cfg.GRPCAPIKey == "" {
		log.Println("警告：GRPC_API_KEY 未配置，gRPC 投放入口不做鉴权（仅限本地开发；生产必须配置或改为内网/mTLS）")
	}

	go func() {
		log.Printf("HTTP 监听 %s", cfg.HTTPAddr)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("HTTP 异常退出: %v", err)
			stop()
		}
	}()

	go func() {
		listener, err := interfacesgrpc.Listen(cfg.GRPCAddr)
		if err != nil {
			log.Printf("gRPC 监听失败: %v", err)
			stop()
			return
		}
		log.Printf("gRPC 监听 %s", cfg.GRPCAddr)
		if err := grpcServer.Serve(listener); err != nil {
			log.Printf("gRPC 异常退出: %v", err)
			stop()
		}
	}()

	<-ctx.Done()
	log.Println("收到退出信号，开始优雅关闭")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutdownCtx)
	grpcServer.GracefulStop()
}

// app 持有运行期依赖，close 负责按反序释放。
type app struct {
	router   http.Handler
	delivery *appdelivery.DeliveryService
	closers  []func() error
}

// closeAll 关闭一组资源。启动中途失败时用它回滚，避免半初始化状态泄漏连接。
func closeAll(closers []func() error) {
	for _, close := range closers {
		if err := close(); err != nil {
			log.Printf("关闭资源失败: %v", err)
		}
	}
}

func (a *app) close() {
	for i := len(a.closers) - 1; i >= 0; i-- {
		if err := a.closers[i](); err != nil {
			log.Printf("关闭资源失败: %v", err)
		}
	}
}

// deps 是"基础设施装配"的结果：一组能力，由组合根一次装配好。
//
// 单独抽这个结构的目的不是"支持多种实现"（目前只有一套），而是让 build() 只负责
// 连线：读它的人一眼看到"服务依赖什么"，而不是在一堆初始化代码里翻。
type deps struct {
	accounts  domainaccount.Repository
	ads       domainad.Repository
	events    domainevent.Repository
	budget    application.BudgetStore
	spender   application.BudgetSpender
	deduper   application.ClickDeduper
	clicks    application.ClickStore
	limiter   application.FrequencyLimiter
	publisher mq.Publisher
	// revoker 是 JWT 吊销名单（退出登录用）。
	revoker application.TokenRevoker
	closers []func() error
}

// productionDeps 装配 MySQL + Redis + Kafka。
//
// 注意错误路径要自己回滚：中途失败时已经建立的连接必须关掉。
// （"进程马上退出了所以泄露无所谓"是侥幸，不是设计。）
func productionDeps(ctx context.Context, cfg *config.Config) (*deps, error) {
	d := &deps{}

	db, err := persistence.Open(cfg.MySQLDSN)
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	d.closers = append(d.closers, sqlDB.Close)
	// 建表是显式一步（组合根负责），不在 Open 里偷偷做。
	if err := persistenceaccount.Migrate(db); err != nil {
		return nil, err
	}
	if err := persistencead.Migrate(db); err != nil {
		return nil, err
	}
	if err := persistenceevent.Migrate(db); err != nil {
		return nil, err
	}
	d.accounts = persistenceaccount.NewAccounts(db)
	d.ads = persistencead.NewAds(db)
	d.events = persistenceevent.NewEvents(db)

	redisClient, err := cache.New(ctx, cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB)
	if err != nil {
		closeAll(d.closers) // 别把刚连上的 MySQL 漏掉
		return nil, err
	}
	d.closers = append(d.closers, redisClient.Close)
	d.budget, d.spender, d.deduper, d.clicks, d.limiter = redisClient, redisClient, redisClient, redisClient, redisClient
	d.revoker = redisClient

	producer := mq.NewKafka(cfg.KafkaBrokers, cfg.KafkaTopic)
	d.closers = append(d.closers, producer.Close)
	d.publisher = producer

	return d, nil
}

// build 是**组合根**：选一套装配，然后把依赖显式连起来。
//
// 好处很直接——想知道"服务依赖了哪些组件、用了哪个实现"，读这一个函数就够了。
// 所以本项目的原则是：依赖装配只能出现在这里（和 cmd/worker 里），
// 任何包内都不许 new 全局单例；也不许把"要不要用 Redis"这类判断塞进 service。
func build(ctx context.Context, cfg *config.Config) (*app, error) {
	d, err := productionDeps(ctx, cfg)
	if err != nil {
		return nil, err
	}

	// revoker 用同一份 Redis：JWT 的吊销名单本身也是"短生命周期数据"，
	// 没必要为它引入第二个存储。
	auth := appaccount.NewAuthService(d.accounts, d.revoker, cfg.JWTSecret, application.WithTokenTTL(cfg.JWTTTL))
	adService := appad.NewAdService(d.ads)
	chain := appdelivery.DefaultChain(d.budget, d.limiter, cfg.BurstLimit)
	delivery := appdelivery.NewDeliveryService(d.ads, chain, d.spender, d.deduper, d.clicks, d.publisher,
		application.WithFreqLimit(cfg.BurstLimit))
	report := appreport.NewReportService(d.ads, d.events)

	return &app{
		router:   router.New(auth, adService, delivery, report),
		delivery: delivery,
		closers:  d.closers,
	}, nil
}

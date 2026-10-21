package interfacesgrpc_test

import (
	domainad "adx-lite/internal/domain/ad"
	domainevent "adx-lite/internal/domain/event"
	"context"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

	adxv1 "adx-lite/api/gen/adx/v1"
	"adx-lite/internal/application"
	appdelivery "adx-lite/internal/application/delivery"
	"adx-lite/internal/interfaces/grpc"
	"adx-lite/internal/testkit"
)

// TestGRPCSelectAd 用 bufconn 在内存里跑一遍真实的 gRPC 调用。
//
// 为什么不在测试里跳过 gRPC：这个项目特意保留了"HTTP 与 gRPC 共用同一 service"的架构，
// 那么两个入口都必须有测试。bufconn 不需要真实端口，跑得快也不会互相干扰。
func TestGRPCSelectAd(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 18, 10, 0, 0, 0, time.UTC)

	adsRepo := testkit.NewAds()
	ad := &domainad.Ad{
		AdvertiserID: 1, Title: "gRPC 测试广告", LandingURL: "https://example.com/p",
		BidType: domainad.BidCPC, BidFen: 300, DailyBudgetFen: 100000,
		Cities: []string{"上海"}, Status: domainad.AdRunning,
	}
	if err := adsRepo.Create(ctx, ad); err != nil {
		t.Fatalf("创建广告: %v", err)
	}

	mem := testkit.NewCache()
	chain := appdelivery.DefaultChain(mem, mem, 10)
	delivery := appdelivery.NewDeliveryService(adsRepo, chain, mem, mem, mem, noopPublisher{},
		application.WithClock(func() time.Time { return now }))
	server := interfacesgrpc.NewServer(delivery, interfacesgrpc.WithClock(func() time.Time { return now }))

	listener := bufconn.Listen(1 << 20)
	instance := interfacesgrpc.NewServerInstance(server)
	go func() {
		if err := instance.Serve(listener); err != nil {
			t.Logf("gRPC server 退出: %v", err)
		}
	}()
	defer instance.Stop()

	connection, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
			return listener.Dial()
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("建立连接: %v", err)
	}
	defer connection.Close()

	client := adxv1.NewDeliveryServiceClient(connection)

	// 1) 命中
	response, err := client.SelectAd(ctx, &adxv1.SelectAdRequest{UserId: 9527, City: "上海", Device: "ios"})
	if err != nil {
		t.Fatalf("SelectAd 失败: %v", err)
	}
	if !response.GetFilled() || response.GetAdId() != ad.ID {
		t.Fatalf("应投出广告 %d，实际 %+v", ad.ID, response)
	}
	if response.GetClickUrl() == "" || response.GetPriceFen() != 300 {
		t.Fatalf("返回内容不完整: %+v", response)
	}
	if response.GetScore() <= 0 {
		t.Fatalf("排序分应被返回（便于排查为什么它赢了），实际 %v", response.GetScore())
	}

	// 2) 没命中：filled=false + skipped 原因，而不是 error
	empty, err := client.SelectAd(ctx, &adxv1.SelectAdRequest{UserId: 9527, City: "广州"})
	if err != nil {
		t.Fatalf("没广告时不应返回 error（这是正常业务结果），实际 %v", err)
	}
	if empty.GetFilled() {
		t.Fatal("广州不应命中（广告只投上海）")
	}
	if len(empty.GetSkipped()) == 0 {
		t.Fatal("没命中时必须带回过滤原因，否则无法排查")
	}
}

type noopPublisher struct{}

func (noopPublisher) Publish(context.Context, domainevent.Event) error { return nil }

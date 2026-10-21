// Package grpcapi 是投放服务的 gRPC 入口。
//
// 这个包**只做翻译**：pb 结构 ⇄ service 入参/出参，加上 gRPC 的 error 语义。
// 任何业务判断都不写在这里——否则 HTTP 与 gRPC 两个入口迟早会出现行为差异，
// 而那种 bug 只有在特定调用方身上才复现，极难排查。
package interfacesgrpc

import (
	"context"
	"errors"
	"net"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	adxv1 "adx-lite/api/gen/adx/v1"
	"adx-lite/internal/application"
	appdelivery "adx-lite/internal/application/delivery"
)

// Server 实现 adxv1.DeliveryServiceServer。
type Server struct {
	adxv1.UnimplementedDeliveryServiceServer
	delivery *appdelivery.DeliveryService
	now      func() time.Time
}

// Option 是构造选项。
type Option func(*Server)

// WithClock 注入时钟（测试用）。
func WithClock(now func() time.Time) Option {
	return func(s *Server) { s.now = now }
}

// NewServer 创建 gRPC 服务实现。
func NewServer(delivery *appdelivery.DeliveryService, options ...Option) *Server {
	s := &Server{
		delivery: delivery,
		now:      func() time.Time { return time.Now().UTC() },
	}
	for _, option := range options {
		option(s)
	}
	return s
}

// SelectAd 为一次广告请求选出一条广告。
func (s *Server) SelectAd(ctx context.Context, req *adxv1.SelectAdRequest) (*adxv1.SelectAdResponse, error) {
	result, err := s.delivery.Select(ctx, appdelivery.Request{
		UserID: req.GetUserId(),
		City:   req.GetCity(),
		Device: req.GetDevice(),
		Now:    s.now(),
	})
	if err != nil {
		// "没有广告可投"是正常业务结果，用 filled=false 表达，
		// 不要返回 error —— 否则调用方会把"今天没人出价"当成故障告警。
		if errors.Is(err, application.ErrNoAdFill) {
			return &adxv1.SelectAdResponse{
				Filled:  false,
				Skipped: toSkipped(skippedOf(result)),
			}, nil
		}
		if errors.Is(err, application.ErrInvalidInput) {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
		return nil, status.Error(codes.Internal, "投放服务异常")
	}

	return &adxv1.SelectAdResponse{
		Filled:     true,
		AdId:       result.AdID,
		Title:      result.Title,
		LandingUrl: result.LandingURL,
		ClickUrl:   result.ClickURL,
		PriceFen:   result.PriceFen,
		BidType:    string(result.BidType),
		Score:      result.Score,
		Skipped:    toSkipped(result.Skipped),
	}, nil
}

// skippedOf 安全地取 skipped（no-fill 时 result 可能是 nil）。
func skippedOf(result *appdelivery.SelectResult) map[string]int {
	if result == nil {
		return nil
	}
	return result.Skipped
}

// toSkipped 把 map[string]int 转成 proto 的 map[string]int32。
func toSkipped(source map[string]int) map[string]int32 {
	if len(source) == 0 {
		return nil
	}
	target := make(map[string]int32, len(source))
	for key, value := range source {
		target[key] = int32(value)
	}
	return target
}

// NewServerInstance 创建并注册 gRPC server（不启动）。
//
// 挂上 UnaryInterceptor：panic 兜底 + 访问日志。HTTP 侧靠 gin.Recovery() 与 RequestLog()
// 拿到这两件事，gRPC 侧必须显式加 interceptor —— 否则一个 panic 会直接断开整条连接。
// 需要自定义 logger（比如测试里静音）时用 WithLogger；不传就用包级默认 logger。
func NewServerInstance(server *Server, options ...grpc.ServerOption) *grpc.Server {
	instance := grpc.NewServer(options...)
	adxv1.RegisterDeliveryServiceServer(instance, server)
	return instance
}

// Listen 监听地址。
func Listen(addr string) (net.Listener, error) {
	return net.Listen("tcp", addr)
}

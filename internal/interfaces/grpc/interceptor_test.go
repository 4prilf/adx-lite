package interfacesgrpc_test

import (
	"bytes"
	"context"
	"log"
	"net"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	adxv1 "adx-lite/api/gen/adx/v1"
	interfacesgrpc "adx-lite/internal/interfaces/grpc"
)

// panicServer 是一个"一定会 panic"的 gRPC service。
//
// 为什么需要它：UnaryInterceptor 的全部价值就是拦住 handler 里的 panic，
// 而正常路径永远不会 panic —— 只有注入一个会炸的实现，才能验证拦截真的生效。
type panicServer struct {
	adxv1.UnimplementedDeliveryServiceServer
}

func (panicServer) SelectAd(context.Context, *adxv1.SelectAdRequest) (*adxv1.SelectAdResponse, error) {
	panic("模拟 service 内部 panic")
}

// okServer 是"正常返回 no-fill"的 service，用于验证成功路径的访问日志。
type okServer struct {
	adxv1.UnimplementedDeliveryServiceServer
}

func (okServer) SelectAd(context.Context, *adxv1.SelectAdRequest) (*adxv1.SelectAdResponse, error) {
	// 顺便钉住协议约定：no-fill 是 filled=false + nil error，**不是** error。
	return &adxv1.SelectAdResponse{Filled: false, Skipped: map[string]int32{"city: 地域不匹配": 1}}, nil
}

// dialInterceptor 起一个带 interceptor 的 bufconn server，返回连好的客户端。
//
// 用 bufconn（内存管道）而不是真端口：测试不占端口、不受防火墙影响、也无需清理。
func dialInterceptor(t *testing.T, logger *log.Logger, register func(*grpc.Server)) adxv1.DeliveryServiceClient {
	t.Helper()

	listener := bufconn.Listen(1 << 20)
	instance := grpc.NewServer(grpc.UnaryInterceptor(interfacesgrpc.UnaryInterceptor(logger)))
	register(instance)
	go func() {
		if err := instance.Serve(listener); err != nil {
			t.Logf("gRPC server 退出: %v", err)
		}
	}()
	t.Cleanup(instance.Stop)

	connection, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("建立连接: %v", err)
	}
	t.Cleanup(func() { _ = connection.Close() })

	return adxv1.NewDeliveryServiceClient(connection)
}

// dialWithChain 起一个带自定义 interceptor 链的 bufconn server，返回连好的客户端。
//
// ChainUnaryInterceptor 的第一个在最外层，所以调用方传 [recovery, auth] 时，
// 鉴权拒绝的请求仍然会被 recovery 那层的访问日志记录下来。
func dialWithChain(t *testing.T, chain []grpc.UnaryServerInterceptor, register func(*grpc.Server)) adxv1.DeliveryServiceClient {
	t.Helper()

	listener := bufconn.Listen(1 << 20)
	instance := grpc.NewServer(grpc.ChainUnaryInterceptor(chain...))
	register(instance)
	go func() {
		if err := instance.Serve(listener); err != nil {
			t.Logf("gRPC server 退出: %v", err)
		}
	}()
	t.Cleanup(instance.Stop)

	connection, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("建立连接: %v", err)
	}
	t.Cleanup(func() { _ = connection.Close() })

	return adxv1.NewDeliveryServiceClient(connection)
}

// TestAPIKeyInterceptor 验证 gRPC 投放入口的预共享凭证：
//   - 不带 key → Unauthenticated；
//   - 带错 key → Unauthenticated（文案与"没带"完全相同，不给攻击者区分信号）；
//   - 带对 key → 放行进入业务。
func TestAPIKeyInterceptor(t *testing.T) {
	const key = "test-grpc-key-0123456789"

	var logBuffer bytes.Buffer
	logger := log.New(&logBuffer, "", 0)
	client := dialWithChain(t,
		[]grpc.UnaryServerInterceptor{
			interfacesgrpc.UnaryInterceptor(logger), // 外层：recover + 日志
			interfacesgrpc.APIKeyInterceptor(key),   // 内层：鉴权
		},
		func(instance *grpc.Server) { adxv1.RegisterDeliveryServiceServer(instance, okServer{}) },
	)

	cases := []struct {
		name     string
		metadata metadata.MD
		wantOK   bool
	}{
		{"没带 key", nil, false},
		{"带错 key", metadata.Pairs(interfacesgrpc.APIKeyMetadataKey, "wrong-key"), false},
		{"带对 key", metadata.Pairs(interfacesgrpc.APIKeyMetadataKey, key), true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.metadata != nil {
				ctx = metadata.NewOutgoingContext(ctx, tc.metadata)
			}
			response, err := client.SelectAd(ctx, &adxv1.SelectAdRequest{City: "上海"})

			if tc.wantOK {
				if err != nil {
					t.Fatalf("带对 key 应放行，实际 %v", err)
				}
				if response.GetFilled() {
					t.Fatal("okServer 固定返回 filled=false")
				}
				return
			}

			if err == nil {
				t.Fatal("应当被拒绝，实际放行了")
			}
			statusErr, ok := status.FromError(err)
			if !ok {
				t.Fatalf("应返回 gRPC status 错误，实际 %T", err)
			}
			if statusErr.Code() != codes.Unauthenticated {
				t.Fatalf("期望 Unauthenticated，实际 %s", statusErr.Code())
			}
			if strings.Contains(statusErr.Message(), key) {
				t.Fatalf("错误文案不能泄露期望的 key，实际 %q", statusErr.Message())
			}
			if strings.Contains(logBuffer.String(), key) {
				t.Fatal("访问日志不能打印 key 本身")
			}
		})
	}

	// 被拒绝的请求也应留下访问日志（由外层 UnaryInterceptor 记录），便于发现异常调用。
	if !strings.Contains(logBuffer.String(), "Unauthenticated") {
		t.Fatalf("鉴权失败应留下 Unauthenticated 访问日志，实际 %q", logBuffer.String())
	}
}

// TestAPIKeyInterceptorEmptyDisables 验证"留空 = 不校验"（本地开发默认行为）。
func TestAPIKeyInterceptorEmptyDisables(t *testing.T) {
	var logBuffer bytes.Buffer
	logger := log.New(&logBuffer, "", 0)
	client := dialWithChain(t,
		[]grpc.UnaryServerInterceptor{
			interfacesgrpc.UnaryInterceptor(logger),
			interfacesgrpc.APIKeyInterceptor(""), // 空 = 关闭鉴权
		},
		func(instance *grpc.Server) { adxv1.RegisterDeliveryServiceServer(instance, okServer{}) },
	)

	if _, err := client.SelectAd(context.Background(), &adxv1.SelectAdRequest{City: "上海"}); err != nil {
		t.Fatalf("未配置 key 时应放行（本地开发），实际 %v", err)
	}
}

// TestUnaryInterceptorRecoversPanic 验证三件事：
//  1. panic 不会断连接，而是变成一个正常的 gRPC 错误；
//  2. 错误码为 codes.Internal，文案与 HTTP 的 500 一致（"服务异常"，不泄露内部信息）；
//  3. 这一次调用仍然留下访问日志（否则线上只会看到一个"没有日志的失败请求"）。
func TestUnaryInterceptorRecoversPanic(t *testing.T) {
	var logBuffer bytes.Buffer
	logger := log.New(&logBuffer, "", 0)
	client := dialInterceptor(t, logger, func(instance *grpc.Server) {
		adxv1.RegisterDeliveryServiceServer(instance, panicServer{})
	})

	_, err := client.SelectAd(context.Background(), &adxv1.SelectAdRequest{City: "上海"})
	if err == nil {
		t.Fatal("panic 必须被转换成 error，而不是让客户端拿到空响应")
	}

	statusErr, ok := status.FromError(err)
	if !ok {
		t.Fatalf("应返回 gRPC status 错误，实际 %T: %v", err, err)
	}
	if statusErr.Code() != codes.Internal {
		t.Fatalf("panic 应映射为 codes.Internal，实际 %s", statusErr.Code())
	}
	if !strings.Contains(statusErr.Message(), "服务异常") {
		t.Fatalf("对外文案应与 HTTP 的 500 对齐（不泄露内部信息），实际 %q", statusErr.Message())
	}

	logs := logBuffer.String()
	if !strings.Contains(logs, "panic in") {
		t.Fatalf("日志里应记录 panic 详情，实际 %q", logs)
	}
	if !strings.Contains(logs, "Internal") {
		t.Fatalf("访问日志应记为 Internal，实际 %q", logs)
	}
	if !strings.Contains(logs, "/adx.v1.DeliveryService/SelectAd") {
		t.Fatalf("日志里应带方法名，实际 %q", logs)
	}
}

// TestUnaryInterceptorLogsSuccess 验证正常请求也留下访问日志（对齐 HTTP 的 RequestLog），
// 且 no-fill 这种"正常业务结果"记的是 OK 而不是错误码。
func TestUnaryInterceptorLogsSuccess(t *testing.T) {
	var logBuffer bytes.Buffer
	logger := log.New(&logBuffer, "", 0)
	client := dialInterceptor(t, logger, func(instance *grpc.Server) {
		adxv1.RegisterDeliveryServiceServer(instance, okServer{})
	})

	response, err := client.SelectAd(context.Background(), &adxv1.SelectAdRequest{City: "上海"})
	if err != nil {
		t.Fatalf("正常路径不应报错: %v", err)
	}
	if response.GetFilled() {
		t.Fatal("该假实现固定返回 filled=false")
	}
	if len(response.GetSkipped()) == 0 {
		t.Fatal("no-fill 时应带回 skipped，否则调用方无法排查")
	}
	if !strings.Contains(logBuffer.String(), "OK") {
		t.Fatalf("成功请求应记 OK 访问日志，实际 %q", logBuffer.String())
	}
}

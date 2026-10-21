package interfacesgrpc

import (
	"context"
	"crypto/subtle"
	"log"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// APIKeyMetadataKey 是客户端携带预共享凭证的 metadata 键。
//
// 用小写、带前缀的名字：gRPC 的 metadata 键必须是小写，带 x- 前缀是避免与
// gRPC 保留键（如 :authority、grpc-timeout）冲突的惯例。
const APIKeyMetadataKey = "x-adx-key"

// APIKeyInterceptor 校验媒体侧调用方带来的预共享 API Key。
//
// 为什么 gRPC 用 API Key 而不是 JWT：调用方是**机器**（媒体服务器），没有"登录"动作，
// 需要的是长期可轮换的服务凭证；JWT 是"人类用户一次登录、多次使用"的会话令牌，形态不匹配。
// 真实系统更常见的是 mTLS 或 `app_id + secret + 时间戳` 的签名（后者还能防重放），
// API Key 是这两者之间成本最低、又能挡住"裸暴露端口被刷"的中间档。
//
// **expected 为空时直接放行**：本地开发（`go run ./cmd/server`）不配这个环境变量也能跑，
// 但 cmd/server 会打印一条告警。生产必须配（compose 里已给开发值）。
//
// 三个实现细节值得注意：
//   - 用 crypto/subtle.ConstantTimeCompare 而不是 ==：字符串比较会在第一个不同的字节处
//     提前返回，攻击者可以靠响应时间逐字节猜出密钥（时序侧信道）；
//   - 缺失与错误返回**同一个** codes.Unauthenticated 与同一句文案：不给攻击者区分
//     "没带"和"带错了"的信号（与登录失败不区分"用户不存在/密码错"是同一个道理）；
//   - 错误文案不包含期望值，也不把 key 写进日志。
func APIKeyInterceptor(expected string) grpc.UnaryServerInterceptor {
	// 空 key = 关闭鉴权。这里返回 nil 也无妨（grpc 允许 nil interceptor），
	// 但返回一个显式放行的函数更利于阅读调用链。
	if expected == "" {
		return func(ctx context.Context, request any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
			return handler(ctx, request)
		}
	}

	expectedBytes := []byte(expected)
	return func(ctx context.Context, request any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		values := metadata.ValueFromIncomingContext(ctx, APIKeyMetadataKey)
		if len(values) == 0 {
			return nil, status.Error(codes.Unauthenticated, "缺少或错误的凭证")
		}
		if subtle.ConstantTimeCompare([]byte(values[0]), expectedBytes) != 1 {
			return nil, status.Error(codes.Unauthenticated, "缺少或错误的凭证")
		}
		return handler(ctx, request)
	}
}

// UnaryInterceptor 是 gRPC 侧的横切关注点：**panic 兜底 + 结构化访问日志**。
//
// 为什么必须有它：HTTP 那条链路最外层挂了 `gin.Recovery()`，而 gRPC 默认**没有**任何兜底——
// 一旦 handler（或它调用的 service）panic，整个 RPC 连接会直接断掉，客户端只看到一个
// 不明所以的传输层错误，日志里也没有线索。这是两个入口在容错维度上的唯一实质不对称。
//
// 与 HTTP 侧的对齐关系：
//
//	gin.Recovery()      → 这里的 recover，且对外统一 http.StatusInternalServerError
//	                      ↔ codes.Internal +"服务异常"（文案刻意一致：都不泄露内部信息）
//	RequestLog()        → 这里的一行访问日志（方法 + 耗时 + 状态码）
//	middleware.Auth     → gRPC 侧用 APIKeyInterceptor（凭证形态不同：机器用预共享 key，
//	                      人用 JWT 会话；见 APIKeyInterceptor 的注释）
//
// 返回 log.Logger 是为了让测试能注入一个丢弃式的 logger，不往测试输出里灌日志。
func UnaryInterceptor(logger *log.Logger) grpc.UnaryServerInterceptor {
	if logger == nil {
		logger = log.Default()
	}
	return func(ctx context.Context, request any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (response any, err error) {
		started := time.Now()

		// recover 必须写在这里而不是 handler 里：只有中间件能拦住 handler 的 panic。
		defer func() {
			if recovered := recover(); recovered != nil {
				logger.Printf("[grpc] panic in %s: %v", info.FullMethod, recovered)
				// 与 HTTP 的 500 文案保持一致，避免把内部信息泄露给调用方。
				response, err = nil, status.Error(codes.Internal, "服务异常")
			}
			// 注意顺序：先 recover 再记日志，这样 panic 的那次也会被记成 Internal。
			logger.Printf("[grpc] %s -> %s in %s", info.FullMethod, status.Code(err), time.Since(started).Round(time.Microsecond))
		}()

		return handler(ctx, request)
	}
}

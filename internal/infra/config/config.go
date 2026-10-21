// Package config 用环境变量加载配置（12-factor）。
//
// 学习版刻意不用 yaml 文件：环境变量 + 默认值 + 启动校验已经足够，
// 而且它天然适配 Docker/K8s（不用再做"配置文件挂载"这件事）。
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config 是服务的全部配置。
type Config struct {
	HTTPAddr string
	GRPCAddr string

	MySQLDSN string

	RedisAddr     string
	RedisPassword string
	RedisDB       int

	KafkaBrokers []string
	KafkaTopic   string
	KafkaGroupID string

	JWTSecret string
	JWTTTL    time.Duration

	// GRPCAPIKey 是媒体侧调用 gRPC 投放入口（:9090）的预共享凭证。
	//
	// 为什么 gRPC 用 API Key 而 HTTP 用 JWT：
	// gRPC 的调用方是**机器**（媒体服务器），没有"登录"这个动作，需要的是长期可轮换的
	// 服务凭证；JWT 是"人类用户一次登录、多次使用"的会话令牌，形态不匹配。
	// 真实系统更常见的是 mTLS 或 app_id+secret+时间戳 的签名（防重放），
	// API Key 是这两者之间成本最低的中间档。
	//
	// 为空表示**不校验**（本地开发默认），启动时会打印告警。
	GRPCAPIKey string

	// BurstLimit 单用户在同一广告上的每小时曝光上限（Redis 计数实现）。
	BurstLimit int
}

// Load 读取环境变量并做启动校验。
func Load() (*Config, error) {
	cfg := &Config{
		HTTPAddr:      env("HTTP_ADDR", ":8080"),
		GRPCAddr:      env("GRPC_ADDR", ":9090"),
		MySQLDSN:      env("MYSQL_DSN", "adx:adx@tcp(127.0.0.1:3306)/adx?charset=utf8mb4&parseTime=True&loc=Local"),
		RedisAddr:     env("REDIS_ADDR", "127.0.0.1:6379"),
		RedisPassword: env("REDIS_PASSWORD", ""),
		KafkaBrokers:  split(env("KAFKA_BROKERS", "127.0.0.1:9092")),
		KafkaTopic:    env("KAFKA_TOPIC", "adx.events"),
		KafkaGroupID:  env("KAFKA_GROUP_ID", "adx-worker"),
		JWTSecret:     env("JWT_SECRET", ""),
		JWTTTL:        envDuration("JWT_TTL", 2*time.Hour),
		GRPCAPIKey:    env("GRPC_API_KEY", ""),
		BurstLimit:    envInt("BURST_LIMIT", 3),
	}
	cfg.RedisDB = envInt("REDIS_DB", 0)

	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// validate 在启动阶段把错配置拦住。
//
// 特别是 JWT 密钥：弱密钥是**安全性问题**，不是运行时才发现的配置错误。
func (c *Config) validate() error {
	if err := c.validateSecret(); err != nil {
		return err
	}
	if c.MySQLDSN == "" {
		return fmt.Errorf("MYSQL_DSN 不能为空")
	}
	if c.RedisAddr == "" {
		return fmt.Errorf("REDIS_ADDR 不能为空")
	}
	if len(c.KafkaBrokers) == 0 {
		return fmt.Errorf("KAFKA_BROKERS 不能为空")
	}
	if c.JWTTTL <= 0 {
		return fmt.Errorf("JWT_TTL 必须为正")
	}
	// gRPC 的 API Key 允许为空（本地开发不校验），但一旦配置就必须够强——
	// 和 JWT_SECRET 同样的理由：弱凭证是安全问题，不是运行时才发现的配置错误。
	if c.GRPCAPIKey != "" && len(c.GRPCAPIKey) < 16 {
		return fmt.Errorf("GRPC_API_KEY 至少 16 个字符（当前 %d 个）；留空表示不校验", len(c.GRPCAPIKey))
	}
	return nil
}

func (c *Config) validateSecret() error {
	if len(c.JWTSecret) < 16 {
		return fmt.Errorf("JWT_SECRET 至少 16 个字符（当前 %d 个）", len(c.JWTSecret))
	}
	if c.JWTTTL <= 0 {
		return fmt.Errorf("JWT_TTL 必须为正")
	}
	return nil
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			return parsed
		}
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		if parsed, err := time.ParseDuration(value); err == nil {
			return parsed
		}
	}
	return fallback
}

func split(value string) []string {
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

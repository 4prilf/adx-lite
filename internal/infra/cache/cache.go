// Package cache 封装 Redis 的三件事：预算、点击凭证、频控。
//
// 为什么这三件事放 Redis：
//   - 预算：投放是高频并发写，MySQL 行锁扛不住，需要原子计数器；
//   - 点击凭证：点击是独立请求，需要"签发时定的价格"能被后续请求读到，且要自动过期；
//   - 频控：按用户计数，天然是短生命周期数据。
package cache

import (
	domainad "adx-lite/internal/domain/ad"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// 预算不足用 domainad.ErrBudgetExhausted：application 只判领域错误，
// 不需要（也不应该）认识"这个错误来自 Redis"。

// Client 是 Redis 客户端封装。
type Client struct {
	rdb *redis.Client
}

// New 创建客户端并连通性检查。
func New(ctx context.Context, addr string, password string, db int) (*Client, error) {
	rdb := redis.NewClient(&redis.Options{Addr: addr, Password: password, DB: db})
	if err := rdb.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("连接 Redis 失败: %w", err)
	}
	return &Client{rdb: rdb}, nil
}

// Close 关闭连接。
func (c *Client) Close() error { return c.rdb.Close() }

// Raw 暴露底层客户端（gRPC/健康检查等场景可能要用）。
func (c *Client) Raw() *redis.Client { return c.rdb }

// spendScript 是预算扣减的核心。
//
// 为什么必须用 Lua：`读余额 → 判断够不够 → 扣减` 如果分三次请求，
// 两个并发请求会同时看到"还够"，然后把预算扣成负数（超投）。
// Lua 脚本在 Redis 里单线程执行，天然是原子的。
//
// KEYS[1] 预算 key；KEYS[2] 幂等 key（可缺省）
// ARGV[1] 预算上限（分，0 表示不限）；ARGV[2] 本次扣减（分）；ARGV[3] 幂等 key 的 TTL（秒，0=不做幂等）
// 返回 {code, spent}：code 1=成功 2=预算不足 3=该笔已计费过（幂等命中）
//
// 幂等那一段是为**点击**路径加的：同一张点击门票可能被点多次（用户连点、浏览器预取、恶意重放），
// 而事件 ID 是随机的，落库时的主键冲突挡不住它们。只有把"这笔是否已计费"的标记与扣款放进
// 同一个原子脚本，才能保证"钱"和"账"都不重复——否则会出现
// "报表显示 1 次点击、实际扣了 2 次钱"这种账单与报表互相矛盾的状态。
//
// 投放（曝光扣费）路径不传幂等 key（ARGV[3]=0），行为与加这个特性之前完全一致。
var spendScript = redis.NewScript(`
local budget = tonumber(ARGV[1])
local amount = tonumber(ARGV[2])
local dedupeTTL = tonumber(ARGV[3]) or 0

if dedupeTTL > 0 and KEYS[2] then
  -- SET NX：只有第一次调用能写入成功；返回 false 说明这笔已经计过费
  if redis.call('SET', KEYS[2], '1', 'NX', 'EX', dedupeTTL) == false then
    local spentNow = tonumber(redis.call('GET', KEYS[1]) or '0')
    return {3, spentNow}
  end
end

local spent = tonumber(redis.call('GET', KEYS[1]) or '0')

if budget > 0 and spent + amount > budget then
  return {2, spent}
end

local newSpent = redis.call('INCRBY', KEYS[1], amount)
-- 预算 key 只在当天有效，过期自动清理，不需要定时任务
redis.call('EXPIRE', KEYS[1], 90000)
return {1, newSpent}
`)

// SpendBudget 原子扣减预算。预算为 0 表示不限。
//
// dedupeKey 非空时启用幂等：同一个 dedupeKey 的第二次扣减返回
// (0, true, nil) —— **不扣钱、也不报错**，由调用方决定后续行为
// （点击链路的处理是"照常跳转，但不再发事件"）。
// 投放（曝光）路径传空字符串，走原来的非幂等分支。
func (c *Client) SpendBudget(ctx context.Context, adID int64, date string, budgetFen int64, amountFen int64, dedupeKey string) (int64, bool, error) {
	if amountFen <= 0 {
		spent, err := c.SpentToday(ctx, adID, date)
		return spent, false, err
	}
	key := budgetKey(adID, date)
	keys := []string{key}
	dedupeTTL := 0
	if dedupeKey != "" {
		keys = append(keys, dedupeKey)
		// 幂等窗口 24 小时：点击门票本身 30 分钟就过期了，
		// 24 小时足以覆盖"同一张票被反复点"的真实场景，而且能自动清理。
		dedupeTTL = 86400
	}
	result, err := spendScript.Run(ctx, c.rdb, keys, budgetFen, amountFen, dedupeTTL).Slice()
	if err != nil {
		return 0, false, err
	}
	if len(result) != 2 {
		return 0, false, fmt.Errorf("预算脚本返回格式异常: %v", result)
	}
	code, _ := result[0].(int64)
	spent, _ := result[1].(int64)
	switch code {
	case 3:
		// 幂等命中：这笔钱以前已经扣过了
		return spent, true, nil
	case 2:
		return spent, false, domainad.ErrBudgetExhausted
	default:
		return spent, false, nil
	}
}

// ClickDedupeKey 返回某张点击门票对应的幂等 key。
//
// 由门票 ID 派生（而非随机），正是它让"同一张票只计一次费"成立。
// 与 budgetKey/clickKey/freqKey 一样，键格式是存储细节，所以留在本包。
func (c *Client) ClickDedupeKey(clickID string) string { return clickDedupeKey(clickID) }

func clickDedupeKey(clickID string) string { return "adx:clk-dedupe:" + clickID }

// SpentToday 返回今日已消耗（分）。
func (c *Client) SpentToday(ctx context.Context, adID int64, date string) (int64, error) {
	value, err := c.rdb.Get(ctx, budgetKey(adID, date)).Int64()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	return value, err
}

// SaveClick 保存点击凭证（内容类型定义在 model，这里只负责存储）。
func (c *Client) SaveClick(ctx context.Context, clickID string, token domainad.ClickToken, ttl time.Duration) error {
	payload, err := json.Marshal(token)
	if err != nil {
		return err
	}
	return c.rdb.Set(ctx, clickKey(clickID), payload, ttl).Err()
}

// 凭证失效同样用 domain 的哨兵，理由同上。

// LoadClick 读取点击凭证。
//
// 注意这里是 Bytes + json.Unmarshal，不是 Get().Scan(&token)：
// go-redis 的 Scan 只处理字符串/数字/字节，把 JSON 字符串扫进结构体会返回错误，
// 表现就是"凭证明明在 Redis 里，点击却一直 410"。内存实现直接存结构体，
// 这个 bug 在演示档位下永远不会暴露 —— 这正是"两套实现 = 两处知识"的代价。
func (c *Client) LoadClick(ctx context.Context, clickID string) (domainad.ClickToken, error) {
	var token domainad.ClickToken

	payload, err := c.rdb.Get(ctx, clickKey(clickID)).Bytes()
	if errors.Is(err, redis.Nil) {
		return token, domainad.ErrClickTokenMissing
	}
	if err != nil {
		return token, err
	}
	if err := json.Unmarshal(payload, &token); err != nil {
		// 解析失败说明存储格式不对（版本不匹配/写坏了），按"凭证无效"处理，
		// 但返回包装后的错误，日志里能看出是哪一种。
		return token, fmt.Errorf("%w: %v", domainad.ErrClickTokenMissing, err)
	}
	return token, nil
}

// AllowImpression 做频控：同一用户在同一广告上的小时级曝光上限。
//
// 用固定窗口计数（INCR + EXPIRE）而不是滑动窗口：
// 频控只需要一个近似上界，固定窗口内存是 O(1)，实现也简单。
// 返回 false 表示本次应跳过。
func (c *Client) AllowImpression(ctx context.Context, userID int64, adID int64, limit int) (bool, error) {
	if limit <= 0 {
		return true, nil
	}
	key := freqKey(userID, adID, time.Now())
	count, err := c.rdb.Incr(ctx, key).Result()
	if err != nil {
		return true, err // 频控失败不应该导致不投放，放行
	}
	if count == 1 {
		c.rdb.Expire(ctx, key, time.Hour)
	}
	return count <= int64(limit), nil
}

// Revoke 把某个 JWT 的 jti 加入吊销名单（退出登录）。
//
// TTL 由调用方给（= 该令牌的剩余有效期），这样名单里只会保留"还有用"的条目：
// 令牌过期后天然无效，名单条目也随之消失，不会无限增长。
func (c *Client) Revoke(ctx context.Context, tokenID string, ttl time.Duration) error {
	if tokenID == "" || ttl <= 0 {
		return nil
	}
	return c.rdb.Set(ctx, revocationKey(tokenID), "1", ttl).Err()
}

// IsRevoked 判断某个 jti 是否在吊销名单里。
//
// 用 EXISTS 而不是 GET：只需要"在不在"，不需要值；而且 EXISTS 的语义
// 自动包含"已过期 = 不在"，不用自己判断 TTL。
func (c *Client) IsRevoked(ctx context.Context, tokenID string) (bool, error) {
	if tokenID == "" {
		return false, nil
	}
	count, err := c.rdb.Exists(ctx, revocationKey(tokenID)).Result()
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func budgetKey(adID int64, date string) string {
	return fmt.Sprintf("adx:budget:%d:%s", adID, date)
}

// revocationKey 是 JWT 吊销名单的键：只存"已吊销"的令牌，正常情况几乎为空。
func revocationKey(tokenID string) string { return "adx:jwt-revoked:" + tokenID }

func clickKey(clickID string) string { return "adx:click:" + clickID }

func freqKey(userID int64, adID int64, now time.Time) string {
	return fmt.Sprintf("adx:freq:%d:%d:%s", userID, adID, now.Format("2006010215"))
}

package testkit

import (
	domainad "adx-lite/internal/domain/ad"
	"context"
	"fmt"
	"sync"
	"time"
	// 哨兵错误必须复用生产实现的那两个值：service 用 errors.Is 判断
	// "预算耗尽/凭证失效"，如果测试替身自己造一个新错误，判断永远不成立。
)

// Cache 是缓存的**测试替身**：预算扣减/点击凭证/频控三件事的语义与 Redis 实现对齐。
//
// 它唯一的用途是让单元测试离线跑完（11 个测试约 2 秒，不需要 MySQL/Redis/Kafka）。
// 它不会被编进 server/worker：只有 *_test.go 引用本包。
//
// 语义必须和 Redis 实现对齐：预算不会扣成负数、点击凭证会过期、频控按小时窗口。
// 对齐不等于等价——Redis 那条 Lua 脚本的实际行为它的测试碰不到，
// 这也是"两套实现 = 两处知识"的代价，需要在集成测试层补上。
type Cache struct {
	mu       sync.Mutex
	spent    map[string]int64
	billed   map[string]bool      // 点击幂等标记：key = ClickDedupeKey(clickID)
	revoked  map[string]time.Time // JWT 吊销名单：jti -> 过期时间
	clicks   map[string]clickEntry
	freq     map[string]freqEntry
	capacity int
}

type clickEntry struct {
	token     domainad.ClickToken
	expiresAt time.Time
}

type freqEntry struct {
	count     int
	expiresAt time.Time
}

// NewMemory 创建内存缓存。
func NewCache() *Cache {
	return &Cache{
		spent:   map[string]int64{},
		billed:  map[string]bool{},
		revoked: map[string]time.Time{},
		clicks:  map[string]clickEntry{},
		freq:    map[string]freqEntry{},
	}
}

// Close 实现与 Client 相同的接口（内存实现无需清理）。
func (m *Cache) Close() error { return nil }

// SpendBudget 原子的"检查并扣减"，返回 (扣减后已消耗, 是否幂等命中, error)。
//
// 用一把互斥锁保证原子性——这正对应 Redis 用 Lua 脚本保证原子性，
// 两者解决的是同一个问题：并发下不能投超预算。
//
// dedupeKey 非空时的幂等语义与 Redis 版**逐步对齐**：
// 先在"已计费"集合里查，命中则返回 (已消耗, true, nil) 且不改动任何状态；
// 未命中则登记后再走扣款分支。顺序很关键——Redis 那边 SET NX 也是先于扣款，
// 两套实现如果顺序不同，测试给出的就是错误的安全感。
func (m *Cache) SpendBudget(_ context.Context, adID int64, date string, budgetFen int64, amountFen int64, dedupeKey string) (int64, bool, error) {
	if amountFen <= 0 {
		spent, err := m.SpentToday(context.Background(), adID, date)
		return spent, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := budgetKey(adID, date)

	if dedupeKey != "" {
		if m.billed[dedupeKey] {
			return m.spent[key], true, nil
		}
		m.billed[dedupeKey] = true
	}

	spent := m.spent[key]
	if budgetFen > 0 && spent+amountFen > budgetFen {
		return spent, false, domainad.ErrBudgetExhausted
	}
	m.spent[key] = spent + amountFen
	return m.spent[key], false, nil
}

// ClickDedupeKey 与 Redis 实现同格式（键语义一致，便于用 redis-cli 对照看）。
func (m *Cache) ClickDedupeKey(clickID string) string { return "adx:clk-dedupe:" + clickID }

// SpentToday 返回今日已消耗。
func (m *Cache) SpentToday(_ context.Context, adID int64, date string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.spent[budgetKey(adID, date)], nil
}

// SaveClick 保存点击凭证。
func (m *Cache) SaveClick(_ context.Context, clickID string, token domainad.ClickToken, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.clicks[clickID] = clickEntry{token: token, expiresAt: time.Now().Add(ttl)}
	return nil
}

// LoadClick 读取点击凭证（过期视为不存在）。
func (m *Cache) LoadClick(_ context.Context, clickID string) (domainad.ClickToken, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.clicks[clickID]
	if !ok || time.Now().After(entry.expiresAt) {
		return domainad.ClickToken{}, domainad.ErrClickTokenMissing
	}
	return entry.token, nil
}

// Revoke 把令牌 jti 加入吊销名单（内存实现，带过期时间以对齐 Redis 的 TTL 语义）。
func (m *Cache) Revoke(_ context.Context, tokenID string, ttl time.Duration) error {
	if tokenID == "" || ttl <= 0 {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.revoked[tokenID] = time.Now().Add(ttl)
	return nil
}

// IsRevoked 判断令牌是否已被吊销（过期的名单条目视为不存在，与 Redis 的 TTL 一致）。
func (m *Cache) IsRevoked(_ context.Context, tokenID string) (bool, error) {
	if tokenID == "" {
		return false, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	expiresAt, ok := m.revoked[tokenID]
	if !ok {
		return false, nil
	}
	if time.Now().After(expiresAt) {
		delete(m.revoked, tokenID)
		return false, nil
	}
	return true, nil
}

// AllowImpression 频控（固定小时窗口）。
func (m *Cache) AllowImpression(_ context.Context, userID int64, adID int64, limit int) (bool, error) {
	if limit <= 0 {
		return true, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := freqKey(userID, adID, time.Now())
	entry := m.freq[key]
	if time.Now().After(entry.expiresAt) {
		entry = freqEntry{expiresAt: time.Now().Add(time.Hour)}
	}
	entry.count++
	m.freq[key] = entry
	return entry.count <= limit, nil
}

// 下面三个 key 助手与 internal/cache 里的实现同格式。
// 测试替身有独立存储，格式一致不是必需的，但保持一致能让"用 redis-cli 对照看"
// 这件事变得直接，也避免两套实现的键语义悄悄分叉。
func budgetKey(adID int64, date string) string {
	return fmt.Sprintf("adx:budget:%d:%s", adID, date)
}

func clickKey(clickID string) string { return "adx:click:" + clickID }

func freqKey(userID int64, adID int64, now time.Time) string {
	return fmt.Sprintf("adx:freq:%d:%d:%s", userID, adID, now.Format("2006010215"))
}

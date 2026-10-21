// Package memory 是 repository 接口的内存实现。
//
// 存在的理由有两个：
//  1. 单元测试不需要 MySQL —— service 层的行为可以纯内存验证；
//  2. 它证明了"面向接口"是真的：换实现时业务代码一行不改。
//
// 注意：它的语义必须与 MySQL 实现对齐（唯一键冲突、原子加款、事件幂等），
// 否则测试会给出错误的安全感。
package testkit

import (
	"adx-lite/internal/domain"
	domainaccount "adx-lite/internal/domain/account"
	domainad "adx-lite/internal/domain/ad"
	domainevent "adx-lite/internal/domain/event"
	"context"
	"sort"
	"sync"
	"time"
)

// Store 把三种仓储打包在一起，方便测试与本地演示。
type Store struct {
	AccountsStore *Accounts
	AdsStore      *Ads
	EventsStore   *Events
}

// New 创建一套空的内存存储。
func New() *Store {
	return &Store{
		AccountsStore: NewAccounts(),
		AdsStore:      NewAds(),
		EventsStore:   NewEvents(),
	}
}

// Accounts 是 AccountRepository 的内存实现。
type Accounts struct {
	mu     sync.RWMutex
	nextID int64
	byID   map[int64]*domainaccount.Account
	byName map[string]*domainaccount.Account
}

// NewAccounts 创建内存账户仓储。
func NewAccounts() *Accounts {
	return &Accounts{nextID: 1, byID: map[int64]*domainaccount.Account{}, byName: map[string]*domainaccount.Account{}}
}

// Create 插入账户（用户名重复返回 ErrDuplicate）。
func (r *Accounts) Create(_ context.Context, account *domainaccount.Account) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.byName[account.Username]; exists {
		return domain.ErrDuplicate
	}
	account.ID = r.nextID
	r.nextID++
	copied := *account
	r.byID[account.ID] = &copied
	r.byName[account.Username] = &copied
	return nil
}

// FindByUsername 按用户名查询。
func (r *Accounts) FindByUsername(_ context.Context, username string) (*domainaccount.Account, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	account, ok := r.byName[username]
	if !ok {
		return nil, domain.ErrNotFound
	}
	copied := *account
	return &copied, nil
}

// FindByID 按主键查询。
func (r *Accounts) FindByID(_ context.Context, id int64) (*domainaccount.Account, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	account, ok := r.byID[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	copied := *account
	return &copied, nil
}

// AddBalance 原子加款。
func (r *Accounts) AddBalance(_ context.Context, id int64, deltaFen int64) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	account, ok := r.byID[id]
	if !ok {
		return 0, domain.ErrNotFound
	}
	account.BalanceFen += deltaFen
	return account.BalanceFen, nil
}

// Ads 是 AdRepository 的内存实现。
type Ads struct {
	mu     sync.RWMutex
	nextID int64
	ads    map[int64]*domainad.Ad
}

// NewAds 创建内存广告仓储。
func NewAds() *Ads { return &Ads{nextID: 1, ads: map[int64]*domainad.Ad{}} }

// Create 插入广告。
func (r *Ads) Create(_ context.Context, ad *domainad.Ad) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	ad.ID = r.nextID
	r.nextID++
	copied := *ad
	r.ads[ad.ID] = &copied
	return nil
}

// FindByID 按主键查询。
func (r *Ads) FindByID(_ context.Context, id int64) (*domainad.Ad, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ad, ok := r.ads[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	copied := *ad
	return &copied, nil
}

// ListByAdvertiser 查询某广告主的广告。
func (r *Ads) ListByAdvertiser(_ context.Context, advertiserID int64) ([]*domainad.Ad, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var result []*domainad.Ad
	for _, ad := range r.ads {
		if ad.AdvertiserID == advertiserID {
			copied := *ad
			result = append(result, &copied)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID > result[j].ID })
	return result, nil
}

// ListRunning 返回可投广告，按出价倒序（与 MySQL 实现保持同一语义）。
func (r *Ads) ListRunning(_ context.Context, limit int) ([]*domainad.Ad, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var result []*domainad.Ad
	for _, ad := range r.ads {
		if ad.Status == domainad.AdRunning && ad.BidFen > 0 {
			copied := *ad
			result = append(result, &copied)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].BidFen != result[j].BidFen {
			return result[i].BidFen > result[j].BidFen
		}
		return result[i].ID < result[j].ID
	})
	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return result, nil
}

// UpdateStatus 更新状态。
func (r *Ads) UpdateStatus(_ context.Context, id int64, status domainad.AdStatus) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	ad, ok := r.ads[id]
	if !ok {
		return domain.ErrNotFound
	}
	ad.Status = status
	return nil
}

// Events 是 EventRepository 的内存实现。
type Events struct {
	mu     sync.RWMutex
	events map[string]*domainevent.Event
}

// NewEvents 创建内存事件仓储。
func NewEvents() *Events { return &Events{events: map[string]*domainevent.Event{}} }

// Insert 幂等写入。
func (r *Events) Insert(_ context.Context, event *domainevent.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.events[event.ID]; exists {
		return nil // 与 MySQL 的 ON DUPLICATE KEY DO NOTHING 一致：重复不算失败
	}
	copied := *event
	r.events[event.ID] = &copied
	return nil
}

// Stats 聚合时间窗口。
func (r *Events) Stats(_ context.Context, adID int64, since time.Time) (domainevent.Stats, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var stats domainevent.Stats
	for _, event := range r.events {
		if event.AdID != adID || event.OccurredAt.Before(since) {
			continue
		}
		switch event.Type {
		case domainevent.EventImpression:
			stats.Impressions++
		case domainevent.EventClick:
			stats.Clicks++
		}
		stats.CostFen += event.PriceFen
	}
	return stats, nil
}

// Count 返回事件条数（测试用）。
func (r *Events) Count() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.events)
}

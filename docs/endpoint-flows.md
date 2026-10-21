# 端点处理流程（router → handler → service → 端口/仓储）

本文逐条列出 [`internal/interfaces/http/router/router.go`](../internal/interfaces/http/router/router.go) 里注册的每一个端点：
**被请求时触发的完整调用链、每一步的业务判断、产生的副作用与错误映射**。

调用链图的机器生成版本见同目录 `callflow-*.md`（每条路由一份，虚线 = 静态推断的端口→实现绑定）。

---

## 0. 全局：中间件链与路由分组

```
engine.Use(gin.Recovery(), RequestLog(), CORS())        ← 全局，顺序有语义
│
├─ GET  /health                        公开
├─ /api/v1                             公开组
│   ├─ POST /accounts                  → account.Handler.Register
│   ├─ POST /sessions                  → account.Handler.Login
│   ├─ POST /delivery/select           → delivery.Handler.Select
│   └─ GET  /click                     → delivery.Handler.Click
└─ /api/v1  + middleware.Auth(auth)    鉴权组
    ├─ POST /ads                       → ad.Handler.CreateAd
    ├─ GET  /ads                       → ad.Handler.ListAds
    ├─ GET  /ads/:id                   → ad.Handler.GetAd
    ├─ POST /ads/:id/status            → ad.Handler.SetAdStatus
    ├─ GET  /ads/:id/report            → report.Handler.Report
    └─ POST /sessions/logout           → account.Handler.Logout（吊销当前 JWT）
```

**`middleware.Auth`（装饰器）的四个分支**（[middleware.go:39](../internal/infra/middleware/middleware.go#L39)）：

| 条件 | 行为 |
| --- | --- |
| `Authorization` 不以 `Bearer ` 开头 | `401 {"error":"缺少 Bearer 令牌"}`，`AbortWithStatusJSON` |
| `AuthService.ParseToken(raw)` 返回错误 | `401 {"error":"令牌无效或已过期"}` |
| 解析成功 | `c.Set("accountID", id)` → `c.Next()` |
| 未经过 Auth 的路由取 `AccountID(c)` | 返回 `0`（[middleware.go:57](../internal/infra/middleware/middleware.go#L57)），上层逻辑自然拒绝 |

`ParseToken` 内部用 `jwt.WithValidMethods(["HS256"])` 显式限定算法（防 alg 混淆攻击），
失败原因（过期/签名错/算法不对）对调用方一律是"无效或已过期"，不给攻击者区分信号。

**错误映射唯一出口**：[`respond.Failure`](../internal/interfaces/http/respond/respond.go#L33) 把 application 层 8 个哨兵错误映射成状态码。

| 哨兵错误 | 状态码 |
| --- | --- |
| `ErrInvalidInput` / `ErrWeakPassword` | 400 |
| `ErrInvalidCredentials` / `ErrInvalidClick` | 401 |
| `ErrForbidden` | 403 |
| `ErrAdNotFound` | 404 |
| `ErrUsernameTaken` | 409 |
| 其他（未预期） | 500，对外只给"服务异常" |

---

## 1. `GET /health`

**调用链**：匿名闭包 → `c.JSON(200, {"status":"ok"})`

无依赖、不查任何中间件，供 compose/K8s 健康检查用。

---

## 2. `POST /api/v1/accounts` — 注册广告主

**请求**：`{"username": "...", "password": "..."}`（两者 `binding:"required"`）

**调用链**

```
account.Handler.Register                                  http/account/handler.go:27
├─ c.ShouldBindJSON(&registerRequest)        失败 → respond.BadRequest(c,"请求体格式错误") 400
└─ AuthService.Register(ctx, username, password)          application/account/service.go:38
   ├─ username = strings.ToLower(strings.TrimSpace(username))
   ├─ len(username) < 3 || > 32              → fmt.Errorf("%w: 用户名长度 3-32", ErrInvalidInput)
   ├─ len(password) < 8                      → ErrWeakPassword
   ├─ bcrypt.GenerateFromPassword(pwd, bcrypt.DefaultCost)
   ├─ &domainaccount.Account{Username, PasswordHash, CreatedAt: s.now()}
   └─ accounts.Create(ctx, account)          → domainaccount.Repository 端口
      └─ persistenceaccount.Accounts.Create             persistence/account/gorm.go:36
         ├─ 手工组 AccountModel（**不写 ID 字段**，让自增生效）
         ├─ r.db.WithContext(ctx).Create(model)  →  INSERT INTO accounts
         ├─ 出错 → persistence.Translate(err)：1062 → domain.ErrDuplicate
         └─ 回填 account.ID / account.CreatedAt  ← 调用方拿到"已存在的实体"
   └─ errors.Is(err, domain.ErrDuplicate) → application.ErrUsernameTaken
返回 201 + accountResponse{id, username, balance_fen}
```

**业务逻辑要点**

- **用户名先规范化再判重**：`ToLower` + `TrimSpace` 后才校验长度并落库，所以 `Advertiser` 与 `advertiser` 是同一个账号（`TestAuthRegisterLogin` 断言了这一点）。
- **密码只以 bcrypt 哈希形态离开 service**：`Register` 内部生成哈希，实体上存的是 `PasswordHash`；HTTP 层拿到的 `Account` 里的哈希永远不会出现在响应体（`accountResponse` 只列 3 个字段）。
- **"用户名已存在"靠数据库唯一索引 + 错误翻译**，不是"先查再插"——后者有并发竞态（两个请求同时查到"不存在"）。唯一索引在 PO 上声明：`gorm:"column:username;size:64;uniqueIndex;not null"`。
- **ID 回填**是这一步的实际产出：`Create` 之后 `account.ID` 才有值，所以响应能返回 `id`。
- **注意**：注册不走实体构造函数（不存在 `NewAccount`），因为密码强度/用户名长度不属于"实体不变量"范畴，且注册是唯一入口。这与 `domainad.NewAd` 的"构造即合法"策略不同，是刻意的差异。

**副作用**：`accounts` 表插入一行。

---

## 3. `POST /api/v1/sessions` — 登录换 JWT

**调用链**

```
account.Handler.Login                                     http/account/handler.go:46
├─ c.ShouldBindJSON(&loginRequest)           失败 → 400
└─ AuthService.Login(ctx, username, password)             application/account/service.go:66
   ├─ accounts.FindByUsername(ctx, ToLower(TrimSpace(username)))  → 端口
   │  └─ persistenceaccount.Accounts.FindByUsername       account/gorm.go:53
   │     └─ Where("username = ?").First(&model) → 未命中 → Translate → domain.ErrNotFound
   ├─ ErrNotFound → application.ErrInvalidCredentials     ← 与密码错**同一个**错误
   ├─ bcrypt.CompareHashAndPassword(hash, password) 失败 → 同上
   ├─ 组 jwt.RegisteredClaims{Subject: account.ID, Issuer: "adx-lite", IssuedAt, ExpiresAt}
   ├─ jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(secret)
   └─ 返回 (token, account)
返回 200 + loginResponse{access_token, token_type:"Bearer", expires_in, account{id,username}}
```

**业务逻辑要点**

- **刻意不区分"用户不存在"和"密码错误"**：两者都返回 `ErrInvalidCredentials`（401），否则接口本身就成了账号枚举器。
- **`expires_in` 由 `h.auth.ExpiresIn().Seconds()` 换算**（来自 `WithTokenTTL(cfg.JWTTTL)`，默认 2h），客户端据此刷新。
- **令牌里只有 `Subject`（账户 ID）**，不放用户名/角色：载荷越小越安全，改用户名不需要重新签发。
- 签发用 HS256 + 启动期校验过的 `JWT_SECRET`（少于 16 字符直接启动失败，见 `config.validateSecret`）。

**副作用**：无（纯读 + 计算）。

---

## 3.1 `POST /api/v1/sessions/logout` — 退出登录（需登录）

**为什么需要它**：JWT 是自包含的，服务端不存令牌 —— 所以"退出登录"没有会话可删。
实现方式是**记住这个令牌已作废**：登录时给令牌一个 `jti`（唯一 ID），退出时把 `jti` 写进 Redis 吊销名单。

**调用链**

```
middleware.Auth                                           infra/middleware/middleware.go:39
├─ 验签 + 查吊销名单 → 通过
└─ c.Set("accountID", id) + c.Set("rawToken", 原始令牌)
   │
   └─ account.Handler.Logout                              http/account/handler.go
      ├─ raw := middleware.RawToken(c)                    ← 中间件已验签，这里只取不重验
      └─ AuthService.Logout(ctx, raw)                     application/account/service.go
         ├─ parseClaims(raw)：验签 + 解出 jti / exp
         │     失败（签名错/已过期）→ 返回 nil（对调用方而言"已经退出了"，幂等）
         ├─ ttl := time.Until(exp)                         ← **剩余有效期**，不是完整 TTL
         │      ttl <= 0 → 返回 nil（已过期，无需记名单）
         └─ TokenRevoker.Revoke(ctx, jti, ttl) → 端口
            └─ cache.Client.Revoke                        infra/cache/cache.go
                  └─ SET adx:jwt-revoked:<jti> "1" EX <ttl>   ★ Redis
→ 204 No Content
```

**鉴权侧如何生效**（下一次请求就会被拦）：

```
middleware.Auth → ParseToken(ctx, raw)
   ├─ 验签（HS256 白名单 + exp）
   └─ TokenRevoker.IsRevoked(ctx, jti)        ← EXISTS adx:jwt-revoked:<jti>
        命中 → 401「令牌无效或已过期」
```

**业务逻辑要点**

- **204 而不是 200**：退出登录没有响应体可言。
- **幂等**：重复退出、令牌刚好过期、令牌非法，一律返回 `nil`（对调用方来说"已经退出了"）。
  注意：**已吊销**的令牌再退出会得到 401——因为中间件在进入 handler 前就拦下了；语义上仍是"已退出"。
- **只吊销当前这一个令牌**：同一账户多设备登录有多个 `jti`，退出一个不该让其它下线。
  代价是无法"一键踢掉所有设备"（需要反向索引或 `token_version` 方案）。
- **名单 TTL = 剩余有效期**：过期令牌天然无效，再记是浪费；名单也不会无限增长。
- **名单读失败 → 拒绝（fail closed）**：与预算/频控的"读失败放行"相反——这里放行等于让已退出的令牌继续可用，方向错误。

**实测（真实栈）**

```
登录 payload: {"iss":"adx-lite","sub":"33","exp":...,"jti":"1164fcb4..."}
退出前 GET /ads → 200      POST /sessions/logout → 204     退出后 GET /ads → 401
Redis: adx:jwt-revoked:1164fcb4...  TTL=7198（≈ 令牌剩余有效期 2h）
```

**副作用**：Redis 写入一条吊销记录（TTL = 令牌剩余有效期）。

---

## 4. `POST /api/v1/ads` — 建广告（默认草稿）

**调用链**

```
ad.Handler.CreateAd                                       http/ad/handler.go:40
├─ c.ShouldBindJSON(&createAdRequest)        失败 → 400
└─ AdService.Create(ctx, CreateAdInput{AdvertiserID: middleware.AccountID(c), ...})   application/ad/service.go:44
   ├─ domainad.NewAd(...)                                 domain/ad/entity.go:61
   │  ├─ title = TrimSpace(title)；空 或 len([]rune)>128 → ErrInvalidAd
   │  ├─ url.Parse(landingURL)：Scheme 必须 http/https 且 Host 非空 → ErrInvalidAd
   │  ├─ bidFen > 0、dailyBudgetFen >= 0                          → ErrInvalidAd
   │  ├─ Cities = NormalizeCities(cities)  去空/按小写去重/保序，空→nil（表示不限）
   │  └─ Status = AdDraft                  ← 默认安全：不显式开启就不投放
   │     错误 → fmt.Errorf("%w: %v", application.ErrInvalidInput, err)
   ├─ pricing.NewPricing(ad.BidType)                    application/pricing/pricing.go:64
   │  └─ switch: cpc/cpm 之外 → ErrInvalidInput（"支持哪些方式"只此一处白名单）
   ├─ ad.CreatedAt = s.now()
   └─ ads.Create(ctx, ad)  → domainad.Repository 端口
      └─ persistencead.Ads.Create                       persistence/ad/gorm.go:24
         ├─ adToModel(ad)：Cities → strings.Join(cities, ",")   ← 三种数据形态的转换点
         ├─ INSERT INTO ads → Translate
         └─ 回填 ad.ID / ad.CreatedAt
返回 201 + newAdResponse(entity){id,title,landing_url,bid_type,bid_fen,daily_budget_fen,cities,status}
```

**业务逻辑要点**

- **校验全部下沉到实体**：service 只做编排（调工厂判计费方式、取时钟、落库）。好处是以后加 gRPC 建广告、后台脚本、CSV 导入都不可能"忘了校验"。
- **计费方式合法性归工厂，不归实体**：实体只判"出价 > 0"这种自己知道的事；"支持哪些计费方式"由 `NewPricing` 的 switch 独家回答，避免第二处白名单。
- **默认 `draft`**：这是安全默认——把"未明确开启"与"投放中"分开，避免建完就被投出去。
- **本地化细节**：标题长度按 `[]rune` 计数（中文按字数而非字节），`Cities` 去重时用 `ToLower` 做键但保留原始大小写。
- **`CreateAdInput` 独立于实体**：调用方无法设置 `ID` / `CreatedAt` / `Status`。

**副作用**：`ads` 表插入一行。

---

## 5. `GET /api/v1/ads` — 列出自己名下广告

**调用链**

```
ad.Handler.ListAds                                        http/ad/handler.go:63
└─ AdService.List(ctx, AccountID(c))                      application/ad/service.go:64   ← 纯透传
   └─ ads.ListByAdvertiser(ctx, advertiserID)  → 端口
      └─ persistencead.Ads.ListByAdvertiser              persistence/ad/gorm.go:44
         └─ Where("advertiser_id = ?").Order("id DESC").Find(&models)
            → adsFromModels（逐个 adFromModel，Cities 逗号串 → []string）
返回 200 + adListResponse{items:[adResponse...], total}
```

**业务逻辑要点**

- **隔离靠查询条件**：`advertiser_id` 直接取自 JWT，客户端无法指定别人的 ID——这是"越权"的第一道闸。
- **`make([]adResponse, 0, len(ads))`**：保证空列表序列化成 `[]` 而不是 `null`，前端不用做空值分支。
- **不做分页**：学习版刻意省掉（3 张表的量级），真实系统这里必须加 `limit/offset` 或游标。

---

## 6. `GET /api/v1/ads/:id` — 查单条广告

**调用链**

```
ad.Handler.GetAd                                          http/ad/handler.go:77
├─ respond.PathID(c, "id")                   非法/≤0 → 400（已写响应，直接 return）
└─ AdService.Get(ctx, AccountID(c), adID)                 application/ad/service.go:69
   ├─ ads.FindByID(ctx, adID) → 端口
   │  └─ persistencead.Ads.FindByID                       persistence/ad/gorm.go:35
   │     └─ First(&model, id) → Translate → domain.ErrNotFound
   ├─ ErrNotFound → application.ErrAdNotFound（404）
   └─ ad.AdvertiserID != advertiserID → application.ErrForbidden（403）  ← 归属校验
返回 200 + newAdResponse(entity)
```

**业务逻辑要点**

- **归属校验在 service，不在 handler**：所以 HTTP 与 gRPC 入口不可能各写一套，也不可能漏。
- **返回 403 而不是 404**（"资源确实存在，只是不属于你"）：便于排查，也符合 REST 语义；代价是泄露了"该 ID 存在"这一点信息——真实系统若不接受该泄露，应统一返回 404。

---

## 7. `POST /api/v1/ads/:id/status` — 开启 / 暂停广告

**请求**：`{"status": "running"}` 或 `{"status":"paused"}`

**调用链**

```
ad.Handler.SetAdStatus                                    http/ad/handler.go:91
├─ respond.PathID(c, "id")                   失败 → 400
├─ c.ShouldBindJSON(&statusRequest)          失败 → 400
└─ AdService.SetStatus(ctx, AccountID(c), adID, AdStatus(status))   application/ad/service.go:86
   ├─ switch status: 只允许 AdRunning / AdPaused，其余 → ErrInvalidInput 400
   ├─ s.Get(ctx, advertiserID, adID)         ← **复用第 6 条的整条链**（FindByID + 归属校验）
   └─ ads.UpdateStatus(ctx, ad.ID, status) → 端口
      └─ persistencead.Ads.UpdateStatus                   persistence/ad/gorm.go:77
         ├─ Model(&AdModel{}).Where("id = ?").Update("status", status)
         ├─ result.Error != nil → Translate
         └─ RowsAffected == 0 → Translate(gorm.ErrRecordNotFound) → ErrNotFound
   └─ 成功后同步内存实体 ad.Status = status
返回 200 + newAdResponse(entity)
```

**业务逻辑要点**

- **两条仓储调用串联**：先 `FindByID`（顺带完成"存在 + 归属"校验）再 `UpdateStatus`；这是全项目唯一这样做的端点。
- **`RowsAffected == 0` 主动报错**：GORM 的 `Update` 更新零行**不会**返回错误，如果不判就会把"更新了一个不存在的 ID"当成成功。这里翻译成 `ErrNotFound`（404）。
- **为什么无效状态返回 400 而不是 422**：统一走 `ErrInvalidInput` 一条映射规则，保持错误码集合最小。
- **业务效果**：`draft → running` 之后该广告才会被 `ListRunning` 召回；反之 `paused` 会立刻停投（投放侧每次请求都重新查库，不缓存状态）。

**副作用**：`ads.status` 更新一行。

---

## 8. `GET /api/v1/ads/:id/report` — 当天效果报表

**调用链**

```
report.Handler.Report                                     http/report/handler.go:25
├─ respond.PathID(c, "id")                   失败 → 400
└─ ReportService.Daily(ctx, AccountID(c), adID)           application/report/service.go:40
   ├─ ads.FindByID(ctx, adID) → 端口
   │  └─ persistencead.Ads.FindByID → Translate → domain.ErrNotFound → ErrAdNotFound(404)
   ├─ ad.AdvertiserID != advertiserID → ErrForbidden(403)
   ├─ now := s.now()
   ├─ startOfDay = time.Date(Y,M,D,0,0,0,0, now.Location())   ← **自然日**，不是滚动 24 小时
   ├─ events.Stats(ctx, adID, startOfDay) → domainevent.Repository 端口
   │  └─ persistenceevent.Events.Stats                     persistence/event/gorm.go:36
   │     └─ 一条聚合 SQL（见下）
   ├─ CTR = Clicks / Impressions   （仅当 Impressions > 0）
   └─ CPC = CostFen / Clicks       （仅当 Clicks > 0）
返回 200 + reportResponse{ad_id, date, impressions, clicks, cost_fen, ctr, cpc_fen}
```

聚合 SQL：

```sql
SELECT COALESCE(SUM(CASE WHEN type='impression' THEN 1 ELSE 0 END), 0) AS impressions,
       COALESCE(SUM(CASE WHEN type='click'      THEN 1 ELSE 0 END), 0) AS clicks,
       COALESCE(SUM(price_fen), 0)                                   AS cost_fen
FROM events WHERE ad_id = ? AND occurred_at >= ?
```

**业务逻辑要点**

- **口径只实现一次**：CTR/CPC 在 service 里算好再返回，绝不让调用方各自除（否则"分母用曝光还是请求数"迟早两个入口算得不一样）。
- **`COALESCE(...,0)`**：空窗口返回 0 而不是 NULL，避免上层拿到 nil 指针或 NaN。
- **`cost_fen` 直接 SUM 事件里的 `price_fen`**：价格在事件产生时就冻结写死了，所以广告主事后改出价**不会**让历史报表漂移（对账场景的关键性质）。
- **报表是最终一致的**：事件经 Kafka 异步落库，刚投放完立刻查可能读到 0——冒烟脚本为此做了最多 8 秒轮询（`scripts/smoke.py` 第 11 步）。
- **费用口径**：CPM 广告的曝光事件带 `price_fen`（立即扣的钱），CPC 广告的曝光事件 `price_fen=0`、点击事件才带出价，所以 SUM 就是真实消耗。

---

## 9. `POST /api/v1/delivery/select` — 投放（媒体侧高 QPS 入口）

**请求**：`{"user_id":1001, "city":"上海", "device":"ios"}`（`city` 必填）

**调用链**

```
delivery.Handler.Select                                   http/delivery/handler.go:46
├─ ShouldBindJSON(&selectRequest)            失败 → respond.BadRequest(c,"city 必填")
├─ now := h.now()                            ← 可注入时钟，便于测试与多环境一致性
└─ DeliveryService.Select(ctx, Request{UserID, City, Device, Now})   application/delivery/delivery.go:81
   │
   ├─ ① 召回（1 次 MySQL 查询）
   │   ads.ListRunning(ctx, s.recall=200) → domainad.Repository 端口
   │   └─ persistencead.Ads.ListRunning         persistence/ad/gorm.go:60
   │      WHERE status='running' AND bid_fen>0 ORDER BY bid_fen DESC, id ASC LIMIT 200
   │
   ├─ ② 过滤（责任链，逐条候选依次过 4 关，顺序 = 成本顺序）
   │   Chain.Check(ctx, ad, req) → Filter.Check（端口）
   │   ├─ statusFilter.Check   : ad.CanServe()（running + 出价>0 + 落地页非空）纯内存
   │   ├─ cityFilter.Check     : ad.MatchesCity(city)  纯内存（空 Cities = 不限；定了地域但请求没带城市 → 不投）
   │   ├─ budgetFilter.Check   : BudgetStore.SpentToday  ★ Redis GET
   │   │     spent >= DailyBudgetFen → "预算已耗尽"；读失败 → **放行**（缓存故障不停投）
   │   └─ freqFilter.Check     : FrequencyLimiter.AllowImpression  ★ Redis INCR
   │        超限 → "触发频控"；UserID<=0（匿名）→ 跳过频控
   │   不通过 → skipped["<filter>: <原因>"]++ 并 continue 下一条
   │
   ├─ ③ 策略选择 + 排序分（每条候选一次）
   │   pricing.NewPricing(ad.BidType)            → 不支持 → skipped["不支持的计费方式"]++
   │   score = Pricing.ECPM(ad, defaultPCTR=0.02)
   │     CPC: BidFen × 0.02 × 1000   CPM: BidFen（本身即千次口径）
   │
   ├─ ④ 排序
   │   sort.Slice: score 倒序；**同分按 ad.ID 升序**（保证结果稳定、可测）
   │
   ├─ ⑤ 逐条落地（拿到第一条成功即返回，这就是"补位"）
   │   charge = Pricing.ImpressionPrice(ad)   CPC=0 / CPM=BidFen/1000（向下取整）
   │   若 charge>0:
   │     BudgetSpender.SpendBudget(ctx, adID, date, DailyBudgetFen, charge)  ★ Redis Lua 原子扣减
   │       ErrBudgetExhausted → skipped["预算并发耗尽"]++ 并 continue（试下一条 = 补位）
   │       其他错误 → 直接向上返回（不算业务边界，是故障）
   │   clickID = newID("clk")   crypto/rand 8 字节 hex
   │   ClickStore.SaveClick(clickID, ClickToken{...}, TTL 30m)   ★ Redis SET
   │     **ClickPrice 在此刻冻结**；同时冗余带上 BudgetFen 与 LandingURL
   │   EventPublisher.Publish(曝光事件)   ★ Kafka（按 adID 哈希分区保序）
   │     发布失败 → `_ =` 忽略：广告已花出去，丢一条事件 < 让用户看不到广告
   │   return SelectResult{AdID, Title, LandingURL, ClickURL:"/click?click_id=...",
   │                       PriceFen: ClickPrice+charge, ChargeFen: charge, Score, Skipped}
   │
   └─ 全部候选都失败 → 返回 &SelectResult{Skipped: skipped} + application.ErrNoAdFill
handler: ErrNoAdFill → **200 + noFillResponse{filled:false, skipped}**
         其他错误 → respond.Failure
成功 → 200 + selectResponse{...10 个字段}
```

**业务逻辑要点**

- **"为什么没投出去"是接口字段，不是日志**：`skipped` 形如
  `{"city: 地域不匹配":3, "budget: 预算已耗尽":1}`，count = 被该原因拦下的候选条数。
  no-fill 时**也返回**它（`SelectResult` 不为 nil），因为"没投出去"恰恰最需要诊断。
- **空结果是正常业务结果**：返回 200 + `filled:false`，不用 404/5xx——否则"今天没人出价"会污染错误率指标、触发误告警。
- **判定顺序即成本顺序**：两个纯内存判断在前，两次 Redis 操作在后；`budgetFilter` 放在 `freqFilter` 前，因为预算已耗尽就不必再消耗频控计数。
- **预算扣减必须原子**：`读→判→扣` 拆成三次请求会被并发超投，所以走 Lua 单线程脚本；失败时的 `ErrBudgetExhausted` 是**正常业务边界**（并发抢预算），不是故障，所以走"补位"而不是报错。
- **CPM 先扣后投、CPC 后扣**：CPM 的 `ImpressionPrice = BidFen/1000`（整数向下取整，宁可少收不多收）；CPC 曝光不收费，等点击才扣。
- **凭证里冻结价格**：`ClickToken.PriceFen` 在签发时定死，之后广告主改价不影响这次点击的计费；同时带上 `BudgetFen` 让点击链路**少一次数据库查询**（点击在延迟关键路径上）。
- **`PriceFen = 点击价 + 本次已扣的曝光费`**：CPC 下就是出价本身；CPM 下是"这次曝光已扣的钱"（点击价 0），所以字段对两种计费都自洽。
- **稀疏细节**：`recall` 上限来自 `WithRecallLimit`（默认 200）；`Device` 目前只透传进事件，没有 device 过滤器（`docs/learning-plan.md` 练习 2.2 就是加它）。

**副作用**：可能扣 Redis 预算、写 Redis 点击凭证、往 Kafka 发一条曝光事件。

### 9.1 逐跳展开：端口 → 适配器（排查"哪一步碰了中间件"时看这张）

上面的 ①~⑤ 是"业务步骤"视角；下面是"调用跳数"视角，标出每一次外部 I/O 落在哪个函数：

```
POST /api/v1/delivery/select
│
│ ① 中间件链（router.go:32 全局挂载）
│   gin.Recovery() → RequestLog() → CORS()          ← 这条路由**不挂 Auth**
│
├─ ② delivery.Handler.Select              http/delivery/handler.go:46
│  ├─ c.ShouldBindJSON(&selectRequest)    绑定失败 → respond.BadRequest → 400
│  ├─ h.now()                             ← 注入的时钟（handler 自带 WithClock）
│  └─ h.delivery.Select(ctx, Request{UserID, City, Device, Now})   handler.go:52
│     │
│     └─ ③ (*DeliveryService).Select                 application/delivery/delivery.go:81
│        │
│        ├─【召回】s.ads.ListRunning(ctx, s.recall)                    delivery.go:82
│        │   端口 domainad.Repository.ListRunning   domain/ad/repository.go:11
│        │   实现 persistencead.(*Ads).ListRunning  persistence/ad/gorm.go:60   ★ MySQL
│        │        （失败 → 直接 return err：仓储故障是故障）
│        │
│        ├─【候选循环 1】for _, ad := range candidates                  delivery.go:95
│        │   ├─ s.chain.Check(ctx, ad, req)                            delivery.go:96
│        │   │   └─ (*Chain).Check               delivery/filter.go:111
│        │   │        ├─ statusFilter.Check      filter.go:37    纯内存
│        │   │        ├─ cityFilter.Check        filter.go:49    纯内存
│        │   │        ├─ budgetFilter.Check      filter.go:63
│        │   │        │    └─ BudgetStore.SpentToday    application/ports.go:21
│        │   │        │       └─ cache.(*Client).SpentToday  cache.go:88    ★ Redis GET
│        │   │        └─ freqFilter.Check        filter.go:86
│        │   │             └─ FrequencyLimiter.AllowImpression  ports.go:37
│        │   │                └─ cache.(*Client).AllowImpression cache.go:136 ★ Redis INCR
│        │   │   不通过 → skipped[reason]++ → continue
│        │   └─ pricing.NewPricing(ad.BidType)                         delivery.go:100
│        │        └─ pricing.NewPricing          pricing/pricing.go:64
│        │      score = pricing.ECPM(ad, 0.02)                         delivery.go:105
│        │        └─ (cpcPricing|cpmPricing).ECPM  pricing.go:33 / :49
│        │      不支持 → skipped["不支持的计费方式"]++ → continue
│        │
│        ├─【排序】sort.Slice（score 倒序，同分按 ID 升序）            delivery.go:109
│        │
│        └─【候选循环 2：落地】for _, item := range ranked             delivery.go:117
│            ├─ item.pricing.ImpressionPrice(ad)                       delivery.go:119
│            │     CPC → pricing.go:38 返回 0 ｜ CPM → pricing.go:55 返回 BidFen/1000
│            ├─ if charge > 0:（仅 CPM）                               delivery.go:120
│            │   s.budget.SpendBudget(adID, date, DailyBudgetFen, charge)  delivery.go:121
│            │     端口 application.BudgetSpender.SpendBudget  application/ports.go:26
│            │     实现 cache.(*Client).SpendBudget  cache.go:67
│            │          └─ spendScript.Run(...)      cache.go:51   ★ Redis EVAL（Lua）
│            │     ErrBudgetExhausted → skipped["预算并发耗尽"]++ → continue（补位）
│            │     其他错误 → return err（故障）
│            ├─ newID("clk")                          delivery.go:130 / :215   纯内存
│            ├─ item.pricing.ClickPrice(ad)           delivery.go:134   ← 冻结进门票
│            ├─ s.clicks.SaveClick(clickID, token, s.clickTTL)         delivery.go:141
│            │   端口 application.ClickStore.SaveClick  ports.go:31
│            │   实现 cache.(*Client).SaveClick      cache.go:97
│            │        └─ SET adx:click:<id> <JSON> EX 1800   ★ Redis SET
│            ├─ s.publisher.Publish(ctx, 曝光事件)                     delivery.go:147
│            │   端口 application.EventPublisher.Publish  ports.go:44
│            │   实现 mq.(*Kafka).Publish            mq.go:51
│            │        └─ writer.WriteMessages(Key=adID, ...)  ★ Kafka（acks=all）
│            │   `_ =` 忽略错误 —— 发不出去也不阻断投放
│            └─ return &SelectResult{...}, nil                        delivery.go:158
│
├─ ④ 全部候选失败 → return &SelectResult{Skipped}, application.ErrNoAdFill   delivery.go:175
│
└─ ⑤ handler 翻译返回值                              handler.go:58
   ├─ errors.Is(err, application.ErrNoAdFill)
   │    → 200 + noFillResponse{Filled:false, Skipped:...}             handler.go:66
   ├─ 其他 err → respond.Failure(c, err)   respond.go:33              handler.go:69
   └─ 成功 → 200 + selectResponse{...10 个字段}                        handler.go:72
```

**外部 I/O 清点：1 次 MySQL + 4 次 Redis + 1 次 Kafka。**

| 类别 | 调用 |
| --- | --- |
| 应用层 → 端口 | `ListRunning`、`SpentToday`、`AllowImpression`、`SpendBudget`、`SaveClick`、`Publish`（共 6 个端口） |
| **端口 → 适配器（真碰中间件）** | `Ads.ListRunning`（MySQL）、`Client.SpentToday`（Redis GET）、`Client.AllowImpression`（Redis INCR）、`Client.SpendBudget`（Redis EVAL）、`Client.SaveClick`（Redis SET）、`Kafka.Publish`（Kafka） |
| 应用层内部（纯计算，无 I/O） | `Chain.Check`、`NewPricing`、`ECPM`、`ImpressionPrice`、`ClickPrice`、`newID` |

### 9.2 service 层是"哪一步、用哪个接口"碰到 Redis 的

`application/delivery` 包里**没有任何 go-redis 的 import**——它只认识 [application/ports.go](../internal/application/ports.go)
里声明的接口。整个 `Select` 链路上一共 **4 处**接口调用会落到 Redis，分布在 3 个步骤：

| # | 在 `Select` 的哪一步 | 调用代码 | 使用的接口（ports.go） | 实现（infra/cache） | Redis 命令 |
| --- | --- | --- | --- | --- | --- |
| ① | **② 过滤** — `budgetFilter.Check` | `f.budget.SpentToday(ctx, ad.ID, date)`<br>[filter.go:67](../internal/application/delivery/filter.go#L67) | `BudgetStore` [ports.go:21](../internal/application/ports.go#L21) | `(*Client).SpentToday` [cache.go:88](../internal/infra/cache/cache.go#L88) | `GET adx:budget:<adID>:<日期>` |
| ② | **② 过滤** — `freqFilter.Check` | `f.limiter.AllowImpression(ctx, req.UserID, ad.ID, f.limit)`<br>[filter.go:90](../internal/application/delivery/filter.go#L90) | `FrequencyLimiter` [ports.go:37](../internal/application/ports.go#L37) | `(*Client).AllowImpression` [cache.go:136](../internal/infra/cache/cache.go#L136) | `INCR adx:freq:...` + `EXPIRE 3600` |
| ③ | **⑤ 逐条落地** — 曝光预扣 | `s.budget.SpendBudget(ctx, ad.ID, date, item.ad.DailyBudgetFen, charge, "")`<br>[delivery.go:121](../internal/application/delivery/delivery.go#L121) | `BudgetSpender` [ports.go:26](../internal/application/ports.go#L26) | `(*Client).SpendBudget` [cache.go:90](../internal/infra/cache/cache.go#L90) | `EVAL`（Lua：GET→判→INCRBY→EXPIRE） |
| ④ | **⑤ 逐条落地** — 签发门票 | `s.clicks.SaveClick(ctx, clickID, token, s.clickTTL)`<br>[delivery.go:141](../internal/application/delivery/delivery.go#L141) | `ClickStore` [ports.go:31](../internal/application/ports.go#L31) | `(*Client).SaveClick` [cache.go:97](../internal/infra/cache/cache.go#L97) | `SET adx:click:<id> <JSON> EX 1800` |

**位置上的一个关键区分**：`delivery.go` 里**直接**调的只有 ③④ 两处；①② 是 service 调用责任链时，
**链里的过滤器**去调的：

```
(*DeliveryService).Select                          delivery.go:81
├─ ② 过滤：s.chain.Check(ctx, ad, req)             delivery.go:96
│     └─ (*Chain).Check                            filter.go:111    ← 循环在 filter.go 里
│          ├─ statusFilter.Check / cityFilter.Check          纯内存，不碰 Redis
│          ├─ budgetFilter.Check                   filter.go:63
│          │     └─ ① f.budget.SpentToday(...)     filter.go:67    ★ Redis GET
│          └─ freqFilter.Check                     filter.go:86
│                └─ ② f.limiter.AllowImpression(..) filter.go:90   ★ Redis INCR
└─ ⑤ 逐条落地                                     delivery.go:117
      ├─ ③ s.budget.SpendBudget(...)               delivery.go:121  ★ Redis EVAL
      └─ ④ s.clicks.SaveClick(...)                 delivery.go:141  ★ Redis SET
```

**为什么拆成 4 个接口而不是 1 个**（接口隔离）：

| 接口 | 方法 | 谁在用 | 拆开的理由 |
| --- | --- | --- | --- |
| `BudgetStore` | `SpentToday`（**只读**） | `budgetFilter` | 过滤只需要"读"，不给它"写"的能力 |
| `BudgetSpender` | `SpendBudget(..., dedupeKey)`（**写**） | `Select` / `Click` | 只有真正扣钱的链路才需要写；`dedupeKey` 非空时启用幂等（见 14.5） |
| `ClickDeduper` | `ClickDedupeKey(clickID)` | `Click` | 让"幂等 key 怎么算"只实现一次（格式是存储细节，所以归 infra） |
| `ClickStore` | `SaveClick` + `LoadClick` | `Select`（存）/ `Click`（取） | 门票的读写是同一个概念，放一个接口 |
| `FrequencyLimiter` | `AllowImpression` | `freqFilter` | 独立能力，与预算无关 |

**实现侧是同一个对象**（`cmd/server/main.go` 里把同一个 `*cache.Client` 赋给 5 个接口）：

```go
d.budget, d.spender, d.deduper, d.clicks, d.limiter = redisClient, redisClient, redisClient, redisClient, redisClient
```

价值在于：每个调用点只能看见自己需要的那一个方法——`budgetFilter` 拿到的 `BudgetStore` 里
**根本没有** `SpendBudget`，所以写不出误用的代码。

**①② 为什么放在过滤链里**：因为它们本身就是投放过滤条件（"今天预算花完了吗" / "这个用户看太多次了吗"）。
放进责任链的收益是：顺序可调（排在两个内存判断之后，省掉不必要的 Redis 往返）、
失败时能给出**具体原因**（`"budget: 预算已耗尽"` / `"frequency: 触发频控"`）直接进 `skipped`、
以及出错时的降级策略写在各自内部（**都是放行**：缓存故障不能导致全站停投）。

#### 9.2.1 SQL 与 Redis 的完整交互时序

```
时间 →                                                    SQL        Redis
① Handler.Select（绑定 DTO + 取时钟）                              （都不碰）
② ListRunning 读 ads 表                                  ← READ
   WHERE status='running' AND bid_fen>0
   ORDER BY bid_fen DESC, id ASC LIMIT 200
③ 逐条候选：Chain.Check
   ├─ statusFilter.Check   ad.CanServe()                            （内存）
   ├─ cityFilter.Check     ad.MatchesCity()                         （内存）
   ├─ budgetFilter.Check   SpentToday(adID, 今天)         ← GET
   └─ freqFilter.Check     AllowImpression(userID, adID)  ← INCR + EXPIRE
④ 逐条候选：NewPricing + ECPM                                     （纯内存）
⑤ sort.Slice                                                      （内存）
⑥ 逐条落地（按 eCPM 从高到低）
   ├─ ImpressionPrice(ad)                                           （内存，CPC=0）
   ├─ [仅 CPM] SpendBudget(...)                          ← EVAL（Lua：读-判-扣-续期）
   ├─ SaveClick(clickID, 门票, 30min)                    ← SET ... EX 1800
   └─ Publish(曝光事件) → Kafka                                     （不碰 SQL/Redis）
⑦ 返回 SelectResult → handler 拼 200 响应
```

**交互模式一句话**：**SQL 只读一次（第 ② 步批量召回），Redis 在"逐条候选"阶段被反复读写**。
这是它与 click 链路最大的结构差异——click 是"读一次票、写一次预算"就结束。

#### 9.2.2 6 次外部 I/O 的逐条对照

| 顺序 | 操作 | 存储 | 读/写 | 位置 | 命令 / 语句 | 作用域 |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | `Ads.ListRunning` | **MySQL** | READ | [gorm.go:60](../internal/infra/persistence/ad/gorm.go#L60) | `SELECT ... WHERE status='running' AND bid_fen>0 ORDER BY bid_fen DESC, id ASC LIMIT ?` | **整个请求 1 次** |
| 2 | `Client.SpentToday` | Redis | READ | [cache.go:88](../internal/infra/cache/cache.go#L88) | `GET adx:budget:<adID>:<日期>` | **每条候选 1 次**（预算过滤） |
| 3 | `Client.AllowImpression` | Redis | WRITE | [cache.go:136](../internal/infra/cache/cache.go#L136) | `INCR adx:freq:<userID>:<adID>:<小时>` + 首次 `EXPIRE 3600` | **每条候选 1 次**（频控） |
| 4 | `Client.SpendBudget` | Redis | WRITE | [cache.go:67](../internal/infra/cache/cache.go#L67) | `EVAL`（Lua：`GET`→判超→`INCRBY`→`EXPIRE 90000`） | **仅 CPM 且 charge>0** |
| 5 | `Client.SaveClick` | Redis | WRITE | [cache.go:97](../internal/infra/cache/cache.go#L97) | `SET adx:click:<clickID> <JSON> EX 1800` | **只对最终胜出的那一条** |
| 6 | `Kafka.Publish` | Kafka | WRITE | [mq.go:51](../internal/infra/mq/mq.go#L51) | `WriteMessages(Key=adID, ...)`，`acks=all` | 同上，1 条 |

**注意第 3 步是"有副作用的过滤"**：`INCR` 会**累计计数**——即使这条候选最后因为别的原因没被投出去，
该用户的频控计数也已经 +1。这是"过滤即消耗"的必然结果：好处是实现简单（不需要两阶段确认），
代价是"被后续关卡拦下的候选也占用了频控额度"。

#### 9.2.3 为什么是"配置在 SQL、状态在 Redis"

| 数据 | 存哪 | 理由 |
| --- | --- | --- |
| **广告配置**（出价、预算上限、定向、状态、落地页） | **MySQL** | "人改、机读"的配置数据；需要条件查询（`WHERE status='running' AND bid_fen>0`）与排序；要求持久 |
| **当天累计花费** | **Redis** | 高频并发写（每次曝光/点击都要加），MySQL 行锁扛不住；且"读-判-扣"必须原子 |
| **小时级频控计数** | **Redis** | 短生命周期（1 小时）、按用户维度、量级与流量同阶；TTL 自动清理 |
| **点击门票** | **Redis** | 短生命周期（30 分钟）、需要 TTL 过期、点击时要求极低延迟 |

**关键分界**：`ads` 表里**没有** `spent_fen` / `impression_count` 这类"运行期计数器"字段——它们全在 Redis，
且靠 key 里的日期（`adx:budget:<adID>:<日期>`）实现"每天自动归零"，不需要定时任务。

#### 9.2.4 两处一致性设计

**① 预算的"判断"与"扣减"用了两个不同机制**（这是刻意的）：

```
判断（过滤阶段）：budgetFilter → SpentToday → GET    ← 非原子，可能过时
扣减（落地阶段）：SpendBudget → EVAL(Lua) → 读-判-扣一次做完   ← 原子，权威
```

允许"判断不准"是因为 `budgetFilter` 的作用只是**提前淘汰明显不可能中标的候选**（预算早就满了，
不必进入排序与落地尝试）。真正的把关在 `SpendBudget` 的 Lua 里：

- 即使并发导致 `budgetFilter` 误判"还够"，落地时 Lua 也会拒绝 → `skipped["预算并发耗尽"]++` → 补位下一条；
- 反过来 `budgetFilter` **读失败时放行**（缓存故障不停投），因为正确性由 Lua 兜底。

这就是"**乐观过滤 + 悲观扣减**"的组合：过滤求快（可能误放行），扣减求准（绝不超投）。

**② "先扣钱、再发事件"的顺序不是随意的**：

```
SpendBudget（Redis 写）  ← 先
SaveClick（Redis 写）
Publish（Kafka 写）      ← 后，且失败被忽略
```

顺序反过来（先发事件再扣钱）会出现"报表记了一笔曝光、但钱没扣"——**账比钱多**。
现在的顺序下最坏是"钱扣了、事件丢了"——**钱比账多**。两个方向都错，但后者可以用
"Redis 累计值 vs `events` 表 `SUM(price_fen)`"对账发现并补（Redis key 还有 25 小时 TTL），
而少收的钱追不回来。

**没有跨存储事务**：MySQL 读与 Redis 写之间没有分布式事务。这不是疏漏——投放是"尽力而为 + 可对账"的业务；
真正需要强一致的地方（同一广告的预算扣减）已经收进单个 Redis 原子脚本里。

#### 9.2.5 交互次数随候选数增长（最容易被忽略的一点）

假设召回 10 条候选、最终第 3 条胜出：

| 阶段 | SQL | Redis | 说明 |
| --- | --- | --- | --- |
| 召回 | **1 次** | 0 | 批量拿 10 条，一次 SQL 解决 |
| 过滤 | 0 | 最多 **20 次** | 每条候选 2 次（`SpentToday` + `AllowImpression`）；被前面关卡拦下的不会走到 Redis |
| 落地 | 0 | 最多"候选数 + 1"次 | 前 2 条预算耗尽各 1 次 EVAL；第 3 条 1 次 EVAL + 1 次 SET |
| 事件 | 0 | 0 | 只有胜出那条发 1 条 Kafka 消息 |

**所以 Redis 调用是 O(候选数)，SQL 是 O(1)**。这正是 `DefaultChain` 顺序（内存判断在前）如此重要的原因——
被 `status` / `city` 拦下的候选**一次 Redis 都不会走**。

> 真实系统的优化方向：把预算/频控做成批量读（一次 `MGET` 取多条候选的预算），
> 或把过滤阶段下沉到 Redis 侧用 Lua 批量判定。本项目刻意保持"一条候选一次调用"的简单形态。

#### 9.2.6 用具体数字走一遍（命中第 2 条候选）

配置：候选 A（CPC 出价 200，预算 10000）、候选 B（CPM 出价 5000，预算 100000）

```
① SQL: ListRunning → 返回 [B, A]（ORDER BY bid_fen DESC：5000 > 200）

② 过滤 B：
   GET  adx:budget:B:2026-10-18       → "0"        （今天没花）
   INCR adx:freq:1001:B:2026101815    → 1          （1 <= 3，通过）

③ 打分：B 的 eCPM = 5000（CPM 直接用出价）

④ 落地 B（CPM，charge = 5000/1000 = 5）：
   EVAL adx:budget:B:2026-10-18       → 0+5 <= 100000 → INCRBY 5 → ok
   SET  adx:click:clk-xxx = {price_fen:0, budget_fen:100000, landing_url:...} EX 1800
   Kafka: impression 事件 {ad_id:B, price_fen:5}
   → filled=true, charge_fen=5

   ★ 候选 A 连一次 Redis 都没发生：它排在 B 后面，
     而落地循环在 B 成功后就 return 了（循环 2 提前返回）
```

**这个例子说明两件事**：

1. **SQL 只有 1 次**；"没被用到的候选"不产生任何 Redis 开销（落地循环提前 return）；
2. **被过滤掉的候选**才会让后面的候选产生自己的 2 次 Redis 调用。

### 9.3 两个循环的分工（"补位"就实现在这里）

```
循环 1（delivery.go:95）  给每条候选打分 → 收集 skipped → 得到 ranked 列表
                          ★ 一定会跑完（skipped 统计是它的产物）

循环 2（delivery.go:117） 按分数从高到低逐条尝试落地
                          ├─ 扣预算失败（并发被抢光）→ continue 试下一条   ← 补位
                          └─ 成功 → 立即 return，后面的候选不再处理
                          ★ 通常第一条就返回；只有高价值候选"预算并发耗尽"时才真的往下走
```

### 9.4 与 click 链路的对照

| | delivery（`Select`） | click（`Click`） |
| --- | --- | --- |
| MySQL | **1 次**（召回） | **0 次** |
| Redis | **4 次**（GET 预算 / INCR 频控 / EVAL 扣款 / SET 门票） | **2 次**（GET 门票 / EVAL 扣款） |
| Kafka | 1 条 impression 事件 | 1 条 click 事件 |
| 鉴权 | 不挂 JWT（媒体侧调用） | 不挂 JWT（浏览器调用） |
| 失败是否给出原因 | ✔ `skipped`（哪一关拦的、拦了几条） | ✘ 只有 410 一句文案 |
| 循环 | **两个循环**（过滤 + 落地） | 无 |

两条链路共用同一组依赖与端口（都在 `DeliveryService` 上）：

```go
NewDeliveryService(ads, chain, budget, clicks, publisher, options...)
                                          ↑      ↑        ↑
                          SpendBudget ────┘      │        └──── Publish
                                     SaveClick / LoadClick（同一个 ClickStore 端口）
```

**区别只是"发票"还是"读票"**：`Select` 调 `SaveClick` 写门票，`Click` 调 `LoadClick` 读门票。

---

## 10. `GET /click?click_id=...` — 点击落账并跳转

**调用链**

```
delivery.Handler.Click                                    http/delivery/handler.go:90
├─ clickID := c.Query("click_id")            为空 → 400
└─ DeliveryService.Click(ctx, clickID)                    application/delivery/delivery.go:182
   ├─ ClickStore.LoadClick(ctx, clickID)   → 端口
   │  └─ cache.Client.LoadClick                         infra/cache/cache.go:113
   │     ├─ GET adx:click:<id>  → Bytes()
   │     ├─ redis.Nil → domainad.ErrClickTokenMissing
   │     ├─ json.Unmarshal(payload, &token) 失败 → 包装 ErrClickTokenMissing
   │     └─ 返回值类型是 domainad.ClickToken（**价格与落地页都来自凭证**）
   ├─ 读失败 → application.ErrInvalidClick
   ├─ if token.PriceFen > 0:                              ← CPC 才有；CPM 的凭证里是 0
   │   BudgetSpender.SpendBudget(adID, 今天, token.BudgetFen, token.PriceFen)   ★ Redis Lua
   │     ├─ 成功 → charged = token.PriceFen
   │     ├─ ErrBudgetExhausted → charged = 0（**照常跳转**，预算问题不该让用户承担）
   │     └─ 其他错误 → 向上返回
   ├─ EventPublisher.Publish(点击事件{PriceFen: charged})  ★ Kafka（错误忽略）
   └─ return (token, charged, nil)
handler: 出错 → **410 Gone + "广告链接已失效"**（可读提示，而不是 404 空白页）
         成功 → **302 Found，Location = token.LandingURL**
```

**业务逻辑要点**

- **整条链路零 MySQL 访问**：价格、落地页、预算上限全在签发时冻结进门票。这是把"点击"放在延迟关键路径上换来的设计——代价是门票有效期内（默认 30 分钟）广告主改价/改预算对已签发的不生效，这个取舍写在 `ClickToken` 的注释里。
- **✅ 重复点击已实现真幂等（同一张门票只计一次费）**：点击事件的 ID 由门票派生（`"clk-ev-" + clickID`），
  而"是否已计费"的判定与扣款在**同一个 Redis 原子脚本**里完成
  （Lua 里先 `SET NX` 标记、再扣减；命中标记则返回 code 3）。
  所以同一张票被点多次时：**只有第一次计费、只有第一次发事件**，后续点击照常 302 跳转但不再产生任何账目。
  这保证了"报表 `clicks`"与"预算累计值 / `cost_fen`"始终一致——不会出现报表显示 1 次点击、实际扣了 2 次钱。
  实现细节与取舍见 14.5 节。
- **预算刚好用完不算故障**：`ErrBudgetExhausted → charged=0` 但依然 302，用户永远能到落地页。
- **410 而不是 404**：语义上"曾经有效、现在失效"更准确，且便于和"路径不存在"区分开排查。
- **为什么 302 而不是 200 + 前端跳转**：少一次渲染，且落地页的 Referer 能带上本站信息（部分广告主的统计依赖它）。

**副作用**：可能扣 Redis 预算、往 Kafka 发一条点击事件（→ worker 落 `events` 表）。

### 10.1 逐跳展开：端口 → 适配器

```
GET /click?click_id=clk-...
│
│ ① 中间件链：gin.Recovery() → RequestLog() → CORS()
│    ★ 该路由直接 engine.GET 挂载，**不在 authed 分组**（浏览器不可能带 Bearer 令牌）
│
├─ ② delivery.Handler.Click                  http/delivery/handler.go:90
│  ├─ c.Query("click_id")                    为空 → respond.BadRequest → 400
│  └─ h.delivery.Click(ctx, clickID)                                 handler.go:96
│     │
│     └─ ③ (*DeliveryService).Click                  application/delivery/delivery.go:182
│        │
│        ├─【第 1 跳 Redis】s.clicks.LoadClick(ctx, clickID)          delivery.go:183
│        │   端口 application.ClickStore.LoadClick   application/ports.go:32
│        │   实现 cache.(*Client).LoadClick         infra/cache/cache.go:113
│        │        ├─ clickKey(clickID)              cache.go:155 → "adx:click:"+clickID
│        │        ├─ c.rdb.Get(ctx, key).Bytes()                  ★ Redis GET
│        │        ├─ redis.Nil → domainad.ErrClickTokenMissing
│        │        ├─ json.Unmarshal(payload, &token)
│        │        └─ 解析失败 → fmt.Errorf("%w: %v", ErrClickTokenMissing, err)
│        │   失败 → application.ErrInvalidClick（application/errors.go:27）→ 410（零副作用）
│        │
│        ├─ if token.PriceFen > 0:            ← 等价于"是 CPC"；CPM 门票价是 0，整段跳过
│        │   ├─ now := s.now()
│        │   ├─【第 2 跳 Redis】s.budget.SpendBudget(adID, 今天,
│        │   │                     token.BudgetFen, token.PriceFen)   delivery.go:191
│        │   │   端口 application.BudgetSpender.SpendBudget  ports.go:26
│        │   │   实现 cache.(*Client).SpendBudget     cache.go:67
│        │   │        ├─ budgetKey(adID, date)        cache.go:151 → "adx:budget:<adID>:<日期>"
│        │   │        └─ spendScript.Run(...)         cache.go:51   ★ Redis EVAL（Lua 原子）
│        │   │             脚本内：GET 已消耗 → spent+amount > budget ?
│        │   │                      超 → return {2, spent}（一分不扣）
│        │   │                      未超 → INCRBY + EXPIRE 90000 → return {1, newSpent}
│        │   ├─ 成功              → charged = token.PriceFen
│        │   ├─ ErrBudgetExhausted → charged = 0   （继续，不算故障）
│        │   └─ 其他错误          → return err      （★ 提前返回：**不发事件**，最终 410）
│        │
│        ├─【纯内存】newID("clk-ev")                  delivery.go:202 / :215
│        │    crypto/rand 8 字节 → hex，前缀 "clk-ev-"
│        │
│        ├─【第 3 跳 Kafka】s.publisher.Publish(ctx, click 事件)      delivery.go:201
│        │   端口 application.EventPublisher.Publish  ports.go:44
│        │   实现 mq.(*Kafka).Publish                 mq.go:51
│        │        └─ writer.WriteMessages(Key=adID, ...)  ★ Kafka（acks=all）
│        │   事件字段：ID(现场生成) / AdID / AdvertiserID / Type=click /
│        │             City / Device（以上取自门票）/ PriceFen=charged / OccurredAt=s.now()
│        │   `_ =` 忽略错误 —— 发不出去也不影响跳转
│        │
│        └─ return token, charged, nil                               delivery.go:211
│
└─ ④ handler 翻译返回值                              handler.go:96
   ├─ err != nil → c.String(410, "广告链接已失效")                      handler.go:99
   └─ 成功       → c.Redirect(302, token.LandingURL)                   handler.go:102
```

**外部 I/O 清点：0 次 MySQL + 2 次 Redis + 1 次 Kafka。**

### 10.2 事件 `price_fen` 的三种取值

第二跳"发生"与"扣到钱"是两件事，`charged` 决定了事件里记多少：

| 情况 | 走了第 2 跳？ | `charged` | 事件 `price_fen` | 响应 |
| --- | --- | --- | --- | --- |
| CPC，扣款成功 | ✔ | `出价`（如 200） | 200 | 302 |
| CPC，**预算刚好耗尽** | ✔（脚本返回 code=2） | `0` | **0** | 302 |
| CPM（门票价是 0） | ✘ 跳过 | `0` | **0** | 302 |
| 门票读失败 / 第 2 跳报其他错误 | 可能 | — | **不发事件** | 410 |

第 2 行是刻意的：**没收到钱也要记这次点击**——报表的点击数（CTR 的分母）不能因为没计费就漏记。
第 4 行也是刻意的：**账目算不清就不宣称发生过这笔点击**（宁可让用户重试，也不记一笔来源不明的事件）。

### 10.3 为什么第 4 行在实践中很难触发

要走到第 2 跳，说明第 1 跳的 `GET` 刚刚成功——**Redis 是通的**。所以 `SpendBudget` 的错误只可能来自
Lua 脚本本身或命令层面的异常，而不是连接故障。

---

## 11. ClickToken（点击门票）：为什么点击可以不查库

`ClickToken` 是投放时签发的**一张短期门票**：领域层的值对象（定义在 [domain/ad/entity.go](../internal/domain/ad/entity.go)，
**不是** `infra/cache`），序列化成 JSON 存在 Redis 的 `adx:click:<clickID>`，TTL 默认 30 分钟。

```go
type ClickToken struct {
    AdID         int64  // 记账给哪条广告
    AdvertiserID int64  // 算谁的账
    PriceFen     int64  // 这次点击该收多少钱（投放时冻结）
    City, Device string // 事件的上下文字段
    LandingURL   string // 302 跳去哪
    BidType      string // 随票携带，便于追溯
    BudgetFen    int64  // 判超支用的预算上限（投放时的快照）
}
```

### 11.1 它把"广告的哪部分信息"抄进了票

`select` 里用**已经查出来的** `item.ad` 构造门票，所以这是"查库一次、后面复用"：

| `ads` 表的列 | 进票？ | 理由 |
| --- | --- | --- |
| `id` / `advertiser_id` | ✔ | 事件要的关联键 |
| `bid_fen` | ➜ 转成 `PriceFen` | **不存原始出价，存策略算好的"点击价"**（CPC=出价，CPM=0） |
| `daily_budget_fen` | ✔ `BudgetFen` | 判超支的上限 |
| `landing_url` / `bid_type` | ✔ | 跳转与追溯 |
| `title` / `cities` / `status` / `created_at` | ✘ | 点击链路不需要；**定向与状态判断在投放时已经做完** |

**关键设计：票里存"算好的点击价"而不是"出价 + 计费方式"**。这样点击链路不需要再调一次
`Pricing` 策略——否则"怎么算钱"这份知识会在两条链路上各实现一次，迟早不一致。
于是 click 里唯一的业务判断退化成一行数据比较：`if token.PriceFen > 0`。

### 11.2 继承的是"承诺"，不是"广告当前状态"

门票是投放时的**一份拷贝**（不是指向广告的活引用），所以：

| 场景 | 结果 |
| --- | --- |
| 投放后广告主改出价 | 已发出的票仍按**旧价**收费（历史账单不漂移 —— 这是目的） |
| 投放后广告主改日预算 | 该票仍按**旧上限**判超支 |
| 投放后广告主**暂停**广告 | 该票**仍然计费、仍然 302**（那次曝光确实发生了，承诺已作出） |
| 投放后改了落地页 | 仍跳**旧**落地页 |

这些偏差的时间窗都被 TTL 限制在 30 分钟内。**"计费依据发生时点的承诺，而不是结算时点的现状"**——
这既是门票存在的理由，也是 `events.price_fen` 要把价格写进事件行、而不是查询时用当前出价去算的同一个理由。

**顺带一个健壮性收益**：投放之后 MySQL 挂了，投放会失败，但**已发出去的票仍能正常点击、计费、跳转**——
因为点击链路完全不依赖 DB。

### 11.3 为什么票号必须随机

`click_url` 是公开的（就摆在页面 HTML 里）。如果 URL 里直接放 `ad_id`，任何人都能循环请求
`GET /click?ad_id=7` 把广告主的预算刷光（**点击欺诈**）。用 8 字节 `crypto/rand` 的 16 字符 hex 之后，
攻击者必须**先真的看过广告**才能拿到票号，且票只有 30 分钟寿命。

这不是密码学级的强防护（真实系统还会叠加媒体签名、IP/UA 校验、异常流量检测），但它是最小可用的一道闸。

### 11.4 为什么存在 `domain` 而不是 `infra/cache`

代码注释直接回答了这点：**它是"一次投放产出的计费依据"，属于业务概念；Redis 只是它的存储介质**
（换成 cookie 或加密参数也一样成立）。

| 若定义在 `infra/cache` | 定义在 `domain/ad`（现状） |
| --- | --- |
| 应用层的 `ClickStore.SaveClick(ctx, id, token, ttl)` 签名里会出现基础设施类型 → **应用层被迫认识 Redis**，依赖倒置白做 | 应用层只认识 `domainad.ClickToken`，不知道它存在哪 |
| 换成签名 URL / cookie 要改应用层 | 只换 `infra` 实现，应用层一行不改 |
| 测试替身要 import cache 包 | 替身与实现共用同一个领域类型，语义对齐容易 |

### 11.5 与几种替代方案的取舍

| 方案 | 防伪造 | 价格是否冻结 | 点击延迟 | 凭证长度 | 可否撤销 |
| --- | --- | --- | --- | --- | --- |
| URL 里放 `ad_id` | ✘ 随便刷 | — | 低 | 极短 | — |
| 签名 URL（ad_id+时间戳+HMAC） | ✔ | ✘ 只能现查 DB | 中（要查 DB） | 中 | ✔ |
| JWT / 加密 token（自包含） | ✔ | ✔ | **低（零查询）** | 长（200+ 字符） | ✘ 签发后无法撤销 |
| **服务端门票（本项目）** | ✔ | ✔ | 低（1 次 Redis GET） | 短（`clk-`+16） | ✔（`DEL` 即可） |

选它的关键：**JWT 那种自包含方案虽然零查询，但无法撤销、体积大**；门票短、可删、能 TTL，
代价只是"点击时多一次 Redis 往返"——而 Redis 本来就因为预算扣减必须存在，没有引入新组件。

---

## 12. 跨端点的三条共性规则

1. **鉴权只写一次**：需要登录的 5 个端点挂在 `middleware.Auth` 分组下，handler 里没有任何 token 解析代码；身份一律通过 `middleware.AccountID(c)` 读取，取不到就是 `0`，查询自然查不到数据。
2. **归属校验统一在 service**（`GetAd` / `SetAdStatus` / `Report` 三处都是 `ad.AdvertiserID != advertiserID → ErrForbidden`），handler 不做业务判断。
3. **handler 只做三件事**：绑定 DTO、调用 service、把结果/错误映射成响应。所以 `gRPC` 入口（`interfaces/grpc/server.go`）能与 HTTP **共用同一套业务逻辑**，只是把 DTO 换成 pb、把 `ErrNoAdFill` 同样翻译成 `filled=false`。

## 13. 各端点的副作用一览

| 端点 | MySQL | Redis | Kafka |
| --- | --- | --- | --- |
| `POST /accounts` | 插入 `accounts` | — | — |
| `POST /sessions` | 读 `accounts` | — | — |
| `POST /sessions/logout` | — | 写 `adx:jwt-revoked:<jti>`（TTL=令牌剩余有效期） | — |
| `POST /ads` | 插入 `ads` | — | — |
| `GET /ads` | 读 `ads` | — | — |
| `GET /ads/:id` | 读 `ads` | — | — |
| `POST /ads/:id/status` | 读 + 更新 `ads` | — | — |
| `GET /ads/:id/report` | 读 `ads` + 聚合 `events` | — | — |
| `POST /delivery/select` | 读 `ads`（召回） | GET 预算、INCR 频控、Lua 扣预算、SET 凭证 | 发曝光事件 |
| `GET /click` | **无** | GET 凭证、Lua 扣预算 | 发点击事件 |
| （worker 消费） | 幂等插入 `events` | — | 消费 `adx.events` |

---

## 14. 决策规则：delivery 与 click 各写什么、什么时候写

投放与点击是同一个计费承诺的两端：**delivery 定下承诺并写入门票，click 兑现承诺**。
两者对 Redis / Kafka 的操作可以收敛成下面的规则表。

### 14.1 规则（可直接照着判断）

```
【delivery（投放）】——唯一会查 MySQL 的一侧
  ① 召回（ListRunning）→ 过滤 → eCPM 排序
  ② charge = ImpressionPrice(ad)         CPC=0 / CPM=BidFen/1000
     charge > 0 时才：Redis Lua 扣 adx:budget（**仅 CPM 会走到**）
  ③ 总是：Redis SET adx:click:<clickID> = 门票 JSON，TTL 30min
     门票里 price_fen = ClickPrice(ad)   CPC=出价 / CPM=0
  ④ 总是：Kafka 发 impression 事件（price_fen = charge，CPC 时为 0）

【click（点击）】——零 MySQL 访问
  ① 第 1 跳 Redis：GET adx:click:<clickID> 读门票
       失败（不存在/过期>30min/JSON 坏）→ 410，**什么都不发生**
  ② 门票里 price_fen > 0 ？（等价于"是 CPC"）
       是 → 第 2 跳 Redis：Lua 做 `SET NX` 幂等标记 + 累加 adx:budget（同一脚本，原子）
              首次     → charged = price_fen，发事件
              幂等命中 → charged = 0，**不扣钱也不发事件**，仍 302
              预算不足 → charged = 0    （继续，不算故障；仍发事件记这次点击）
              **其他错误 → 410，且不发事件**（账目算不清就不宣称发生过）
       否（CPM）→ charged = 0，跳过第 2 跳
  ③ 首次点击：Kafka 发 click 事件（字段取自门票 + charged + 点击时刻）
     幂等命中：**不发事件**（第一次已经记过这条点击事实）
  ④ 302 → 门票里的 landing_url

【worker（异步，独立进程）】
  FetchMessage → ConsumeEvent → Events.Insert（ON DUPLICATE KEY DO NOTHING）
  → CommitMessages（处理成功后才提交 offset）
```

### 14.2 delivery / click 对 Redis 与 Kafka 的操作对照

| | `adx:budget:<adID>:<日期>`（当天花费计数器） | `adx:click:<clickID>`（门票） | `adx:clk-dedupe:<clickID>`（点击幂等标记） | `adx:freq:...`（频控） | Kafka |
| --- | --- | --- | --- | --- | --- |
| **delivery · CPC** | — （曝光不收费） | **SET**（`price_fen=出价`） | — | INCR（频控过滤时） | 发 impression（`price_fen=0`） |
| **delivery · CPM** | **EVAL 扣**（`出价/1000`） | **SET**（`price_fen=0`） | — | INCR | 发 impression（`price_fen=出价/1000`） |
| **click · CPC（首次）** | **EVAL 扣**（`price_fen`） | GET（只读） | **SET NX**（标记已计费，TTL 24h） | — | 发 click（`price_fen=charged`） |
| **click · CPC（重复）** | — （脚本返回 code 3，不扣） | GET（只读） | NX 失败（已存在） | — | **不发**（避免报表重复计数） |
| **click · CPM** | — （门票价是 0，跳过） | GET（只读） | — | — | 发 click（`price_fen=0`） |

**投放路径完全不使用幂等标记**（`dedupeKey=""` → 脚本跳过 `SET NX`）：曝光是"每次都应独立计费"的事件，
不存在"同一个东西被重复使用"的问题。幂等只对**点击门票**这种"一次性凭证被重复提交"的场景有意义。

**两条对称结论**：

1. **门票两种计费都发**（第 ③ 步无条件），因为 click 链路需要它来获得"价格、预算上限、落地页、归属"。
2. **钱只扣一次**：CPM 在 delivery 扣，CPC 在 click 扣；另一次拿到的 `price_fen` 就是 0，天然不重复。

### 14.3 事件的字段来源（写代码/排查时对照）

| 事件字段 | 来源 | 说明 |
| --- | --- | --- |
| `ID` | **点击/投放时现场生成**（`newID`，随机 hex） | 事件主键；也是"重复点击无法去重"的根源 |
| `AdID` / `AdvertiserID` | 门票 | 记账给谁 |
| `Type` | 固定值（`impression` / `click`） | 报表按它拆成两个指标 |
| `City` / `Device` | 门票（签发时从投放请求带下来） | 目前只存不用（报表没有该维度） |
| `PriceFen` | 门票价格 + 本次扣费结果 | delivery 用 `charge`；click 用 `charged`（可能为 0） |
| `OccurredAt` | **当时的时钟**（`s.now()`） | 不用门票里的时间：报表要按"事件发生的时间"归档，否则跨天会错账 |

### 14.4 为什么 click 必须先读门票

门票是 click 链路**唯一的上下文来源**。没有它，事件里这四个字段无从得知：

```
不知道 ad_id          → 不知道该记到哪条广告头上
不知道 advertiser_id  → 不知道该算谁的账
不知道 price_fen      → 不知道该收多少钱（也就无法扣款）
不知道 city/device    → 事件的上下文字段只能留空
```

而 HTTP 参数里**只有一个 `click_id`**——它是"有权读取这张门票"的唯一凭证（16 字符随机 hex，猜不到）。
用户可控制的输入少到一个不透明的票号，这本身就是安全设计的一部分。

### 14.5 点击幂等：同一张门票只计一次费（已实现）

**改动前后的行为对比**：

```
【改动前】事件 ID 是随机的（newID("clk-ev")），幂等判定与扣款是两次独立操作
第 1 次点击：Lua 扣 200 → 发事件（id = 随机1）→ INSERT 成功   → cost=200, clicks=1
第 2 次点击：Lua 又扣 200 → 发事件（id = 随机2）→ INSERT 成功  → cost=400, clicks=2
            ↑ 报表与账单不一致；冒烟脚本断言的 clicks=1 会失败

【改动后】标记与扣款在同一个原子脚本里，事件 ID 由门票派生
第 1 次点击：SET NX 成功 → 扣 200 → 发事件（id = clk-ev-<clickID>）→ cost=200, clicks=1
第 2 次点击：SET NX 失败 → 返回 code 3 → **不扣钱、不发事件** → cost=200, clicks=1 ✅
            用户仍然收到 302（体验不变）
```

**为什么必须放进同一个原子脚本**：只把事件 ID 改成 `"clk-ev-" + clickID` 是**不够的**——
那样报表会显示 `clicks=1`，但第 2 跳仍然扣了钱，`cost_fen=400` 与 `clicks=1` 自相矛盾。
根因是"是否已计费"的判定与"扣款"不是同一个原子操作，两者之间没有互斥。

**实现（三处改动）**：

```lua
-- cache.go 的 spendScript：先做幂等标记，再扣款
local dedupeTTL = tonumber(ARGV[3]) or 0
if dedupeTTL > 0 and KEYS[2] then
  if redis.call('SET', KEYS[2], '1', 'NX', 'EX', dedupeTTL) == false then
    local spentNow = tonumber(redis.call('GET', KEYS[1]) or '0')
    return {3, spentNow}          -- 已计费：不重复收费
  end
end
... 原有扣款逻辑 ...
```

| 改动 | 位置 | 说明 |
| --- | --- | --- |
| Lua 加 `SET NX` 标记 + 新返回码 3 | [cache.go](../internal/infra/cache/cache.go) | 幂等窗口 24 小时（门票本身 30 分钟就过期，24h 足够覆盖"反复点"的真实场景且能自动清理） |
| `SpendBudget` 新增 `dedupeKey` 参数、返回 `(spent, duplicate, err)` | [ports.go](../internal/application/ports.go) · [cache.go](../internal/infra/cache/cache.go) | 投放（曝光）路径传空字符串 → 走原来的**非幂等**分支，行为完全不变 |
| 事件 ID 改为 `"clk-ev-" + clickID`，幂等命中时**不发事件** | [delivery.go](../internal/application/delivery/delivery.go) | 派生 ID 让"万一重复投递"也能被落库主键挡住；不发事件避免报表重复计数 |
| 新增 `ClickDeduper` 端口（`ClickDedupeKey`） | [ports.go](../internal/application/ports.go) · [cache.go](../internal/infra/cache/cache.go) | "幂等 key 怎么算"只实现一次；格式是存储细节，所以归 infra |
| 内存替身对齐同一语义（互斥锁 + `billed` 集合，且**顺序同为"先标记后扣款"**） | [testkit/cache.go](../internal/testkit/cache.go) | 两套实现顺序若不同，测试给出的就是错误的安全感 |
| 新增测试 `TestRepeatedClickChargesOnce` | [service_test.go](../internal/application/service_test.go) | 钉住三件事：第二次不扣钱、不发事件、仍返回可用凭证 |

**为什么"重复点击不发事件"是对的**：第一次点击已经记过一条点击事实了，再发一条只会让报表重复计数。
而用户侧完全不受影响——重复点击照样拿到 302（幂等命中不是错误）。

**CPM 广告不受影响**：它的门票 `PriceFen = 0`，从来不走第 2 跳，也就没有幂等问题
（CPM 的钱在曝光时按 `出价/1000` 扣，那是每次曝光各自独立计费，本就不该去重）。

---

## 15. 数据流全景：一条广告的钱怎么走完一圈

```
【广告主侧】POST /ads（draft）→ POST /ads/:id/status（running）
                    │  只写 MySQL（ads 表），一分钱不花
                    ▼
【投放】POST /delivery/select
  ① MySQL：ads.ListRunning            召回（唯一查库的一步）
  ② Redis：adx:freq INCR              频控
  ③ Redis：adx:budget GET             预算过滤
  ④ Redis Lua：adx:budget 扣减        ← 仅 CPM：曝光即收费
  ⑤ Redis SET：adx:click 门票         ← 冻结价格 + 预算上限 + 落地页
  ⑥ Kafka：impression 事件            ← price_fen = 本次实收（CPC 为 0）
                    │
                    ▼
【点击】GET /click?click_id=...
  ① Redis GET：adx:click 门票         读回 ⑤ 写入的内容（零 MySQL）
  ② Redis Lua：adx:budget 扣减        ← 仅 CPC：点击即收费
  ③ Kafka：click 事件                 ← price_fen = charged
                    │
                    ▼
【异步落库】cmd/worker
  Consumer.Run → ReportService.ConsumeEvent → Events.Insert
      ON DUPLICATE KEY DO NOTHING       ← 同一条消息重复投递不重复计数
  → CommitMessages
                    │
                    ▼
【读侧】GET /ads/:id/report
  查 ads（归属校验）→ 聚合 events → impressions / clicks / cost_fen / ctr / cpc
```

**这张图回答三个常见疑问**：

- **"点击不走 SQL，怎么知道广告信息？"** → ⑤ 在投放时就把计费需要的 6 项抄进了门票，① 读回来即可；`ad_id` 一直在事件里，需要广告全貌时在读侧关联。
- **"钱记在哪一步？"** → CPM 记在 ④（曝光扣减 + ⑥ 事件的 `price_fen`），CPC 记在 ②（点击扣减 + ③ 事件的 `price_fen`）。
- **"为什么要两个进程？"** → `events` 的写入量是流量级的，而 `ads`/`accounts` 是人手级的；消费者必须能独立扩缩容，且消费出问题不能影响投放请求。

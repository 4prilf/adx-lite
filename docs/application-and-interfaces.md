# application 三个能力包 + interfaces 全层：函数、调用链与业务逻辑

覆盖：
- [`internal/application/delivery`](../internal/application/delivery)（2 文件 / 21 个函数）
- [`internal/application/pricing`](../internal/application/pricing)（1 文件 / 12 个函数）
- [`internal/application/report`](../internal/application/report)（1 文件 / 3 个函数）
- [`internal/interfaces`](../internal/interfaces)（http 6 包 + grpc / 30 个函数）

---

## 一、四者的定位与依赖边界

```
cmd/server  ──装配──▶  interfaces/http/router.New ──▶ 各资源 handler
                                    │                        │
                                    │                        ▼
                                    │              application/{account,ad,delivery,report}
                                    │                        │
                            interfaces/grpc ────────────────┘   （共用同一套 application）
                                                             │
                                                             ▼
                                             application/{ports,options,errors} + domain/*
                                                             ▲
                                                        infra（实现端口）
```

| 包 | 性质 | 只 import | 谁能看见它 |
| --- | --- | --- | --- |
| `application/delivery` | 跨聚合**用例**（读广告、扣预算、发票据、发事件） | `application`(父) + `pricing` + `domain` | HTTP/gRPC handler、`cmd/server` |
| `application/pricing` | **策略**（被 `ad` 与 `delivery` 共用） | `application` + `domain` | `ad`（校验计费方式）、`delivery`（算 eCPM） |
| `application/report` | 跨聚合**用例**（读广告校验归属 + 聚合事件） | `application` + `domain` | HTTP handler、`cmd/worker` |
| `interfaces/*` | **协议适配**：DTO、handler、路由、pb 翻译 | `application` + `domain` + `infra/middleware` + `respond` | 只有 `cmd/*` 与 `router` |

三条可以照着检查的规则：**application 不 import infra**（Redis/Kafka/GORM 的名字不该出现在这里）、
**interfaces 不做业务判断**（只绑定 + 映射）、**同一份 service 供 HTTP 与 gRPC 两个入口**。

---

## 二、`application/pricing`：策略模式 + 简单工厂

### 2.1 接口：三个必须成套变更的方法

| 方法 | 语义 | 为什么必须放在同一个接口里 |
| --- | --- | --- |
| `Name() string` | 计费方式名（日志/报表用） | — |
| `ECPM(ad, pCTR) float64` | **排序分**：每千次曝光的期望收入（分） | 与下面两个是同一份"计费知识" |
| `ImpressionPrice(ad) int64` | 曝光时立即收的钱（分） | 只抽 ECPM 会让"排序口径"和"收钱口径"分离 |
| `ClickPrice(ad) int64` | 点击时收的钱（分） | 改一种计费要同时动三处，拆开必漏一处 → 资损 |

`ECPM` 存在的唯一理由是**量纲统一**：CPC 的"每次点击多少钱"和 CPM 的"每千次曝光多少钱"
不能直接比大小，必须都折算到"每千次曝光的期望收入"再排序。

### 2.2 两个实现

| | `cpcPricing` | `cpmPricing` |
| --- | --- | --- |
| `Name` | `"cpc"` | `"cpm"` |
| `ECPM` | `BidFen × pCTR × 1000` | `BidFen`（本身即千次口径，`pCTR` 参数被忽略） |
| `ImpressionPrice` | `0`（曝光不收费） | `BidFen / 1000` |
| `ClickPrice` | `BidFen` | `0`（点击不重复收，但事件仍记，CTR 需要它） |

**两处刻意的细节**：

1. `ImpressionPrice` 用**整数除法向下取整**：`BidFen=5000` → 5 分，`BidFen=1500` → 1 分（舍掉 0.5）。
   注释写明"计费宁可少收也不要多收"——向下取整是平台让利，四舍五入会多收广告主的钱。
2. `cpmPricing.ECPM` 明确忽略 pCTR（`_ float64`）：CPM 的收入与点击率无关，写成"看起来也用了 pCTR"
   反而是错的。

### 2.3 `NewPricing(bidType) (Pricing, error)`

```
switch bidType:
  case BidCPC → cpcPricing{}
  case BidCPM → cpmPricing{}
  default     → nil, fmt.Errorf("%w: 不支持的计费方式 %q", ErrInvalidInput, bidType)
```

**default 返回 error 而不是零值**是这里最关键的一行：若返回零值/默认策略，一个新的计费方式
（如 `ocpc` 拼错成 `ocpb`）会静默变成"免费投放"——线上就是资损。返回错误则会在建广告时 400。

**唯一的白名单**：`AdService.Create` 不自己 switch 校验，而是调 `NewPricing` 看是否报错。
所以"支持哪些计费方式"只有一处答案；加 oCPC = 新增一个实现 + 工厂一行，`delivery`/handler 一个字不改。

**谁在用它**：`delivery.Select`（每条候选一次，算排序分与两种价格）、`ad.AdService.Create`（校验）、
`service_test.go`（`TestPricingStrategies` 断言三件事：eCPM 折算、曝光是否收费、点击是否收费）。

---

## 三、`application/delivery`：责任链 + 主链路编排

### 3.1 `filter.go`：责任链

**接口设计**：`Check(ctx, ad, req) (bool, string)`——第二个返回值是**原因**，
这是整个模式的价值来源（"为什么没投出去"变成可解释的答案，而不是加日志重跑）。

| 过滤器 | `Name()` | 判定 | 成本 | 失败原因 |
| --- | --- | --- | --- | --- |
| `statusFilter` | `status` | `ad.CanServe()`（running + 出价>0 + 落地页非空） | 纯内存 | 广告不在投放状态或配置不完整 |
| `cityFilter` | `city` | `ad.MatchesCity(req.City)` | 纯内存 | 地域不匹配 |
| `budgetFilter` | `budget` | `SpentToday >= DailyBudgetFen` | 1×Redis GET | 预算已耗尽 |
| `freqFilter` | `frequency` | `AllowImpression` 返回 false | 1×Redis INCR | 触发频控 |

**三个"故意放行"的分支**（都是"宁可少赚也不要误伤"的取向）：

- `budgetFilter`：`budget == nil`（未配置预算中心）或 `DailyBudgetFen <= 0`（不限预算）→ 放行；
  **`SpentToday` 读失败也放行**——缓存故障不该导致全站停投。
- `freqFilter`：`limiter == nil` 或 `UserID <= 0`（匿名请求没有用户标识）→ 跳过频控；
  `AllowImpression` 出错 → 放行。
- `Chain.Check`：`c == nil`（没配链）→ 视为通过，便于测试与可选装配。

**`Chain.Check` 的语义**：顺序执行，返回**第一个**不通过的原因，格式是 `Name() + ": " + reason`，
所以 `skipped` 的键天然是 `"city: 地域不匹配"` 这种可读字符串。

**四个导出构造器**（`NewStatusFilter` / `NewCityFilter` / `NewBudgetFilter` / `NewFrequencyFilter`）：
既能被 `DefaultChain` 组装，也允许调用方自建部分链（例如某场景不做频控），测试还能只测单环。

**`DefaultChain`：顺序即成本顺序**——两个纯内存判断在前，两次 Redis 操作在后；
`budget` 在 `frequency` 之前，因为预算已耗尽就不必再消耗频控计数。

#### 3.1.1 filter 在哪被调用：`Select` 里的唯一调用点

**全项目只有一处**调用 `Chain.Check`（生产代码）：[delivery.go:103](../internal/application/delivery/delivery.go#L103)。

```go
func (s *DeliveryService) Select(ctx context.Context, req Request) (*SelectResult, error) {   // L88
	candidates, err := s.ads.ListRunning(ctx, s.recall)     // L89  ← ① SQL 召回（候选列表）

	skipped := make(map[string]int, 4)
	ranked := make([]candidate, 0, len(candidates))

	for _, ad := range candidates {                          // L102 ← 逐条候选
		if ok, reason := s.chain.Check(ctx, ad, req); !ok {  // L103 ← ★ filter 在这里被调用
			skipped[reason]++                                // L104    记下"为什么被拦"
			continue                                         // L105    换下一条
		}
		pricing, err := pricing.NewPricing(ad.BidType)       // L107    只有通过的才进入算分
		if err != nil {
			skipped["不支持的计费方式"]++
			continue
		}
		ranked = append(ranked, candidate{ad: ad, pricing: pricing, score: pricing.ECPM(ad, defaultPCTR)})  // L112
	}

	sort.Slice(ranked, ...)                                  // L116 ← 按 eCPM 倒序
	// 之后才进入"落地循环"：扣预算 → 发票据 → 发事件
```

**"谁选出最终投哪一条"要分成三段看**——这是最容易误解的地方：

| 环节 | 职责 | 代码 |
| --- | --- | --- |
| **责任链（filter）** | **淘汰**不合格候选，并给出原因 | `delivery.go:103` |
| **eCPM 排序** | 把剩下的候选**排出优先级** | `delivery.go:116` |
| **落地循环** | 按优先级**逐条尝试**，第一条成功即胜出（"补位"也在这里） | `delivery.go` 落地循环 |

所以 **filter 通过 ≠ 一定被投出**：它只是"有资格参与竞价"，最终是否胜出取决于 eCPM 排名与预算是否够。

**为什么不让 filter 直接选出最优的**：

- filter 不该知道计费方式——排序要算 eCPM，而 eCPM 依赖 `Pricing`（CPC 还要乘 pCTR 折算），那是策略层的知识；
- filter 无法处理"落地失败"——最高分的候选可能因**预算并发耗尽**而落地失败，需要补位到下一条，这属于落地循环。

**时序上的关键性质**：过滤发生在**扣钱之前**（②在⑤之前）。被 filter 拦下的候选
**一分钱都不会花**——不扣预算、不发票据、不发事件。

#### 3.1.2 调用次数与"顺序即成本"的量化收益

```go
for _, ad := range candidates {   // N 条候选 → chain.Check 被调用 N 次
	s.chain.Check(ctx, ad, req)
}
```

| 候选数 | `chain.Check` 次数 | 最多 Redis 次数（每条 2 次） |
| --- | --- | --- |
| 10 条 | 10 | 20 |
| 200 条（召回上限） | 200 | 400 |

**这就是 `DefaultChain` 顺序重要的原因**：被 `status` / `city` 拦下的候选**一次 Redis 都不会走**。

> 具体例子：召回 200 条，其中 180 条因地域不匹配被 `cityFilter` 拦下 →
> 实际 Redis 调用是 20 条 × 2 = **40 次**，而不是 200 × 2 = 400 次。
> 省下的是 360 次网络往返——`docs/patterns.md` 里"顺序即成本顺序"这句话的量化依据。

#### 3.1.3 怎么加一个新过滤器（责任链的核心卖点）

```go
// ① filter.go 里新增实现（约 10 行）
type deviceFilter struct{ devices []string }
func (deviceFilter) Name() string { return "device" }
func (f deviceFilter) Check(_ context.Context, ad *domainad.Ad, req Request) (bool, string) {
	if len(f.devices) > 0 && !slices.Contains(f.devices, req.Device) {
		return false, "设备不匹配"
	}
	return true, ""
}

// ② 加导出的构造器
func NewDeviceFilter(devices []string) Filter { return deviceFilter{devices: devices} }

// ③ 插进 DefaultChain（放在 city 之后、Redis 之前，保持成本顺序）
```

**`delivery.go`、HTTP/gRPC handler、测试都不需要改**——新条件自动生效，
且 `skipped` 里会自动出现 `"device: 设备不匹配"` 这个可读原因。

### 3.2 `delivery.go`：`DeliveryService`

**构造**：`NewDeliveryService(ads, chain, budget, clicks, publisher, options...)`
——**5 个必需依赖全是位置参数**（写不出"少传一个"的代码），可选配置才走 `Option`
（`WithClock` / `WithClickTTL` / `WithRecallLimit`）。这是对"忘了会怎样"这条判断规则的应用：
忘了传仓储会 nil panic，所以必须是位置参数；忘了传时钟只是用默认时间，所以可以是 Option。

#### `Select(ctx, Request) (*SelectResult, error)` —— 六步主链路

| 步 | 动作 | 调用 | 失败处理 |
| --- | --- | --- | --- |
| ① | 召回 | `ads.ListRunning(ctx, recall=200)` | 直接返回错误（仓储故障是故障） |
| ② | 过滤 | `chain.Check` → 4 个 `Filter.Check` | `skipped[reason]++`，跳过该候选 |
| ③ | 策略 + 排序分 | `pricing.NewPricing` → `Pricing.ECPM(ad, 0.02)` | `skipped["不支持的计费方式"]++` |
| ④ | 排序 | `sort.Slice`：score 倒序，**同分按 `ad.ID` 升序** | —（稳定排序保证可测） |
| ⑤ | 逐条落地 | `ImpressionPrice` → `SpendBudget` → `SaveClick` → `Publish` | 见下 |
| ⑥ | 兜底 | 全部失败 → 返回 `&SelectResult{Skipped} + ErrNoAdFill` | handler 翻译成 200 + `filled=false` |

**⑤ 的内部顺序与"补位"机制**：

```
charge = Pricing.ImpressionPrice(ad)          CPC=0 / CPM=BidFen/1000
if charge > 0:
    SpendBudget(adID, date, DailyBudgetFen, charge)   ★ Redis Lua 原子
      ErrBudgetExhausted → skipped["预算并发耗尽"]++ ; continue   ← 试下一条 = 补位
      其他错误           → return nil, err                       ← 故障，向上抛
clickID = newID("clk")
SaveClick(clickID, ClickToken{PriceFen: ClickPrice(ad), ...}, clickTTL)  ★ Redis SET 30m
Publish(曝光事件，PriceFen: charge)                                        ★ Kafka
return SelectResult{...}
```

- **为什么必须原子扣减**：`读余额 → 判断 → 扣减` 拆成三次请求，两个并发请求会同时看到"还够"，
  把预算扣成负数（超投）。Lua 在 Redis 里单线程执行，天然原子。
- **为什么 `ErrBudgetExhausted` 是"补位"而不是报错**：并发抢预算是**正常业务边界**，
  广告主没超支、用户没被影响，只是这条候选这轮没抢到，换下一条即可。
- **为什么发事件失败要忽略**（`_ = s.publisher.Publish(...)`）：广告已经（可能）花出去了，
  丢一条曝光事件是可接受损失；"让用户看不到广告"是更大的损失。注释写明生产应加本地重试/补偿。
- **凭证冻结价格**：`ClickToken.PriceFen = ClickPrice(ad)` 在**签发时**定死，
  之后广告主改出价不影响这次点击的计费（否则历史账单会随改价漂移）。
- **凭证冗余带 `BudgetFen` 与 `LandingURL`**：让点击链路少一次数据库查询——点击在延迟关键路径上。
  代价写在注释里：凭证有效期内（默认 30 min）改预算对已签发的不生效。

**`SelectResult` 的字段各有用途**：`AdID/Title/LandingURL/ClickURL` 给客户端展示，
`PriceFen`（点击价 + 本次已扣的曝光费，对两种计费都自洽）、`ChargeFen`（本次立即扣的钱）、
`Score`（"它为什么赢了"）、`Skipped`（"其它为什么没投"）。

**一个刻意的细节**：no-fill 时返回的 `SelectResult` **不为 nil**，只是没有广告字段。
因为"没投出去"恰恰是最需要诊断的时候，把 `skipped` 丢掉等于把排查线索丢了。

`defaultPCTR = 0.02` 是常数（真实系统这里是模型），但它直接决定 CPC 广告的排序分，
所以推导写清楚了：`eCPM = 出价 × pCTR × 1000`。

#### `Click(ctx, clickID) (ClickToken, int64, error)` —— 点击落账

```
token, err = clicks.LoadClick(clickID)          ★ Redis GET + json.Unmarshal
   失败（不存在/解析失败/过期） → ErrInvalidClick
charged = 0
if token.PriceFen > 0:                          ← CPC 才有；CPM 的凭证里是 0
    SpendBudget(adID, 今天, token.BudgetFen, token.PriceFen)   ★ Redis Lua
      成功               → charged = token.PriceFen
      ErrBudgetExhausted → charged = 0（**照常跳转**）
      其他错误           → 向上返回
Publish(点击事件{PriceFen: charged})            ★ Kafka（错误忽略）
return token, charged, nil
```

- **零 MySQL 访问**：价格、落地页、预算上限全来自凭证。
- **预算用完不是故障**：`charged=0` 但仍返回 token，handler 照常 302。
  "把人拦下来既没意义（预算问题不该让用户承担），也影响体验"。
- **注意计费口径的边界**：`token.PriceFen > 0` 判断的是"这次点击要不要收钱"。
  CPM 广告的凭证 `PriceFen=0`，所以 CPM 点击**不扣钱也不发计费额**，但事件仍然发（报表 CTR 需要它）。
- **口径与 `Select` 的分工**：曝光费在 `Select` 里已扣；点击费在 `Click` 里扣。
  所以"一次 CPM 曝光 + 一次点击"的总消耗 = `ImpressionPrice`（点击不再收）。

#### `newID(prefix)` 与包级常量

`newID` 用 `crypto/rand` 取 8 字节转 hex（`clk-` / `imp-` / `clk-ev-` 前缀）；
`rand.Read` 失败时降级为 `prefix-<UnixNano>`，保证不会因为熵源问题让主链路失败。

---

## 四、`application/report`：报表用例（**一个包、两个入口、两个进程**）

| 函数 | 职责 | **触发方** |
| --- | --- | --- |
| `NewReportService(ads, events, options...)` | 装配两个仓储 + 时钟 | `cmd/server` 与 `cmd/worker` 各建一个 |
| `ReportService.Daily(ctx, advertiserID, adID)` | 单广告当天报表（含归属校验与口径计算） | **读侧**：`GET /api/v1/ads/:id/report` → `report.Handler.Report`（HTTP，需登录） |
| `ReportService.ConsumeEvent(ctx, event)` | 仅 `events.Insert`（幂等落库） | **写侧**：`cmd/worker` 的 Kafka 消费循环 |

**先记住主次**：这两个方法**同属一条链路的两端**，但主用途是 `Daily`（广告主查报表）；
`ConsumeEvent` 是"顺带挂在这里"的写侧入口，只在 worker 进程里被调用。

### 4.1 为什么要放在同一个包里

不是"没来得及拆"，而是**当前规模下的正确选择**：

- 两者操作的是**同一份数据**（`events` 表）——写侧把"发生了什么"记成事实，读侧把事实聚合成指标；
- 概念上是同一件事："**事件 → 可统计事实**"；
- 拆开的判据是"新增一个包能不能让某块**独立演进**"（`docs/patterns.md` 13.5）。现在写侧只有
  **1 个方法、1 行实现、不依赖额外东西**，拆出去只会多一个包、多一次装配，拿不到任何收益。

**触发拆分的条件（满足任一条再拆）**：

| 条件 | 该怎么拆 |
| --- | --- |
| 消费侧动作从"1 行 Insert"变成多个（落库 + 实时告警 + 更新计数器 + 触发归因…） | 拆出独立包（此时它有 ≥3 个方法，分包回本） |
| 消费侧需要独立部署 / 独立负责人 | 拆包（这时包边界 = 团队边界） |
| 消费侧开始依赖与本包不同的东西（发 Kafka、调外部 API） | 拆包（依赖不同说明概念不同） |
| `service.go` 涨到 200 行以上，或出现两组互不相关的函数 | 至少拆**文件**（`daily.go` + `consume.go`），不必拆包 |

这条判断标准已经写进代码的**包注释**（`internal/application/report/service.go` 顶部），
所以下次读代码的人不必再猜"这是不是遗留问题"。

### 4.2 `Daily` 的调用链

```
GET /api/v1/ads/:id/report
└─ report.Handler.Report → respond.PathID
   └─ ReportService.Daily(ctx, accountID, adID)          ← 本包的读侧入口
      ├─ ads.FindByID(adID) → domainad.Repository 端口
      │     domain.ErrNotFound → application.ErrAdNotFound（404）
      ├─ ad.AdvertiserID != advertiserID → application.ErrForbidden（403）
      ├─ startOfDay = time.Date(Y,M,D,0,0,0,0, now.Location())   ← 自然日；**没有 date 参数**
      ├─ events.Stats(adID, startOfDay) → domainevent.Repository 端口
      │     → 一条聚合 SQL（SUM(CASE WHEN ...) + COALESCE）
      ├─ CTR = Clicks / Impressions   （仅当 Impressions > 0，否则保持 0）
      └─ CPC = CostFen / Clicks       （仅当 Clicks > 0）
```

**这条链路只读 MySQL**（`ads` + 聚合 `events`），不碰 Redis、不发 Kafka。

**四个业务决策**：

1. **归属校验在这里而不是 handler**：所以 HTTP 与 gRPC 两个入口不可能各写一套（也不可能漏一个）。
2. **自然日而不是滚动 24 小时**：`time.Date(...)` 取本地时区当天 0 点。
   广告主看报表的心智是"今天花了多少"，不是"最近 24 小时"。
3. **口径只实现一次**：`CTR`/`CPC` 在结构体里算好再返回。否则调用方各自除，
   很快就会出现"HTTP 的分母用曝光、gRPC 的用请求数"这种静默不一致。
4. **除零保护用"仅当 > 0"而不是产生 NaN**：没曝光时 `CTR` 就是 0，调用方不需要特殊判断。

**只能查"今天"**：`startOfDay` 由当前时钟算出，接口没有 `date` 参数。数据其实是齐的
（`events.occurred_at` 精确到秒且有索引），缺的只是入参——加一个 `date string` 即可支持历史查询。

**`cost_fen` 为什么可靠**：它 SUM 的是事件表里的 `price_fen`，而价格在事件产生时就冻结写死了，
所以广告主事后改出价**不会**让历史报表跟着变（对账场景的关键性质）。

### 4.3 `ConsumeEvent` 的调用链

```
cmd/worker 的 Consumer.Run 循环（infra/mq/mq.go:104）
└─ handleWithRetry(ctx, handler, event)          ← 失败重试 1 次（sleep 50ms）
   └─ handler 闭包（cmd/worker/main.go:51）
      └─ ReportService.ConsumeEvent(ctx, event)  ← 本包的写侧入口
         └─ events.Insert(ctx, &event) → domainevent.Repository 端口
              → INSERT ... ON DUPLICATE KEY DO NOTHING   ★ 幂等
```

**幂等由下游保证，不在 service 里判断**：事件主键是**业务生成**的（曝光 `imp-<hex>`、
点击 `clk-ev-<clickID>`），主键冲突被忽略。所以"同一条 Kafka 消息重复投递"与
"同一张点击门票被点两次"都会被去重，页面不需要"先查再插"（那会多一次往返且有竞态）。

**`ConsumeEvent` 的位置是一个"承认的将就"**：注释直接写了"放在 `ReportService` 里有点别扭？
它的本质是'事件 → 可统计的事实'，而这正是报表链路的入口。"——把权衡写在代码里，
比假装结构完美更有价值。

### 4.4 它证明了 worker 与 server 共用 application 层

`cmd/worker/main.go` 只做"建 MySQL 连接 → `NewReportService` → `consumer.Run(ctx, ConsumeEvent)`"，
**消费逻辑一行都不在 `cmd/worker` 里**。副作用是：worker 传进去的 `Ads` 仓储在消费路径上用不到
（那是 `Daily` 要的），属于构造函数要求两个仓储带来的多余装配——代码注释里也标明了这一点。

### 4.5 三个包的触发点一览（从请求反查包）

| 入口 | handler | application 包 · 方法 | 用 `pricing`？ |
| --- | --- | --- | --- |
| `POST /api/v1/accounts` | `account.Handler.Register` | `account.AuthService.Register` | — |
| `POST /api/v1/sessions` | `account.Handler.Login` | `account.AuthService.Login` | — |
| `POST /api/v1/ads` | `ad.Handler.CreateAd` | `ad.AdService.Create` | ✅ 调 `NewPricing` **校验**计费方式 |
| `GET /api/v1/ads` | `ad.Handler.ListAds` | `ad.AdService.List` | — |
| `GET /api/v1/ads/:id` | `ad.Handler.GetAd` | `ad.AdService.Get` | — |
| `POST /api/v1/ads/:id/status` | `ad.Handler.SetAdStatus` | `ad.AdService.SetStatus` | — |
| **`GET /api/v1/ads/:id/report`** | `report.Handler.Report` | **`report.ReportService.Daily`** | — |
| `POST /api/v1/delivery/select` | `delivery.Handler.Select` | `delivery.DeliveryService.Select` | ✅ 调 `ECPM`/两种价格**计算** |
| `GET /click` | `delivery.Handler.Click` | `delivery.DeliveryService.Click` | —（只用门票里冻结的价） |
| `rpc SelectAd`（gRPC） | `grpc.Server.SelectAd` | `delivery.DeliveryService.Select`（同一个） | ✅ |
| （无 HTTP 入口）`cmd/worker` | — | `report.ReportService.ConsumeEvent` | — |

**两个观察**：

1. **`pricing` 没有自己的请求入口**——它是被 `ad`（**校验**）和 `delivery`（**计算**）共用的策略。
   用法不同，所以它既不该塞进 `ad`，也不该塞进 `delivery`。
2. **`delivery` 是唯一有多个入口的包**：HTTP 的 select/click + gRPC 的 `SelectAd`，
   三个入口共享同一个 `DeliveryService`——这也是它必须保持"零协议依赖"的原因。

---

## 五、`interfaces` 全层

### 5.1 HTTP：`respond` — 错误映射唯一出口

| 函数 | 行为 |
| --- | --- |
| `BadRequest(c, message)` | `400 + ErrorBody{error}` |
| `Failure(c, err)` | 哨兵错误 → 状态码（见下表），**default → 500 且只给"服务异常"** |
| `PathID(c, name)` | 解析路径参数为正 int64；失败时**已写好 400 响应**并返回 `false` |

| 哨兵 | 码 | | 哨兵 | 码 |
| --- | --- | --- | --- | --- |
| `ErrInvalidInput` / `ErrWeakPassword` | 400 | | `ErrAdNotFound` | 404 |
| `ErrInvalidCredentials` / `ErrInvalidClick` | 401 | | `ErrUsernameTaken` | 409 |
| `ErrForbidden` | 403 | | 其他 | 500（文案不含内部信息） |

**集中在一处的价值**：新增错误类型只改这里，不会出现"同一个错误在广告接口是 400、在报表接口是 500"。
`ErrorBody` 是**导出的**——它是对外契约的一部分，契约测试要引用它断言键名。

### 5.2 HTTP：各资源包（每包 `dto.go` 契约 + `handler.go` 执行）

| 包 | 函数 | 做的事 |
| --- | --- | --- |
| `account` | `New(auth)` / `Register` / `Login` | 绑定 → `AuthService.Register/Login` → 201/200；`ExpiresIn()` 换算 `expires_in` |
| `ad` | `New` / `newAdResponse` / `CreateAd` / `ListAds` / `GetAd` / `SetAdStatus` | `newAdResponse` 是**实体→DTO 的唯一转换函数**，4 个端点共用；其余全是"绑定 → 调 service → 映射" |
| `delivery` | `New` / `WithClock` / `Select` / `Click` | `Select`：`ErrNoAdFill` → **200 + noFillResponse**，其他走 `Failure`；`Click`：出错 → **410**，成功 → **302** |
| `report` | `New` / `Report` | `PathID` → `Daily` → 200；**handler 里没有任何除法**（口径在 service） |

**两处 DTO 设计**：

- `adResponse` **显式列出 8 个字段**：改表结构不会意外改接口契约（改列名不会改 JSON 键名）。
- `selectResponse` 与 `noFillResponse` **刻意是两个类型**：`charge_fen: 0` 在 CPC 下是有意义的值，
  不能用 `omitempty` 合并（否则调用方看到的是"没这个字段"而不是"值为 0"）。
  这也是 `docs/patterns.md` 第 13.3 节专门讲的坑。

**`delivery.Handler` 自己也有 `WithClock`**：与 `grpc.Server.WithClock` 风格一致，
两个入口的时钟注入方式统一（否则测试要记两套写法）。

### 5.3 HTTP：`router` — HTTP 侧组合根

`router.New(auth, ads, deliverySvc, reports) *gin.Engine` 做三件事：

1. **中间件顺序**：`gin.Recovery()` → `RequestLog()` → `CORS()`
   （注释写明"Recovery 必须最外层，否则 panic 没人接"；CORS 要在鉴权前处理 preflight）。
2. **三组路由**：`/health` 内联；公开组（注册/登录/投放/点击）；authed 组
   `engine.Group("/api/v1", middleware.Auth(auth))`（4 个广告端点 + 报表）。
3. **组装各资源 handler**——它是唯一同时认识所有资源包与中间件的地方，所以资源包之间互不引用。

**注释里必须写清的一点**：投放与点击**为什么不挂 JWT**（媒体侧调用，真实系统用内网或媒体签名
`app_id + secret + 时间戳`）。不写清楚就是安全隐患。

`contract_test.go`（属于这个包）用 `testkit` 拼出完整路由，断言**每个响应的 JSON 键集合**——
它是"重构不悄悄改字段名"唯一又快又准的护栏（业务测试不关心键名，冒烟要起完整栈）。

### 5.4 gRPC：`interfaces/grpc` — 零业务判断的适配器

| 函数 | 职责 |
| --- | --- |
| `NewServer(delivery, options...)` / `WithClock` | 装配 + 可注入时钟（默认真实时钟 UTC） |
| `Server.SelectAd(ctx, *pb.Request)` | **唯一端点**：pb ⇄ `appdelivery.Request` 翻译 + error 语义映射 |
| `skippedOf(result)` | 安全取 `skipped`（no-fill 时 `result` 可能为 nil） |
| `toSkipped(map[string]int)` | `map[string]int` → proto 的 `map[string]int32`；空则返回 nil |
| `NewServerInstance(server)` | `grpc.NewServer()` + `RegisterDeliveryServiceServer`（不启动） |
| `Listen(addr)` | `net.Listen("tcp", addr)` |

**`SelectAd` 的错误语义三分支**（这是 gRPC 适配器唯一需要判断的地方，且是**协议语义**而非业务）：

| 情况 | 返回 |
| --- | --- |
| `ErrNoAdFill` | `&pb.Response{Filled:false, Skipped:...}, nil` —— **不是 error** |
| `ErrInvalidInput` | `status.Error(codes.InvalidArgument, err.Error())` |
| 其他 | `status.Error(codes.Internal, "投放服务异常")`（不泄露内部错误） |

**为什么"没有广告可投"不用 error 表达**：空结果是**正常业务结果**；
用 error 会让调用方把"今天没人出价"当成故障去告警，污染错误率指标。
proto 里带 `map<string,int32> skipped`，所以 gRPC 调用方也能回答"为什么没投出去"。

**它证明了"业务与协议解耦"**：`Server` 只持有 `*appdelivery.DeliveryService`，
一行业务判断都没有——所以 HTTP 与 gRPC 的行为不可能不一致。
`server_test.go` 用 **bufconn**（内存管道）真跑一遍 gRPC，不占端口。

### 5.5 两个入口的行为对照

| | HTTP | gRPC |
| --- | --- | --- |
| 端点 | 10 个（含广告管理、报表、退出登录） | 1 个（只有 `SelectAd`） |
| **鉴权** | `middleware.Auth`（**JWT**：人登录后换令牌，`Bearer` 携带） | **`APIKeyInterceptor`（预共享 API Key）**：机器调用，metadata `x-adx-key` |
| 空结果 | `200 {filled:false, skipped}` | `{filled:false, skipped}, nil` |
| 参数错误 | `400 {error}` | `codes.InvalidArgument` |
| 内部错误 | `500 {"error":"服务异常"}` | `codes.Internal "服务异常"` |
| **panic 兜底** | `gin.Recovery()`（最外层） | **`UnaryInterceptor` 的 recover**（[interceptor.go](../internal/interfaces/grpc/interceptor.go)） |
| **访问日志** | `middleware.RequestLog()` | **同一个 `UnaryInterceptor`**（一行 `[grpc] <方法> -> <状态码> in <耗时>`） |
| 服务层 | **同一个** `DeliveryService` | **同一个** `DeliveryService` |

**为什么两边用不同凭证**：HTTP 的调用方是**人**（浏览器，先登录再操作自己的资产）→ JWT 会话令牌；
gRPC 的调用方是**机器**（媒体服务器，没有"登录"动作、需要长期可轮换的凭证）→ 预共享 API Key。
真实系统更常见的是 **mTLS** 或 **`app_id + secret + 时间戳` 签名**（后者还能防重放），
API Key 是这两者之间成本最低、又能挡住"裸暴露端口被刷"的中间档。

**`GRPC_API_KEY` 的三种状态**：

| 配置 | 行为 |
| --- | --- |
| 未配置（空） | **不校验**，启动时打印告警（本地开发默认） |
| 已配但 < 16 字符 | **启动失败**（与 `JWT_SECRET` 同一套理由：弱凭证是安全问题） |
| 已配且 ≥ 16 字符 | 校验 metadata `x-adx-key`；缺失/错误都返回**同一个** `codes.Unauthenticated "缺少或错误的凭证"` |

三个实现细节：用 `crypto/subtle.ConstantTimeCompare`（防时序侧信道）、
缺失与错误**同一文案**（不给攻击者区分信号）、错误信息与日志都**不打印 key 本身**。

**为什么这条鉴权不是可选的"加分项"**：`cpmPricing.ImpressionPrice = BidFen / 1000`——
**CPM 广告在 `select` 那一刻就扣预算**。没有鉴权时，任何人连上 `:9090` 循环请求就能刷光广告主预算
（100 元预算 / 5 分一次 = 2000 次请求），同时响应的 `skipped` 会泄露投放策略。
所以 compose 里 `9090` 现在**只绑回环**（`127.0.0.1:9090:9090`），而不是 `0.0.0.0`。

**关于 panic 兜底这条对称性**：HTTP 侧靠 `gin.Recovery()`，而 gRPC **默认没有任何兜底**——
handler 里 panic 会直接断开整条 RPC 连接，客户端只看到一个不明的传输层错误。
所以 `cmd/server` 在创建 gRPC server 时显式挂了 interceptor：

```go
grpcServer := interfacesgrpc.NewServerInstance(
    interfacesgrpc.NewServer(app.delivery),
    grpc.ChainUnaryInterceptor(
        interfacesgrpc.UnaryInterceptor(nil),          // 外层：recover + 访问日志
        interfacesgrpc.APIKeyInterceptor(cfg.GRPCAPIKey), // 内层：预共享凭证校验
    ),
)
```

**顺序有语义**：`ChainUnaryInterceptor` 的第一个在最外层。recovery 必须最外，否则鉴权里的 panic
没人接；而把鉴权放在内层的好处是——**它拒绝的请求同样会被外层记一条 `Unauthenticated` 日志**，
便于发现"有人在猜 key"。

它的行为与 HTTP 侧刻意对齐：**panic → `codes.Internal` + 文案"服务异常"**（与 HTTP 的 500 文案一致，
都不泄露内部信息），并且**这一次调用仍然留下访问日志**（否则线上只会看到一个"没有日志的失败请求"）。
`interceptor_test.go` 用 bufconn + 一个"一定会 panic"的假 service 钉住了这三件事，
另有 `TestAPIKeyInterceptor` 覆盖"没带/带错/带对 key"三条路径。

### 5.6 JWT 的鉴权模型：验签 ≠ 查表

这是最容易被误解的一点——很多人默认"登录态一定存在 Redis 里"。
**本项目的 JWT 完全无状态：服务端不存 token，只保管签名密钥。**

#### 5.6.1 存在哪：客户端

本项目没有前端代码，所以"存哪"由调用方决定（浏览器 `localStorage`/`cookie`、移动端 keychain、
或只在内存）。服务端只做两件事：**签发**与**验签**。

三处证据（可在运行中的栈上用 `docker compose exec` 复现）：

| 检查 | 结果 |
| --- | --- |
| Redis 的键 | 只有 `adx:budget` / `adx:freq` / `adx:click` / `adx:clk-dedupe`——**0 个与 token 相关** |
| `accounts` 表字段 | `id, username, password_hash, balance_fen, created_at`——**没有 token 列** |
| `AuthService` 依赖 | 只有 `accounts Repository` + 密钥 + TTL + 时钟——**没有 Redis** |

#### 5.6.2 一个真实 token 的解剖

```
长度 165 字符，三段：36 / 84 / 43
```

| 段 | 解码后 | 说明 |
| --- | --- | --- |
| 1 header | `{"alg":"HS256","typ":"JWT"}` | 明文 |
| 2 payload | `{"iss":"adx-lite","sub":"33","exp":1792558491,"iat":1792551291}` | **明文** |
| 3 signature | `xKJZUlxnntrhPBzY...`（43 字符原始字节） | 不可读 |

**payload 是明文的**：`base64url` 只是编码，不是加密。谁拿到 token 都能看到 `sub=33`（账户 ID）。
这就是为什么 JWT 里**不能放敏感信息**——本项目只放账户 ID，所以没问题。

#### 5.6.3 鉴权怎么做：重算签名

```
服务端收到 token：
  ① 按 "." 切成三段：header.payload.signature
  ② 用配置里的 secret 重算：

       期望签名 = BASE64URL( HMAC-SHA256(secret, header + "." + payload) )

  ③ 常量时间比对"期望签名"与"第 3 段"
       一致 → payload 没被改过，且确实由持有 secret 者签发 → 放行
       不一致 → 401
  ④ 校验 payload 里的 exp（是否过期）
```

**关键**：服务端是"**拿自己算出来的签名**"去比"token 里的签名"，而**不是**"拿 token 去和存的一份对账"。
所以没有存储也能判定真假——类比：**钞票靠水印验真，不靠每张钞票的登记簿**。

#### 5.6.4 三个实验（在真实栈上验证过）

| 实验 | 操作 | 结果 | 说明 |
| --- | --- | --- | --- |
| 1 | 用原 token 请求 `GET /api/v1/ads` | `200` | 正常通过 |
| 2 | 把 payload 的 `sub` 从 `33` 改成 `34`，**签名不动** | **`401`** | 重算的签名对不上 → 证明是"重算"而非"查表" |
| 3 | 用**真实 secret** 重新签一个 `sub=34` 的 token | **`200`** | 服务端认不出这是伪造的——**它没有任何记录可比对** |

**实验 3 的结论最重要**：

> **`JWT_SECRET` 就是全部安全性。** 谁拿到密钥，谁就能签发任意身份（任意 `sub`、任意 `exp`）。
> 所以密钥必须保密（≥16 字符只是启动校验的底线，生产应 32+ 随机字节）、必须能轮换、
> 绝不能进代码库（本项目用环境变量，`.env` 已在 `.gitignore` 里，compose 里的是开发占位值）。

#### 5.6.5 与传统 Session 的对比

| | **JWT（本项目）** | 传统 Session |
| --- | --- | --- |
| 服务端存什么 | **什么都不存**（只有密钥） | session 数据（Redis/内存） |
| 客户端带什么 | 完整凭证 + 声明 + 签名 | 一个随机 ID |
| 鉴权怎么做 | **验签**（纯 CPU，微秒级） | **查表**（一次 Redis GET） |
| 多实例部署 | 天然支持（无需共享状态） | 需要共享 session 存储 |
| Redis 挂了 | 鉴权**照常工作** | 鉴权全挂 |
| 吊销 | ❌ 做不到 | ✅ 删 key 即可 |
| 存储成本 | 0 | 每会话一条 |

**为什么本项目选 JWT**：内部系统、单一角色、多实例部署简单、鉴权不需要额外 I/O。

**三个无法回避的代价**：

| 代价 | 具体表现 |
| --- | --- |
| **不可吊销** | 退出登录只是客户端丢弃 token，服务端仍认；**改密码后旧 token 在 TTL 内依然有效** |
| **payload 明文** | 令牌里不能放敏感数据 |
| **密钥是单点** | 密钥泄露 = 任何人可签发任意身份（实验 3） |

#### 5.6.6 无状态下的"失效"只能靠两个旋钮

因为服务端没有"删除"这个动作，"凭证何时失效"只能写在令牌自己身上：

```json
{"exp": 1792558491}   // Unix 秒，签发时 = now + JWT_TTL
```

`jwt.ParseWithClaims` 会**自动校验 `exp`**，过期则 `token.Valid == false` → 401。

| 旋钮 | 效果 |
| --- | --- |
| `JWT_TTL`（默认 2h） | 缩短可减少泄露窗口，但用户要更频繁重新登录 |
| `JWT_SECRET` 轮换 | 立即让**所有**令牌失效（无差别打击） |

#### 5.6.7 已实现：`jti` 黑名单让"退出登录"真正生效

**不要**把完整 JWT 存进 Redis——那是"把无状态改成有状态"最差的形态（白付了验签成本，又背上存储）。
本项目采用**只记"已吊销"的 `jti` 名单**：

```
登录：claims 里加 jti（16 字节随机 hex）           → 每个令牌有唯一 ID
退出：POST /api/v1/sessions/logout
        └─ Redis SET adx:jwt-revoked:<jti> "1" EX <令牌剩余有效期>
鉴权：ParseToken 验签通过后，EXISTS adx:jwt-revoked:<jti>
        命中 → 401「令牌无效或已过期」
```

| 涉及层 | 落点 |
| --- | --- |
| **application** | `AuthService.Login` 签发时写 `jti`；`AuthService.ParseToken(ctx, raw)` 验签后查名单；新增 `AuthService.Logout(ctx, raw)` |
| **端口** | `application.TokenRevoker { Revoke(ctx, tokenID, ttl); IsRevoked(ctx, tokenID) }` |
| **infra（Redis）** | `cache.Client.Revoke` → `SET ... EX ttl`；`IsRevoked` → `EXISTS`（EXISTS 天然包含"已过期=不在"，不必自己判断 TTL） |
| **infra（gin 中间件）** | `TokenParser` 端口签名加 `ctx`（要查 Redis）；中间件把**原始令牌**放进 context（key `rawToken`），供 logout 读取 |
| **interfaces** | `POST /api/v1/sessions/logout`（挂在 authed 组）→ `204 No Content` |

**四个刻意的设计选择**：

| 选择 | 理由 |
| --- | --- |
| **TTL = 令牌剩余有效期**（`exp - now`），不是完整 TTL | 过期令牌本来就无效，再记是浪费；而且名单不会无限增长 |
| 名单只存**已吊销**的令牌 | 正常情况下名单几乎为空，所以每次鉴权只是一次 `EXISTS`（几十微秒） |
| 吊销名单**读失败 → 拒绝**（fail closed） | 与预算/频控的"读失败放行"相反：那边放行是"宁可少赚"，这边放行是"让已退出的令牌继续可用"，安全方向错误 |
| 只吊销"当前这一个"令牌 | 同一账户可能有多个令牌（多设备），退出一个不该全部下线 |

**实测（真实栈）**：

```
登录 payload: {"iss":"adx-lite","sub":"33","exp":...,"jti":"1164fcb4..."}
退出前 GET /ads → 200
POST /sessions/logout → 204
退出后 GET /ads → 401
Redis: adx:jwt-revoked:1164fcb4...  TTL=7198（≈ 令牌剩余有效期）
```

**仍未做的**：改密码后批量吊销该账户的**所有**令牌（需要"账户 → 有效 jti 列表"的反向索引，
或用 5.6.5 表格里提到的 `token_version` 版本号方案）。目前只有"单个令牌退出"这一条路。

**另一个方案（未采用）**：账户表加 `token_version`，登录时写进 claims，改密/登出时 `version++`，
鉴权时比对——好处是"一次吊销全部设备"，代价是每次鉴权要读一次版本号（DB 或缓存）。

---

## 六、四者合起来回答"一次请求经过了什么"

```
POST /api/v1/delivery/select
  interfaces/http/delivery.Handler.Select        绑定 DTO + 注入时钟
    └─ application/delivery.DeliveryService.Select
         ├─ domain/ad.Repository.ListRunning      召回（端口 → persistencead.Ads）
         ├─ delivery.Chain.Check                  责任链（4 个 Filter.Check）
         │    ├─ domain/ad.Ad.CanServe / MatchesCity     领域不变量
         │    └─ application.BudgetStore / FrequencyLimiter  端口 → infra/cache
         ├─ pricing.Pricing.ECPM                  策略（CPC/CPM 折算到同一量纲）
         ├─ application.BudgetSpender.SpendBudget 端口 → cache Lua 原子扣减
         └─ application.ClickStore.SaveClick      端口 → cache SET（冻结价格 + TTL）
  ← 200 selectResponse{...}          （no-fill 时 200 noFillResponse{filled:false, skipped}）
```

`interfaces` 负责**翻译**（DTO/pb ⇄ 入参出参），`delivery` 负责**编排**（步骤与失败策略），
`pricing` 负责**规则**（不同计费方式的行为组合），`report` 负责**读侧口径**（聚合与派生指标）。
四者的共同约束是：**只认识 `domain` 的接口**——所以 `internal/testkit` 的内存替身能让 25 个测试
在几秒内离线跑完，而这正是这套分层"做对了"的最直接证据。

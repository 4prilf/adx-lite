# 设计模式与架构决策（学习笔记）

这份文档是项目的"讲解版"：每个模式都按 **问题 → 做法 → 代价 → 什么时候别用 → 面试怎么讲** 来写。
代码量很小（生产代码约 2,900 行，测试与替身约 1,060 行），建议按本文顺序读代码，读完能完整复述整条链路。

---

## 一、策略模式 + 简单工厂：计费方式

**位置**：`internal/application/pricing/pricing.go`

### 问题（不用它会怎样）

如果写成这样：

```go
// 反例
func ecpm(ad *model.Ad, pctr float64) float64 {
    switch ad.BidType {
    case "cpc": return float64(ad.BidFen) * pctr * 1000
    case "cpm": return float64(ad.BidFen)
    }
    return 0
}
func impressionPrice(ad *model.Ad) int64 { /* 又一个 switch */ }
func clickPrice(ad *model.Ad) int64      { /* 第三个 switch */ }
```

加一种 oCPC（按转化出价）时，你要改 **三个** switch，且三者容易改漏一个——
"排序用 oCPC 折算、但计费还按 CPC 收钱"这种 bug 在线上就是资损。
更糟的是：`return 0` 这种"默认分支"会让加错的计费方式静默变成"免费投放"。

### 做法

```go
type Pricing interface {
    Name() string
    ECPM(ad *model.Ad, pCTR float64) float64 // 排序分：每千次曝光期望收入
    ImpressionPrice(ad *model.Ad) int64      // 曝光时收多少
    ClickPrice(ad *model.Ad) int64           // 点击时收多少
}
```

两个实现分别放在同一文件里（`cpcPricing` / `cpmPricing`），用工厂选择：

```go
func NewPricing(bidType model.BidType) (Pricing, error) {
    switch bidType {
    case model.BidCPC: return cpcPricing{}, nil
    case model.BidCPM: return cpmPricing{}, nil
    default: return nil, fmt.Errorf("%w: 不支持的计费方式 %q", ErrInvalidInput, bidType)
    }
}
```

关键细节：**三个方法放同一个接口**，因为它们必须成套变更。
只抽 `ECPM` 而把计费留在外面，等于把"排序口径"和"收钱口径"拆开，反而更容易错。

### 代价

- 多一个文件、多一层接口调用（可忽略）；
- 计费方式之间共享的逻辑（例如都给"新客首单"打折）需要额外抽组合层。

### 什么时候别用

只有 **两种** 计费方式、且**确定不会再加**时，switch 更好读。判断标准不是"现在有几个实现"，
而是"半年内会不会有第三个"。广告系统的答案是会，所以这里值得抽。

### 面试怎么讲

> "计费方式本质是三种行为的组合：怎么算排序分、曝光收多少、点击收多少。这三件事必须成套变，
> 所以我把它们放在一个接口里，用工厂按 bidType 选实现。加 oCPC 时就是新增一个文件 + 工厂一行，
> 不改任何已有代码——这就是开闭原则的实际收益，不是口号。"

---

## 二、责任链：投放过滤

**位置**：`internal/application/delivery/filter.go`

### 问题

投放要过的关卡会越来越多：状态、地域、设备、时段、预算、频控、人群包、黑名单……
如果写成一个函数：

```go
// 反例
func canServe(ad *model.Ad, req Request) bool {
    if ad.Status != running { return false }
    if !ad.MatchesCity(req.City) { return false }
    if spent >= ad.Budget { return false }
    // 每加一个条件就改这个函数
    return true
}
```

三个问题：① 永远只有一个 `false`，**不知道是哪一关拦的**（排查时只能加日志重跑）；
② 无法单独测试某一关；③ 顺序被函数体顺序隐式决定，改顺序很危险。

### 做法

```go
type Filter interface {
    Name() string
    Check(ctx context.Context, ad *model.Ad, req Request) (bool, string) // 通过? 不通过的原因
}

type Chain struct{ filters []Filter }
func (c *Chain) Check(ctx, ad, req) (bool, string) {
    for _, f := range c.filters {
        if ok, reason := f.Check(ctx, ad, req); !ok {
            return false, f.Name() + ": " + reason
        }
    }
    return true, ""
}
```

顺序即成本顺序（这一点写在 `DefaultChain` 的注释里）：

```go
NewStatusFilter(),                      // 纯内存，最便宜
NewCityFilter(),                        // 纯内存
NewBudgetFilter(budget),                // 一次 Redis GET
NewFrequencyFilter(limiter, freqLimit), // 一次 Redis INCR
```

结果会汇总成 `skipped` 返回给调用方：

```
{"filled": false, "skipped": {"city: 地域不匹配": 1}}
```

### 一个真实踩到的坑

第一版里 `Select` 在"没有广告可投"时返回 `nil, ErrNoAdFill`，把 `skipped` 丢了。
**而"没投出去"恰恰是最需要诊断的时候**——线上表现就是"广告不投了，但看不出为什么"。
修复方式是：即使 no-fill 也返回一个带 `skipped` 的结果对象（`internal/application/delivery/delivery.go` 末尾）。

### 代价

- 每次请求多几个接口调用（纳秒级，可忽略）；
- 过滤器之间的依赖要小心（例如"预算"依赖"定向"先筛过，否则会白查 Redis）——所以顺序要写清楚并注释。

### 什么时候别用

过滤条件少于 3 个、且**永远**只返回 bool 就够（不需要原因）时，一个函数更直接。
责任链的价值来自"原因可解释"和"条件可增长"，两者缺一，它只是增加了抽象。

### 面试怎么讲

> "投放过滤我做成责任链，每个条件返回 (通过?, 原因)。直接收益是'为什么这条广告没投出去'
> 变成了接口返回值里的一个字段，而不是靠加日志重跑。另外顺序是有意排的：内存判断在前、
> 查 Redis 的在后——判定顺序就是成本顺序。"

---

## 三、仓储模式 + 依赖倒置

**位置**：`internal/domain/`（接口）、`repository/mysqldb`（GORM）、`internal/testkit`（测试替身）

### 问题

最省事的写法是 service 直接拿 `*gorm.DB` 写 SQL。后果：

- 业务测试必须先起 MySQL（于是很多人干脆不写测试）；
- 想加缓存层/换存储，要改业务代码；
- 读 service 时被 SQL 噪音打断。

### 做法

service 定义端口（`filter.go` 里的 `BudgetStore`、`delivery.go` 里的 `BudgetSpender`/`ClickStore`），
repository 包定义 `AccountRepository`/`AdRepository`/`EventRepository`，infra 提供实现。

**生产只有一套实现，替身归测试**：

| 实现 | 位置 | 用途 |
| --- | --- | --- |
| MySQL/GORM | `repository/mysqldb` | 生产唯一实现 |
| 内存（map + mutex） | `internal/testkit` | 单元测试；只被 `*_test.go` 引用，不编进二进制 |

```go
// service_test.go：service 一行不改，只换实现
repo := testkit.NewAds()
mem := testkit.NewCache()
delivery := service.NewDeliveryService(repo, service.DefaultChain(mem, mem, 3), mem, mem, pub)
```

**为什么替身不放在 `internal/domain/memory`**：那个位置会被当成"第二种生产实现"，
于是要维护两套语义、要回答"线上为什么不用它"。放到 `testkit` 之后语义很明确——
它只在测试里存在，而且哨兵错误（`ErrBudgetExhausted`）复用生产的值，
保证 `errors.Is` 的判断在生产/测试下一致。

### 代价

- 多一层接口，简单 CRUD 会显得"绕"；
- 内存实现的**语义必须与生产实现对齐**（唯一键冲突、原子加款、事件幂等），
  否则测试给出的是错误的安全感。本项目的做法是把这些语义差异写在注释里，并各写一条断言。

### 什么时候别用

一个只有 3 张表、没有第二个存储、也不打算写测试的小工具，直接用 GORM 更省事。
判断标准：**"我能不能在不起数据库的情况下测业务逻辑"**——需要，就值得抽仓储。

### 面试怎么讲

> "仓储接口不只是为了'能换数据库'，更直接的价值是测试：我的 25 个测试全部离线跑完，
> 因为业务只依赖接口。`internal/testkit` 里的替身就是同一套接口的另一种实现——
> 如果架构没做对，这个替身是写不出来的。"

---

## 四、选项模式（functional options）

**位置**：`internal/application/options.go`

### 问题

```go
// 反例：参数会持续膨胀
func NewDeliveryService(ads, chain, budget, clicks, publisher) *DeliveryService
// 后来要加：时钟、召回条数、点击 TTL、频控上限、日志、指标……
```

参数一多就变成一长串"没人记得住顺序"的位置参数；而且测试要传 7 个才能改 1 个。

### 做法

```go
type options struct {
    now func() time.Time
    tokenTTL, clickTTL time.Duration
    recallLimit, freqLimit int
}
type Option func(*options)

func WithClock(now func() time.Time) Option { return func(o *options) { o.now = now } }
// ...
func defaultOptions(opts ...Option) *options {
    o := &options{ now: time.Now, tokenTTL: 2*time.Hour, clickTTL: 30*time.Minute, recallLimit: 200, freqLimit: 3 }
    for _, opt := range opts { opt(o) }
    return o
}
```

**关键设计：所有服务共用一个 `options` 结构**。如果每个服务各写一套 Option，调用方要记 N 套
`WithXxx`，选项模式的好处会被抵消掉。

### 代价

- 选项是非强制的：忘写 `WithClock` 不会报错，只是用了默认值；
- 选项多了会变成"隐式的全局配置"，需要通过文档/命名约束范围。

### 什么时候别用

依赖不超过 3 个、且都很稳定时，位置参数更直观。**"必须有"的依赖（仓储、缓存）就不要做成选项**——
那会让人以为可以不传，运行时才 nil panic。本项目里 `WithXxx` 只用于"有合理默认值"的东西。

### 面试怎么讲

> "选项模式我只用在一件事上：有合理默认值的可选配置（时钟、TTL、召回条数）。
> 必须传的依赖仍然是位置参数——不然调用方会以为能省略，最后在运行时 nil panic。
> 另外测试里注入固定时钟之后，所有关于'今天'的断言都不用 sleep 或 mock 时间包。"

---

## 五、装饰器（HTTP 中间件）

**位置**：`internal/interfaces/http/middleware.go`

### 问题

JWT 鉴权如果写在每个 handler 里：5 个接口 5 份重复代码，加一个接口就漏一个（越权漏洞的常见来源）。

### 做法

```go
func JWTAuth(auth *service.AuthService) gin.HandlerFunc {
    return func(c *gin.Context) {
        // 解析 Bearer → 校验 → 写进 ctx
        c.Set(accountIDKey, accountID)
        c.Next()
    }
}
```

路由分组一次挂上：

```go
authed := engine.Group("/api/v1", JWTAuth(auth))
authed.POST("/ads", handler.CreateAd)
// ...
```

配套细节：`accountIDKey` 用常量；`accountID(c)` 封装取值；解析失败统一 401。

### 代价

- 中间件顺序有隐含语义（Recovery 必须最外层、CORS 要在鉴权前处理 OPTIONS）；
- 通过 `c.Set/Get` 传值绕过了编译期类型检查（取错了只会拿到 0）。

### 什么时候别用

只有 1~2 个接口需要鉴权时，直接调一次 `auth.ParseToken` 更清晰。
中间件的收益来自"多处复用 + 顺序统一"。

### 面试怎么讲

> "鉴权是横切关注点，用中间件只写一次。但要注意两点：Recovery 要最外层，
> 以及 `c.Set/Get` 传值没有编译期检查——所以我把 key 做成常量，取值包一层函数，
> 取不到就返回 0，让上层逻辑自然拒绝。"

---

## 六、适配器：HTTP 与 gRPC 双入口

**位置**：`internal/interfaces/grpc/server.go`、`api/proto/adx/v1/delivery.proto`

### 问题

同一套投放逻辑要给两类调用方：

- 广告主后台 → HTTP（人调试方便、能直接 curl）；
- 媒体流量入口 → gRPC（机器调用、QPS 高、强类型契约、二进制更省带宽）。

如果两个入口各写一份业务，第一个 bug 就是"gRPC 忘了校验维度、HTTP 校验了"。

### 做法

gRPC server 只做翻译，**零业务判断**：

```go
func (s *Server) SelectAd(ctx context.Context, req *adxv1.SelectAdRequest) (*adxv1.SelectAdResponse, error) {
    result, err := s.delivery.Select(ctx, service.Request{UserID: req.GetUserId(), City: req.GetCity(), ...})
    if errors.Is(err, service.ErrNoAdFill) {
        return &adxv1.SelectAdResponse{Filled: false, Skipped: toSkipped(result.Skipped)}, nil
    }
    ...
}
```

两个值得讲的取舍：

1. **"没有广告可投"不用 error 表达**，而是 `filled=false`。
   空结果是正常业务结果；用 error 会让调用方把"今天没人出价"当成故障去告警，污染错误率指标。
2. **proto 里带 `map<string,int32> skipped`**，把过滤原因一起返回——gRPC 调用方也能回答"为什么没投出去"。

### 代价

- proto 变更要考虑兼容性（字段编号不能复用、`buf breaking` 可以拦住）；
- 多一套代码生成工具链（本项目用 **buf**，因为它自带编译器，不用额外装 protoc）。

### 什么时候别用

只有内部 HTTP 调用、没有强类型契约需求时，别引 gRPC——它带来的
"schema + 代码生成 + 兼容性管理"是一整套成本。

### 面试怎么讲

> "gRPC 在我这里不是'为了用而用'：媒体侧的流量入口是机器调用，需要强类型契约和高吞吐，
> 后台是人在调，需要能 curl。所以两个入口、一套 service。gRPC server 里我一行业务都不写，
> 它只把 pb 翻译成 service 入参——这样一来两个入口的行为就不可能不一致。"

---

## 七、组合根 / 手动依赖注入

**位置**：`cmd/server/main.go` 的 `build()`、`cmd/worker/main.go`

### 问题

用包级全局变量（`var db *gorm.DB`、`var redisClient *redis.Client`）最省事，但：

- 测试无法并行（全局状态互相污染）；
- 依赖关系藏在各处，改一个实现要全局搜索；
- 初始化顺序变成隐式约定。

### 做法

所有依赖在 `build()` 里显式连线，返回一个 `app` 结构体：

```go
func build(ctx context.Context, cfg *config.Config, memMode bool) (*app, error) {
    // 仓储 → 缓存 → 服务 → 入口
    auth := service.NewAuthService(accounts, cfg.JWTSecret, service.WithTokenTTL(cfg.JWTTTL))
    delivery := service.NewDeliveryService(ads, chain, spender, clicks, publisher, ...)
    handler := httpapi.NewHandler(auth, adService, delivery, report)
    return &app{router: httpapi.NewRouter(handler, auth), delivery: delivery, closers: closers}, nil
}
```

配套：`closers` 记录所有需要释放的资源，`close()` 反序释放（后创建的先关）。

### 代价

- 依赖多了 `build()` 会变长（这是"显式"的代价，但比隐式好）；
- 没有框架的自动装配，新增依赖要手改一处。

### 什么时候别用

依赖图很深（几十个服务、多层嵌套）时，手写装配确实累，那时可以考虑 wire 这类**代码生成**方案
（注意：是生成代码，不是运行期反射容器）。本项目规模远没到。

### 面试怎么讲

> "我不用 DI 框架，因为依赖图是显式的、规模可控——读 `main.go` 的 build() 就知道服务依赖什么。
> 加框架会多一层间接，而且运行期反射的容器一旦出问题，排查成本比手写高得多。"

---

## 八、架构决策记录（ADR 精简版）

| 决策 | 备选 | 选择理由 |
| --- | --- | --- |
| 三层（handler/service/repository）+ model | 四层（domain/application/infra/interfaces） | 业务复杂度只够三层；四层在 3,000 行项目里是纯开销。**分层深度应该匹配复杂度** |
| service 里声明端口（Redis/Kafka） | infra 里定义接口、service 引用 | 依赖倒置：让业务决定"需要什么能力"，而不是被基础设施的形状牵着走 |
| HTTP + gRPC 双入口 | 只做 HTTP | 媒体侧是机器调用，需要强类型契约；且双入口能证明"业务与协议解耦" |
| 金额全部用 `int64` 分 | `float64` 元 | 浮点累加会产生对账误差；金额用整数是行业惯例 |
| 点击凭证带价格与预算上限 | 点击时回查数据库 | 点击在延迟关键路径上，少一次 DB 往返更值；代价是 30 分钟内改价对已签发凭证不生效 |
| 替身只进测试（`internal/testkit`） | 生产路径里放内存实现（原 `-mem` 演示档位） | 生产只有真实现，两套语义的维护成本不用背；测试仍然离线跑 |
| 事件主键用 `type-random` | 自增 ID | 幂等来自主键冲突；随机 ID 让 Kafka 重复投递天然被去重 |
| 空结果用 `filled=false` | 返回 error | 正常业务结果不应污染错误率指标 |
| 配置只走环境变量 | yaml 文件 | 12-factor，Docker/K8s 直接用；启动期校验替代"配置文件写错静默生效" |

---

## 九、可维护性：10 个具体做法（每条都能指到文件）

1. **错误是具名的**：`application/errors.go` 定义 `ErrNoAdFill`/`ErrForbidden`…，HTTP 层在
   `respondError` 里**统一映射**状态码。好处是加错误只改一处，且不会"同一错误在两个接口返回不同码"。
2. **口径只实现一次**：CTR/CPC 在 `service.Report` 里算好再返回，绝不让调用方各自除。
3. **热路径注释写"为什么"**：例如 `cpmPricing.ImpressionPrice` 注明"整数除法向下取整，
   宁可少收不多收"。
4. **校验收口在 service**：网页端与 gRPC 都调 `AdService.Create`，不可能各校验一套。
5. **默认安全**：新建广告是 `draft` 而不是 `running`；JWT 显式限定 HS256；
   登录失败不区分"用户不存在/密码错"。
6. **失败不影响主链路**：事件发不出去不阻断投放（`_ = s.publisher.Publish(...)`），
   但要注释说明"生产应加本地补偿"。
7. **失败不影响主链路**：事件发布失败只记日志、不阻断投放；消费端靠主键幂等，重复投递不重复计数。
8. **测试测语义不测行数**：测"CPC 点击才收费"，不测"这行被执行过"。
9. **内存实现与生产实现语义对齐**：唯一键冲突、原子加款、事件幂等，逐条对应。
10. **诚实标注没做的**：README 末尾列了"没做模型/余额/多坑位/指标"，避免把项目讲得比实际大。

---

## 十、建议的读代码顺序（40 分钟）

| 顺序 | 文件 | 看什么 |
| --- | --- | --- |
| 1 | `internal/domain/model.go` | 实体 + 不变量（`CanServe`/`MatchesCity`） |
| 2 | `internal/application/pricing/pricing.go` | 策略 + 工厂，三个方法的配套关系 |
| 3 | `internal/application/delivery/filter.go` | 责任链、顺序即成本顺序 |
| 4 | `internal/application/delivery/delivery.go` | 主链路：召回→过滤→排序→扣费→凭证→事件 |
| 5 | `internal/domain/ad/repository.go` | 端口定义（注意接口刻意很小） |
| 6 | `internal/infra/cache/cache.go` | 预算 Lua 脚本（为什么必须原子） |
| 7 | `internal/infra/mq/mq.go` | acks=all、手动提交、失败重试 |
| 8 | `internal/interfaces/grpc/server.go` | 适配器：零业务判断 |
| 9 | `cmd/server/main.go` | 组合根：依赖怎么被装配起来 |
| 10 | `internal/application/service_test.go` | 测的都是语义 |

---

## 十一、为什么不用 Option 装载基础设施

一个常见疑问：既然有选项模式，为什么不用 `NewDeliveryService(WithRedis(rdb))` 来"装"依赖，
而是让组合根显式传入？

**因为两者不在同一层**：谁装配哪套实现是**启动时**的决策（配置 + 组合根），
Option 是**构造时**的可选参数。把必要的依赖做成 Option，会掉进三个坑：

1. **可选 = 可以忘。** `WithRedis(rdb)` 忘了传就编译通过，然后在第一个投放请求里 nil panic——
   错误从"启动即失败"变成"运行时偶发"。
2. **依赖图被藏起来。** 现在读 `cmd/server/main.go` 的 `build()`：八个字段一眼看清投放依赖什么。
   改成 Option 后，要在五个构造调用处拼半天才能还原依赖图。
3. **分支会渗进 service。** 一旦支持"要么 Redis 要么别的东西"，service 里迟早出现
   `if s.cache != nil`——**业务代码开始认识基础设施**，依赖倒置就白做了。

| | 显式装配（组合根） | `WithRedis`（Option 注入） |
| --- | --- | --- |
| 决策位置 | 启动时一处 | 散落在每个构造调用处 |
| 编译期保证 | 少传参数编译不过 | 忘传 → 运行期 nil panic |
| 谁认识基础设施 | 只有 `cmd/` | service 的构造签名里出现 Redis 类型 |
| 对测试的收益 | 无（测试本来就直传替身） | 无 |

### 判断规则（一条就够）

> **"这个参数忘了会怎样？"** 忘了还能安全运行 → 做成 Option（时钟、TTL、召回条数）；
> 忘了会 panic 或行为错 → 必须是位置参数（仓储、缓存、发布者）。

`application/options.go` 里只有五类选项，全是"有默认值、忘了也没事"的：
`WithClock`、`WithTokenTTL`、`WithClickTTL`、`WithRecallLimit`、`WithFreqLimit`。
而 `NewDeliveryService(ads, chain, spender, clicks, publisher)` 五个依赖全是位置参数——
**故意让它写不出"少传一个"的代码**。

### 中间件为什么更不能做成 Option

`Use()` 的顺序有语义：`Recovery` 必须最外层（否则 panic 没人接）、CORS 要在鉴权前处理 preflight。
而 Option 是"集合"语义，天然无序——用它装中间件，等于把顺序交给不确定的遍历。

要"按环境开关中间件"，正确形态是**显式组合 + 配置结构体**：

```go
type RouterOptions struct {
    LogRequests bool
    CORSOrigins []string
    EnablePprof bool // 只在开发环境
}

func NewRouter(h *Handler, auth *service.AuthService, opts RouterOptions) *gin.Engine {
    engine := gin.New()
    engine.Use(gin.Recovery())                  // 永远最外层
    if opts.LogRequests { engine.Use(RequestLog()) }
    if len(opts.CORSOrigins) > 0 { engine.Use(CORS(opts.CORSOrigins)) }
    // ...路由与分组
}
```

### 现在的装配长这样

```go
// deps 是装配结果：一组能力，由组合根一次装好。
type deps struct {
    accounts repository.AccountRepository
    ads      repository.AdRepository
    events   repository.EventRepository
    budget   service.BudgetStore
    spender  service.BudgetSpender
    clicks   service.ClickStore
    limiter  service.FrequencyLimiter
    publisher mq.Publisher
    closers  []func() error
}

func productionDeps(ctx context.Context, cfg *config.Config) (*deps, error) { /* MySQL+Redis+Kafka */ }

func build(ctx context.Context, cfg *config.Config) (*app, error) {
    d, err := productionDeps(ctx, cfg)      // 只有一套实现，就不做"工厂"这种空抽象
    if err != nil { return nil, err }
    ...
}
```

> 曾经有一个 `-mem` 演示档位（内存实现 + `APP_PROFILE=demo`），后来删掉了：
> 生产只有真实现，替身只该出现在测试里。想再加第二种装配时，`productionDeps`
> 的签名就是模板——但**先问"真的会用到第二种吗"**，多一套实现就多一份语义维护成本
> （Redis 那条 Lua 到现在都没有自动化覆盖，就是这个代价的具体例子）。

---

## 十二、目录怎么组织：按层 还是 按聚合；model 和表要不要分离

这一节回答两个经常混在一起的问题。它们看起来都是"目录长得不一样"，其实是两件事：

1. **按层组织（layer-first）还是按聚合组织（feature-first）**——文件放在哪；
2. **领域模型和持久化模型要不要分开（PO/DO 分离）**——一个结构体承担几件事。

GCFeed 用的是"按聚合 + PO 分离"（`domain/xxx` + `infra/persistence/xxx/gorm.go`），
本项目用的是"按层 + 复用同一结构体"。**两者都不是错的，判据是规模和变化频率。**

### 12.1 按层 vs 按聚合

| | 按层（本项目） | 按聚合（GCFeed） |
| --- | --- | --- |
| 目录形态 | `model/ service/ repository/ httpapi/` | `domain/feed/ application/feed/ infra/persistence/feed/` |
| 找一个功能 | 跨 3~4 个目录 | 一个目录里全看完 |
| 看依赖方向 | 一眼看清（层就是约束） | 要靠约定/工具约束，容易跨聚合乱调 |
| 新增一个聚合 | 在每层各加一个文件 | 新建一个目录，老代码不动 |
| 什么时候更好 | 聚合少（≤5）、单聚合逻辑不厚 | 聚合多、每块能独立演进/上线/分团队 |

具体判据：

- **聚合数 ≤ 5 且单聚合逻辑 < 300 行** → 按层。本项目 3 个聚合、生产代码 2.9k 行，按层更省心。
- **出现"某个聚合要独立存储/独立部署/独立负责人"** → 把它拆成一个目录（按聚合）。
- **单个文件超过 ~300 行，或出现两组互不相关的函数** → 拆文件。这时拆的依据是**概念**（一个聚合、一个用例），不是行数本身。

本项目做的事：`application/` 早就按用例拆好了（`pricing/filter/delivery/auth/ad/report`），
`domain/` 和 `mysqldb/` 原先按层各堆成一个文件，现在也切成一个聚合一个文件：

```
internal/domain/                internal/infra/persistence/
  doc.go     包说明              mysql.go   连接池 + AutoMigrate + 错误翻译
  account.go Account             account.go Accounts
  ad.go      Ad + ClickToken     ad.go      Ads
  event.go   Event               event.go   Events
```

**为什么 `repository.go`（三个接口）还是一个文件**：三个接口加起来 68 行，而且它们表达的是
**同一个概念**——"这一层对外提供什么端口"。按聚合拆成三个文件反而让人误以为它们是三件独立的事。
**文件该按概念拆，不是按数量拆。**

### 12.2 model 和表结构要不要分离（PO/DO）

本项目把 `gorm:"..."` 标签直接打在领域结构体上。这不等同于"领域依赖基础设施"：

```go
// internal/domain/ad/entity.go —— 注意 import 里没有 gorm
import ("strings"; "time")

type Ad struct {
    BidFen int64 `gorm:"not null"`   // 标签是惰性字符串，编译期零依赖
}
```

真正耦合的是**字段布局 ↔ 表结构**这一层语义：加一列就要动领域结构体，改名要同时改两边。
PO 分离（`domain.Ad` + `persistence.adRecord` + 转换函数）换取的是：两边可以独立演进。

| | 复用同一结构体（本项目） | PO/DO 分离（GCFeed） |
| --- | --- | --- |
| 代码量 | 一份 | 两份 + 转换函数（约 1.6~2 倍） |
| 出错点 | 少 | **转换漏字段**是最常见的 bug（而且编译不过不了，只能靠测试） |
| schema 演进 | 动领域结构体 | 只动 persistence |
| 多存储（MySQL + ES/ClickHouse） | 别扭 | 天然支持 |
| schema 不由你控制（遗留库/共享库） | 很别扭 | 必须 |
| 事务/批量写 | 简单 | 转换要发生在事务内，容易写重 |
| 测试 | 不需要构造两套对象 | 断言前要先把 PO 转回 DO |

**什么时候必须分离**（满足任一条就分离，只分离那个聚合）：

- 这张表的 schema 不由你的服务拥有（遗留系统、共享库、DBA 接管）；
- 同一实体落多个存储（MySQL 明细 + ClickHouse/ES 分析）；
- 表里存在**不该进领域**的字段（脱敏列、内部标记、兼容老版本的冗余列）；
- 需要分库分表，路由键 / 逻辑删除 / 版本号这些是存储关注点；
- 领域模型要长行为（聚合根、值对象），而表结构要保持扁平。

**什么时候不要分离**：表是你自己的、字段和领域概念一一对应、只有一种存储。
此时 PO 分离的那份转换代码**没有任何人受益**，只多了"漏映射一个字段"的风险。

> **本项目的最终选择**：分离了。原因不是"为了像 DDD"，而是 `Cities` 这个字段：
> 领域要 `[]string`（能直接做集合判断），库要 `varchar` 逗号串（单一列、可索引）。
> 只要存在这种"存储表示 ≠ 领域类型"的字段，就必须有个地方做转换；
> PO + 转换函数把它收在一处，比散在各查询里更好。见第十四节。

### 12.3 本项目里真实存在的一个"味道"

按上面的标准自查，`domain.Ad` 其实同时承担了三件事：

1. **领域实体**（`CanServe()` / `MatchesCity()` 是不变量）；
2. **表结构**（`gorm` 标签、`Cities` 用逗号拼接的存储表示）；
3. **接口出参**（HTTP handler 从它身上手搓 `gin.H`，字段名再抄一遍）。

第 2、3 条是真实的耦合，也是"如果哪天要重构，先动哪里"的答案：

- ~~`Cities string` 泄漏到 service~~ → **已收敛**：`[]string` 进、`NormalizeCities` 出，
  逗号串只出现在 `NewAd`/`MatchesCity` 内部；service 不再知道分隔符。
  还可以再进一步用自定义 `Scanner/Valuer`，让字段类型本身也变成 `[]string`（当前没做，收益不大）。
- ~~HTTP 出参从实体字段名字推~~ → **已修**：`adResponse`/`selectResponse` 等类型化 DTO（见第十三节）。

这两条都属于**几十行的局部改进**，比全量 PO 划算得多；等到 `Event` 表长出审计列/分区键时，
再只给 `Event` 做 PO 分离（**selective separation**）。

### 12.4 面试怎么讲

> "目录结构我是按规模选的：聚合少、代码 2.7k 行，按层组织能一眼看清依赖方向；
> 文件按**聚合**切，但接口留在一个文件里，因为那三个接口是同一个概念。
> model 和表结构我没有分离——gorm 标签是惰性字符串，编译期没有依赖，真正耦合的只是字段布局；
> 对三张我自己拥有的表，PO 分离只会多一份漏映射的风险。
> 如果 schema 不由我控制，或者要落第二个存储，我会只给那个聚合做分离。"

---

## 十三、handler 怎么拆、DTO 要不要独立

两个问题要分开回答，因为它们的判据不一样。

### 13.1 按什么拆文件

结论：**按资源（概念）拆**，不是按 HTTP 方法、也不是按"是否需要登录"。

```
internal/interfaces/http/        ← 按资源分包（一个 API 一个目录）
  account/    dto.go(契约) + handler.go(端点 + New)
  ad/         dto.go + handler.go
  delivery/   dto.go + handler.go
  report/     dto.go + handler.go
  respond/    ErrorBody + BadRequest/Failure/PathID（错误映射只写一遍）
  router/     router.go(装配) + contract_test.go(断言 JSON 键集合)

internal/infra/middleware/       ← 横切关注点（不在接口层里）
  middleware.go   RequestLog / CORS / Auth / AccountID
  middleware_test.go
```

为什么不是其他拆法：

| 拆法 | 问题 |
| --- | --- |
| 按 HTTP 方法（get.go/post.go） | 一个资源的读写被拆开，改接口要开两个文件，且没有任何概念边界 |
| 按"是否需登录" | 这是**部署/安全**属性，已经在 `router.go` 的分组里表达；再拿来切文件会导致同一资源被拆两半 |
| 全塞一个 handlers.go | 300+ 行、4 个概念，找 `Select` 要滚屏；模块化程度和 service 层不匹配 |
| 拆成 `httpapi/ad/`、`httpapi/report/` 子包 | 只有 3~4 个 handler 时是噪音：import 变多、公共小工具（`pathID`/`respondError`）要再提一层 |

判据：**一个文件里是否只讲一件事**。超过 ~200 行、或出现两组互不相关的 handler，就按资源拆。

### 13.2 DTO 要不要单独放

分两半看：

**数据定义与执行分离：同一包内分文件，不建子包。**
`dto.go` 只放结构（请求 + 响应），`handler_*.go` 只放流程。
这样"这个服务对外长什么样"和"某个端点做了什么"可以分别读，而且两者**改动频率不同**：
改契约要同步前端/文档/契约测试，改逻辑不用。

为什么是"分文件"而不是"分 `dto/` 子包"：子包会引入 import 环的风险
（`dto` 想引用 handler 里的枚举时）、并且让 `httpapi` 这个名字失去意义。
同包分文件拿到了分离的好处，没有付出包的代价。

**响应：必须有类型，不能手搓 `gin.H`。** 这是本项目真实修掉的一个问题。

```go
// 改之前：map[string]any，字段名是字符串，拼错了编译器不管
c.JSON(200, gin.H{"filled": true, "ad_id": result.AdID, "charge_fen": result.ChargeFen})

// 改之后：类型化 DTO，字段名只写一遍
type selectResponse struct {
    Filled    bool   `json:"filled"`
    AdID      int64  `json:"ad_id"`
    ChargeFen int64  `json:"charge_fen"`
    ...
}
c.JSON(http.StatusOK, selectResponse{...})
```

类型化之后多出来的四个能力：

1. **编译期检查**：`gin.H` 拼错键名只能在联调时发现；
2. **可搜索**：改字段能定位到所有使用点（map 的键搜不准）；
3. **可测契约**：`handler_contract_test.go` 直接断言 JSON 键集合——
   这是"重构不破坏接口"的唯一低成本护栏（冒烟能测但要起完整栈）；
4. **和 model 解耦**：显式列出参字段，改列名/加内部字段不会意外改接口。

**只有被多个 handler 共用的类型才上提**（`errorResponse`），否则就近放。
判断依据是"谁在用"，不是"它属于哪一层"。

### 13.3 一个容易踩的细节：不要给数字加 omitempty

```go
// 反例
ChargeFen int64 `json:"charge_fen,omitempty"`   // CPC 曝光 charge=0，会被整字段吞掉
```

`0` 在业务里有意义时（曝光不收费、消耗为 0），`omitempty` 会把字段删掉，
调用方看到的是"没有这个字段"，而不是"值是 0"。正确做法是**形状不同的响应用两个类型**：

```go
type selectResponse   struct{ Filled bool; ...所有字段 }   // 投出去了
type noFillResponse   struct{ Filled bool; Skipped map[string]int }  // 没投出去
```

### 13.4 中间件放哪一层：infra，不在 httpapi

```go
// internal/infra/middleware/middleware.go
type TokenParser interface {                      // ← 端口，只声明"我需要什么"
	ParseToken(token string) (int64, error)
}
func Auth(parser TokenParser) gin.HandlerFunc     // 装饰器
func AccountID(c *gin.Context) int64              // 供 handler 读取当前账户
```

判断依据：中间件**不是业务接口的一部分**，而是"替所有请求做同一件事"的传输层基础设施，
和 Redis 客户端、数据库连接同类。放在 `httpapi` 里的代价是：读 handler 时被 Recovery/CORS/日志淹没，
而且 `httpapi` 这个名字不再等于"业务端点"。

**代价要说清楚**：`infra` 因此认识了 gin。这在本项目可接受（infra 本来就是 gorm/redis/kafka
这些具体技术的落点）；如果要支持第二种传输协议，把 gin 相关的部分再拆到 `infra/httpmw`。

**关键细节：不要让 infra 依赖 service。** 最直接的写法是
`func Auth(auth *service.AuthService)`，但那样 `infra → service` 就成了**反向依赖**，
依赖倒置白做。正确做法是上面那个 `TokenParser` 端口：`service.AuthService` 天然满足它，
路由装配时直接传进去，而 infra 谁都不认识。

**附带收益**：中间件测试不再需要 JWT 密钥和 service——

```go
engine := gin.New()
engine.GET("/me", middleware.Auth(fakeParser{accountID: 42}), ...)
```

三条分支（缺 header / 非 Bearer / 解析失败）各 5 行测完。

### 13.5 按资源分包：一个 API 一个目录

这是对照 `message-demo` 后对齐的做法：`account / ad / delivery / report` 各一个包，
包内 `dto.go`（契约）+ `handler.go`（执行），`respond` 放共用的错误映射，`router` 负责装配。

**收益**：

1. **改一个接口只开一个目录**（改动局部性）。原来 4 个资源挤在 `httpapi/` 里，
   加一个"广告审核"端点要在 3 个文件间判断该往哪写。
2. **依赖面收窄**：`account.Handler` 只持有 `*application.AuthService`，
   而不是一个握着 4 个 service 的上帝对象——看不见的依赖就没法被误用。
3. **公共逻辑被迫显式**：错误映射、`PathID` 提到 `respond` 包。
   一旦要复制粘贴它们，编译器/评审都会立刻发现。

**代价**：

1. 多 3 个 import 和 3 个包；跨资源的公共逻辑必须"争取"才留在公共包（这是好事，但要有人管）。
2. "一眼看完 API 契约"变成"看 4 个 dto.go + router"——可以用契约测试补回来
   （`router/contract_test.go` 断言每个响应的键集合）。
3. 路由表从"每个 handler 自带一组"变成集中在 `router.New`：好处是**路由即文档**，
   坏处是新增端点要改两处（handler + 路由）。

**判据**：资源数 ≥ 3 且每个资源有 ≥ 2 个端点时，分包开始回本；
只有 1~2 个资源、端点零散时，单包多文件更省心。

### 13.6 什么时候该更进一步

- handler 数量 > 10 或需要对外发布 OpenAPI → 引入 `internal/interfaces/http/dto` 包 + 生成文档；
- 同一资源同时有 v1/v2 两套响应 → 按版本建子包（`httpapi/v1`、`httpapi/v2`）；
- handler 开始出现业务判断（if 判状态、算钱）→ 不是拆文件的事，是**该把它挪回 service**。

### 13.7 面试怎么讲

> "handler 我按资源拆，因为那是概念边界；请求 DTO 跟 handler 放一起，只有跨 handler
> 共用的错误体才单独提。响应全部用类型化 struct 而不是 gin.H——这样字段名只写一遍、
> 能被搜索、能写契约测试断言 JSON 键集合。数字字段不加 omitempty，
> 因为 0 在计费里是有意义的值，'没投出去'我另建了一个响应类型。"

### 12.5 实体要有构造函数（借鉴 message-demo 最值钱的一点）

对照 `message-demo` 时最值得抄的不是目录名，而是它把**不变量放在实体里**：

```go
// message-demo：构造即合法，读路径用 RestoreMessage 跳过校验
func NewMessage(content, idempotencyKey string) (*Message, error)
func RestoreMessage(id int64, content string, ...) *Message

// 本项目改前：校验在 service，实体是纯数据袋
func (s *AdService) Create(ctx, input) (*model.Ad, error) {
    title := strings.TrimSpace(input.Title)
    if title == "" || len([]rune(title)) > 128 { ... }   // 规则在这里
    ...
    ad := &model.Ad{...}                                  // 构造时不设防
}
```

改后：

```go
// model：规则跟着数据走，任何入口都绕不过去
func NewAd(advertiserID int64, title, landingURL string, bidType BidType,
           bidFen, dailyBudgetFen int64, cities []string) (*Ad, error)

// service：只剩编排
func (s *AdService) Create(ctx context.Context, input CreateAdInput) (*model.Ad, error) {
    ad, err := model.NewAd(...)                 // 非法就构造不出来
    if err != nil { return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err) }
    if _, err := NewPricing(ad.BidType); err != nil { return nil, err }  // 工厂管"支持哪些方式"
    ad.CreatedAt = s.now()
    return ad, s.ads.Create(ctx, ad)
}
```

三个收益：

1. **入口无关**：以后加 gRPC 的 CreateAd、加后台脚本、加 CSV 导入，都不可能"忘了校验"。
2. **测试下沉**：`internal/domain/ad_test.go` 不用构造 service 就能测 6 种非法输入（新增 3 个测试）。
3. **职责边界更准**：字段不变量归实体（`ErrInvalidAd`），"计费方式是否受支持"归工厂——
   两件事分给两个最清楚它的人，而不是都堆在 service 里。

注意这里**没有**把"哪种 bidType 合法"搬进 model：那会跟 `NewPricing` 的 switch 形成第二处白名单
（正是第 2 节说过的坑）。实体只判断"出价必须 > 0"这种自己知道的事。

### 12.6 对照 message-demo：有两处我不打算抄

message-demo 的目录确实清楚（`domain / application / infra / interfaces` + 每层一个子包），
但它有两处代价，本项目刻意反着做：

**① application 层 import 了 ORM 和驱动**：

```go
// message-demo/internal/application/message/cursor.go
import "gorm.io/gorm"
import "github.com/go-sql-driver/mysql"
...
func isDuplicateKeyError(err error) bool {
    return errors.Is(err, gorm.ErrDuplicatedKey) || mysqlErr.Number == 1062
}
```

应用层为了判断"唯一键冲突"直接认识 GORM 和 MySQL 错误码——**分层被这一行漏穿了**。
本项目的做法是在仓储实现里翻译成领域错误（`mysqldb.translate` → `repository.ErrDuplicate`），
application 只判 `errors.Is(err, repository.ErrDuplicate)`。差别是：换驱动不用改业务代码。

**② 组合根放在 interfaces 层（`router.Register`）**：

```go
// message-demo/internal/interfaces/http/router/router.go
func Register(g *gin.Engine, cfg *infraconfig.Config, db *sql.DB) error {
    ...  // 建 GORM、Redis、RabbitMQ、Service、Handler
}
```

代价是：interfaces 层认识所有 infra 实现，组合根被埋在日常路由文件里，
想给 handler 写测试要么起 GORM/Redis，要么绕开它自己拼。

本项目把装配留在 `cmd/server/main.go`（`productionDeps` + `build`）：
**入口包是唯一认识"所有实现"的地方**，handler 测试直接用 `internal/testkit` 拼，
不需要数据库。这不是谁更"高级"，是"组合根应该在最外层"这条原则。

> 顺带一提：message-demo 用 `configs/config.yaml` + 固定相对路径，
> 容器里必须挂载配置文件；本项目用环境变量（12-factor），compose 直接给 `environment`。

---

## 十四、三种数据形态：entity / model / DTO

这是本项目结构上最值得讲的一点，也是对照 `message-demo` 后对齐的部分。

| 形态 | 文件 | 只认识 | 绝不认识 |
| --- | --- | --- | --- |
| **entity**（领域实体） | `internal/domain/ad/entity.go` | 业务不变量：`NewAd` 校验、`CanServe`、`MatchesCity` | gorm 标签、列宽、JSON、gin |
| **model / PO**（持久化模型） | `internal/infra/persistence/ad/model.go` | 表名、列宽、索引、可空、**存储表示** | 业务规则、JSON |
| **DTO**（接口契约） | `internal/interfaces/http/dto.go` | JSON 字段名与形状 | 表结构、领域规则 |

### 14.1 一个字段看清三种形态：`Cities`

```go
// entity：领域只认识切片，直接做集合判断
type Ad struct { ...; Cities []string; ... }
func (a *Ad) MatchesCity(city string) bool { for _, c := range a.Cities { ... } }

// model：库里是单列 varchar，逗号串，可索引、不需要 JSON 列
type AdModel struct { ...; Cities string `gorm:"column:cities;size:512;not null"` }
func adToModel(ad *domain.Ad) *AdModel  { Cities: strings.Join(ad.Cities, ",") }
func adFromModel(m *AdModel) *domain.Ad { Cities: splitCities(m.Cities) }

// DTO：接口上就是数组，前端不用 split
type adResponse struct { ...; Cities []string `json:"cities"` }
```

实测三种形态同时成立：

```console
# 库里的字节：逗号串
$ select hex(cities) from ads order by id desc limit 1;
E6B58BE8AF952D706F5F636865636B      -- "测试-po_check"

# 接口返回：去重后的数组
$ curl -X POST /api/v1/ads -d '{"cities":["上海","北京","上海"], ...}'
{"cities": ["上海", "北京"], ...}

# 领域里：[]string，MatchesCity 直接遍历
```

**为什么值得为这一个字段引入 PO**：如果没有 PO，`Cities` 只能是 `string`，
于是 `MatchesCity` 得自己 `strings.Split`，service 也得知道分隔符——
"怎么存"就漏进了业务层。转换函数是唯一发生"形态变化"的地方，
漏字段时也只会在这一处暴露。

反过来也要说清代价：`Account` 和 `Event` 没有这种字段差异，
它们的 PO 就是**纯复制**（17 行结构 + 两个转换函数）。这是为了"三种形态一致"付的税。
如果项目里只有一个聚合需要 PO，我只会给那一个做分离（selective separation）。

### 14.2 目录与依赖方向

```
cmd/server, cmd/worker           组合根：认识所有实现，负责装配
        │
internal/interfaces/{http,grpc}  协议适配：DTO + handler/router，零业务
        │
internal/application             用例编排：策略/责任链/投放链路，只认识 domain 接口
        │
internal/domain                  实体 + 不变量 + 仓储接口（零内部依赖）
        ▲
internal/infra/{persistence,cache,mq,middleware,config}   实现 domain 的接口
```

三条可以照着检查的规则：

1. **domain 不 import 任何内部包**（`go list -deps` 可验证）——它是所有层的公共词汇。
2. **application 不 import infra**——它只吃 domain 的接口；Redis/Kafka/GORM 的名字不该出现在这里。
3. **interfaces 不 import infra 的实现**（除了 middleware 这种传输层基础设施）——
   handler 里出现 `gorm.DB` 就是接错了。

### 14.3 这套结构在什么规模下才划算

- **值得**：一个聚合有 ≥2 种表示（存储 ≠ 领域）、有多个入口（HTTP + gRPC + 消费者）、
  或 schema 不由你控制。此时转换点集中，改一处不动另一处。
- **不值得**：单入口 + 单存储 + 实体与表一一对应的小工具。那时 PO 只是多一份要维护的复制，
  DTO 也可以退化成直接序列化实体（但**即便那样，响应仍应该是具名类型**，理由见第十三节）。

### 14.4 面试怎么讲

> "我按 entity / model / DTO 分三种数据形态：实体只带业务不变量，PO 带表结构和存储表示，
> DTO 带 JSON 契约。举个具体例子——地域定向在领域里是 `[]string`、库里是逗号串的单列、
> 接口上是 JSON 数组，三处差异全由两个转换函数收口。这样改表不会改业务，改接口不会改表。
> 代价是每个仓储多一层转换；所以我只对有真实差异的聚合这样做，Account 那两张表其实是纯复制，
> 属于为了形态一致付的税。"

---

## 十五、四层都按同一套切片切：收益、代价、和两个坑

前面几节分别讲了按层、按聚合、按资源。最后落到实际形态：**四层用同一组业务切片**，
所以"广告"这个概念在四个目录里都叫 `ad`：

```
domain/ad/            entity.go  errors.go  repository.go
application/ad/       service.go
infra/persistence/ad/ model.go   gorm.go
interfaces/http/ad/   dto.go     handler.go
```

找一条链路的代码是**线性**的：`domain/ad → application/ad → persistence/ad → http/ad`。
这是 message-demo 的组织方式，也是本项目最终采用的。

### 15.1 切片的划分不是"一个聚合一刀"

三层能对齐，但**切片的最小单位不同**：

| 层 | 切分依据 | 例子 |
| --- | --- | --- |
| domain | 聚合 | account / ad / event |
| infra/persistence | 聚合（表） | account / ad / event |
| interfaces/http | 资源（API） | account / ad / delivery / report |
| application | **能力（用例）** | account / ad / delivery / pricing / report |

`delivery` 不是聚合，它是跨聚合的用例（读广告、扣预算、写事件、发票据）；
`pricing` 更不是聚合，而是被 `ad`（校验计费方式）和 `delivery`（算 eCPM）共用的**策略**。
把它们硬塞进 `ad` 或 `event` 会让依赖变乱，所以 application 按能力切，其余层按聚合切。

### 15.2 拆出来的两个真实坑

**坑 1：父包和子包互相 import，形成环。**

一开始我把 `AutoMigrate` 放在 `persistence.Open` 里，把 `Translate` 放在父包：
- 父包要在 Open 里迁移 → 必须 import 子包的 model；
- 子包要翻译错误 → 必须 import 父包的 Translate。

**环**。解决办法是把"建表"从隐式副作用变成显式步骤：

```go
db, err := persistence.Open(cfg.MySQLDSN)     // 只建连接池
persistenceaccount.Migrate(db)                 // 各聚合自己建表
persistencead.Migrate(db)
persistenceevent.Migrate(db)
```

顺带的好处：`Open` 不再偷偷改表结构，部署时的"迁移"成了看得见的一行。

**坑 2：同名包导致调用点被别名淹没。**

`domain/ad`、`application/ad`、`persistence/ad`、`http/ad` 四个包如果都叫 `ad`，
调用方就得写一堆别名。解决：**层内切片包统一加前缀**：

```go
import (
	appad      "adx-lite/internal/application/ad"
	domainad   "adx-lite/internal/domain/ad"
	persistencead "adx-lite/internal/infra/persistence/ad"
	"adx-lite/internal/interfaces/http/ad"    // 只有 router 用，不冲突
)
```

前缀是噪音，但它把"这是哪一层的 ad"写在了调用点上——比在 IDE 里点进去看更直接。

### 15.3 什么时候值得这样切

**值得**：

- 一个业务概念在 ≥3 层都有代码（本项目：ad / account / event 都是）；
- 团队按领域分工，或某个聚合要独立演进；
- 代码量足够大（本项目 2.9k 行、29 个包，已经开始回本）。

**不值得**：

- 总代码 < 1k 行、只有 1~2 个聚合：四层 × 4 个目录 = 16 个几乎空的目录，读起来比写完还累；
- 只有一个入口（本项目有 HTTP + gRPC + 消费者，才让"接口层"独立成立）。

### 15.4 面试怎么讲

> "我四层用同一组切片：domain/ad、application/ad、persistence/ad、http/ad，
> 找一条链路是线性的。但切片单位不一样——domain 和 persistence 按聚合切，
> application 按用例切（delivery 跨聚合、pricing 是被复用的策略），
> interfaces 按资源切。
> 拆的时候踩过一个真实的环：父包 AutoMigrate 要 import 子包 model、子包又要 import 父包
> Translate，所以我把建表提到组合根，变成显式的一步。"

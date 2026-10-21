# adx-lite · 广告投放系统（学习版）

一个**刻意做小**的广告投放后端：44 个生产代码文件、约 2,900 行，另有 25 个离线测试（含测试替身约 1,060 行）。
业务只保留三件事——**建广告、投放选广告、曝光/点击计费**——把注意力全部放在
**分层架构、设计模式、可维护性**上，同时把技术栈打齐：Gin / gRPC / GORM / MySQL / Redis / Kafka / JWT / Docker。

> 适合用来"快速掌握并写进简历"：跑起来只要一条命令，每个设计模式都能指到具体文件，
> 每个取舍都写了"为什么"和"什么时候不该这么做"。

## 跑起来

```bash
make up             # MySQL + Redis + Kafka + server + worker（+ 一个建 topic 的 init 容器）
make smoke          # 注册→登录→建广告→开启→投放→点击→报表→越权检查，12 步
```

第一次会拉镜像并构建，约 3~5 分钟；之后 `docker compose up -d` 十几秒。

**测试不需要任何中间件**：

```bash
go test ./...       # 25 个测试，约 4 秒
```

业务层只依赖接口，测试用的内存替身在 `internal/testkit`——它只被 `*_test.go` 引用，
不会编进 server/worker 二进制。这是"生产代码里没有演示用实现"的干净切法：
**替身归测试，生产只有真东西。**

# 数据中间件**不发布宿主端口**（本机可能已有 MySQL/Redis 占着常用端口），
# 应用之间走 compose 内部网络。要看数据：
docker compose exec mysql mysql -uadx -padx adx -e "select id,ad_id,type,price_fen from events limit 5;"
docker compose exec redis redis-cli --scan
```

> 完整栈跑一遍会遇到 4 个演示档位发现不了的问题（Redis 序列化、消费者拿不到分区、
> 端口冲突、冒烟的隔离与最终一致），逐个的定位过程写在
> [`docs/troubleshooting.md`](docs/troubleshooting.md) —— 这份比"能跑起来"更值得读。

## 目录与依赖方向

```
cmd/server            # 组合根：装配依赖，起 HTTP + gRPC
cmd/worker            # Kafka 消费者：事件幂等落库
api/proto             # gRPC 契约（buf 生成，见 make proto）

internal/
  domain/                     # ① 领域层：按聚合分包（零内部依赖）
    account/  entity.go + repository.go      账户与不变量
    ad/       entity.go + errors.go + repository.go   广告、计费方式、点击凭证
    event/    entity.go + repository.go      事件与聚合统计
    errors.go                 跨聚合共享：ErrNotFound / ErrDuplicate

  application/                # ② 应用层：按能力分包（只 import domain + 本层共享词汇）
    account/   service.go     注册/登录（bcrypt + JWT）
    ad/        service.go     建广告、状态流转
    delivery/  delivery.go + filter.go   投放主链路（责任链）
    pricing/   pricing.go     策略模式：CPC / CPM
    report/    service.go     按天报表
    options.go / ports.go / errors.go    层内共享：选项、端口、用例错误

  infra/                      # ③ 基础设施层：按聚合分包
    persistence/              Open + Translate；account/ ad/ event/ 各有 model.go + gorm.go
    cache/  mq/  middleware/  config/

  interfaces/                 # ④ 接口层：按资源分包
    http/    account/ ad/ delivery/ report/ respond/ router/
    grpc/    pb ⇄ application 的翻译

  testkit/                    # 内存替身（仅测试引用，不编进二进制）
```

**三种数据形态，各有各的职责**（这是这套结构的核心）：

| 形态 | 位置 | 认识什么 | 不认识什么 |
| --- | --- | --- | --- |
| **entity** | `domain/ad/entity.go` | 业务不变量（`CanServe`/`MatchesCity`） | 表结构、JSON、gin |
| **model（PO）** | `infra/persistence/ad/model.go` | 列宽/索引/表名/可空（`Cities` 存逗号串） | 业务规则 |
| **DTO** | `interfaces/http/dto.go` | JSON 契约（`cities` 是数组） | 表结构、领域规则 |

`Cities` 就是这三种形态的活样本：领域里是 `[]string`，库里是 `varchar` 逗号串，
接口里是 JSON 数组——三处差异全部由 `adToModel`/`adFromModel` 和 DTO 转换收口。

依赖方向严格单向：

```
cmd → interfaces → application → domain
                        ↑
                      infra（实现 domain 的接口）
```

`application` 不认识 MySQL、Redis、Kafka、Gin、gRPC——它只认识 domain 里的接口。
所以：**HTTP 与 gRPC 共用同一套业务逻辑**，测试不需要任何中间件。

## 业务链路（一次投放发生了什么）

```
POST /api/v1/delivery/select  {user_id, city, device}
       │
       ├─ 召回：SELECT ... WHERE status='running' ORDER BY bid_fen DESC
       ├─ 过滤（责任链）：status → city → budget(Redis GET) → frequency(Redis INCR)
       ├─ 排序（策略）：eCPM = 出价 × 预估点击率 × 1000；CPM 直接用出价
       ├─ 计费：CPM 立即扣（Redis Lua 原子）；CPC 等点击再扣
       ├─ 签发点击凭证：价格在签发时冻结（Redis，30 分钟 TTL）
       └─ 发曝光事件（Kafka；无 Kafka 时直写）
              │
GET /click?click_id=xxx → 读凭证 → 扣点击费 → 发点击事件 → 302 跳落地页
              │
cmd/worker → 消费事件 → 幂等落库（主键冲突忽略）→ 报表按天聚合
```

没投出广告时返回 `filled=false` + `skipped={"city: 地域不匹配": 1}`：
**"为什么没投出去"是一个可以查询的答案，而不是要靠加日志去猜。**

## 设计模式：每个模式解决一个具体问题

详细版见 [`docs/patterns.md`](docs/patterns.md)（含"不用它会怎样"和"什么时候别用"）。
学习路径见 [`docs/learning-plan.md`](docs/learning-plan.md)，简历写法与 10 个高频追问答在
[`docs/resume-guide.md`](docs/resume-guide.md)，完整栈的踩坑记录在
[`docs/troubleshooting.md`](docs/troubleshooting.md)。

| 模式 | 位置 | 解决的问题 |
| --- | --- | --- |
| 策略 + 工厂 | `application/pricing/pricing.go` | 计费方式会持续增加（CPC/CPM/oCPC…）。加一种 = 加一个文件 + 工厂里一行，不动已有代码 |
| 责任链 | `application/delivery/filter.go` | 投放过滤条件会持续增加。每个条件可单独测试，顺序即成本顺序 |
| 仓储（依赖倒置） | `repository/` | 业务不依赖 GORM；测试用 `internal/testkit` 的替身，业务代码一行不改 |
| 选项模式 | `application/options.go` | 构造参数不膨胀；测试可注入固定时钟，断言不依赖真实时间 |
| 装饰器（中间件） | `httpapi/middleware.go` | JWT 鉴权/日志只写一次，所有路由自动获得 |
| 适配器 | `grpcapi/server.go` | 同一个 service 供 HTTP 与 gRPC 两个入口，业务只写一遍 |
| 组合根 / 手动 DI | `cmd/server/main.go` | 依赖关系显式可见，没有全局单例，测试可替换任一依赖 |
| 端口与适配器 | `service` 声明接口、`cache`/`mq` 实现 | 生产只接真 Redis/Kafka；测试替身证明业务确实只依赖接口 |

**刻意不用的**：通用 `BaseRepository[T]`、DI 框架、泛型事件总线。
理由写在 `docs/patterns.md` 末尾——这个项目要的是"能被读完"，不是"看起来高级"。

## 技术栈：用在哪、为什么

| 技术 | 在本项目的位置 | 面试会追问什么 |
| --- | --- | --- |
| **Gin** | `interfaces/http/`，10 个业务端点 | 中间件执行顺序、`c.Set/Get` 传值、错误映射集中化 |
| **gRPC** | `grpcapi/` + `api/proto`，buf 生成 | 为什么用 gRPC、`filled=false` 为什么不用 error、bufconn 怎么测 |
| **GORM** | `repository/mysqldb` | 连接池参数、`ON DUPLICATE KEY` 幂等、错误码翻译 |
| **MySQL** | 3 张表（account/ad/event） | 索引设计、为什么金额用整数分、为什么事件只追加 |
| **Redis** | 预算（Lua 原子扣减）、点击凭证、频控 | 为什么必须 Lua、TTL 的作用、为什么不用 MySQL 行锁 |
| **Kafka** | `mq/` 生产 + `cmd/worker` 消费 | acks=all、按 adID 分区保序、重复消费靠幂等、失败重试策略 |
| **JWT** | `application/auth.go` + 中间件 | 为什么限定 HS256、为什么登录失败不区分"用户不存在" |
| **Docker** | `Dockerfile` + `docker-compose.yml` | 多阶段构建、健康检查代替 sleep、双进程拆分理由 |

## 测试

```bash
go test ./...        # 25 个测试，约 4 秒，全部离线
```

覆盖的是**语义**而不是行数：
- 两种计费策略的 eCPM 折算与收费时机（CPC 点击收、CPM 曝光收）；
- 过滤链能给出**具体**的拦截原因；频控与预算耗尽后的补位；
- 伪造/过期点击凭证不计费；
- 注册登录、密码强度、令牌篡改；
- **gRPC 用 bufconn 真跑一遍**（不占端口，验证两个入口行为一致）。

## 简历 bullet（可直接用）

> **adx-lite · 广告投放系统（Go / Gin / gRPC / GORM / MySQL / Redis / Kafka / JWT / Docker）**
> - 独立设计并实现广告投放后端：广告主建广告 → 媒体请求投放 → 召回/定向/预算/频控过滤 → eCPM 排序 →
>   预算原子扣减 → 点击凭证 → 曝光/点击事件异步落库 → 按天报表；HTTP 与 gRPC 双入口共用同一套业务逻辑。
> - 用**策略模式**封装 CPC/CPM 两种计费（加一种计费只需新增文件），用**责任链**组织投放过滤并返回具体拦截原因，
>   使"广告为什么没投出去"变成可查询的答案；用**仓储模式**隔离存储，测试替身与生产实现互不污染。
> - 预算扣减用 **Redis Lua 脚本**保证"读-判-扣"原子性，避免并发超投；点击凭证在签发时冻结计费价（TTL 30 分钟），
>   解决"改价导致历史账单漂移"；Kafka 手动提交 offset + 事件表主键幂等，重复消费不重复计数。
> - 完整栈用 Docker Compose 编排（MySQL/Redis/Kafka + server/worker + 建 topic 的 init 容器），
>   `scripts/smoke.py` 做 12 步端到端回归；25 个测试覆盖计费口径、过滤原因、频控/预算边界与 gRPC 集成（bufconn）。

## 文档索引

想深入某一块时，按目的查：

| 目的 | 看这份 | 内容 |
| --- | --- | --- |
| 搞清**业务怎么跑**（三种角色、钱怎么走完一圈） | 本 README 的「业务链路」 | 投放 → 计费 → 结算的一句话版 |
| **逐个端点的处理流程**（调用链 + 业务判断 + 错误映射 + 副作用） | [`docs/endpoint-flows.md`](docs/endpoint-flows.md) | 10 个业务端点逐条；含 ClickToken 门票机制、delivery/click 各写哪些 Redis 键的规则表、数据流全景 |
| **应用层与接口层怎么分层** | [`docs/application-and-interfaces.md`](docs/application-and-interfaces.md) | `application/{delivery,pricing,report}` + `interfaces/*` 的函数、调用链、业务逻辑 |
| **数据库表结构** | [`docs/database-schema.md`](docs/database-schema.md) | 3 张表的字段含义、索引取舍、Redis 键、外键/counts 的"故意没有" |
| **设计模式与架构决策** | [`docs/patterns.md`](docs/patterns.md) | 15 节：问题 → 做法 → 代价 → 什么时候别用 → 面试怎么讲 |
| **快速上手/学习路径** | [`docs/learning-plan.md`](docs/learning-plan.md) | 5 天计划，每天读什么、改什么、验收题 |
| **写简历** | [`docs/resume-guide.md`](docs/resume-guide.md) | 三个版本的 bullet 与高频追问 |
| **踩坑记录** | [`docs/troubleshooting.md`](docs/troubleshooting.md) | 完整栈跑起来才会暴露的 4 个问题 |
| **调用链图** | [`docs/callflow-*.md`](docs/callflow-routes.md) / [`docs/callflow.html`](docs/callflow.html) | 自动生成的分层调用图（见下一节） |

## 调用链图（自动生成）

用静态分析生成的分层调用图，比读代码更快看清"一次请求经过了哪些层、哪一步碰了 Redis/Kafka"：

| 文件 | 内容 |
| --- | --- |
| [`docs/callflow-routes.md`](docs/callflow-routes.md) | 总览：程序入口 + 路由装配 + 端点 → 向下 3 层 |
| [`docs/callflow-select.md`](docs/callflow-select.md) | 投放主链路 `Handler.Select`（含上游调用者） |
| [`docs/callflow-createad.md`](docs/callflow-createad.md) | 建广告链路 `Handler.CreateAd` → 实体 → 仓储 |
| [`docs/callflow-select-seq.md`](docs/callflow-select-seq.md) | 投放链路的**分层时序图**（泳道 = 架构层） |
| [`docs/callflow.html`](docs/callflow.html) | 上面所有图的合订可交互版（浏览器打开，可缩放） |

图中的**虚线边**是静态推断的"端口 → 实现"绑定（例如
`domainad.Repository.ListRunning -. 实现 .-> persistencead.*Ads.ListRunning`），
所以图里能同时看到生产实现（`repo`/`cache`）与测试替身（`testkit`）——这正是
"业务只依赖抽象"的可视化证据。图由 `go-callflow` skill 生成，重新生成：

```bash
callflow flow -dir . -from "delivery.*Handler.Select" -max-depth 6 -out docs/callflow-select.md
```

## 明确没做的

- 预估点击率是常数（`defaultPCTR`），不是模型；
- 没有账户余额扣减与充值（只有广告预算），因为它是另一条独立链路；
- 素材审核、人群包、多广告位竞价（多坑位）、二价计费都没做——它们会让代码翻倍，但对"理解架构"没有新增信息；
- 没有 Prometheus 指标与链路追踪（另一个完整项目 adflux 里有，可以对照看）；
- Redis 的 Lua 脚本没有自动化覆盖（测试跑在内存替身上）——要用 testcontainers 补，见 `docs/troubleshooting.md`。

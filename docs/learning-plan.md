# 5 天学习计划（adx-lite）

**目标**：5 天后你能做到三件事——
① 不看代码画出依赖方向图并解释每层职责；
② 独立加一种计费方式和一个过滤条件（不改已有逻辑）；
③ 用 3 分钟把项目讲清楚，并接住面试官的追问。

**每日时间预算**：约 2.5~3 小时（读 1h + 动手改 1h + 复述 0.5h）。

**每天开始前**：

```bash
cd adx-lite
make up                                    # 起完整栈（MySQL/Redis/Kafka + server/worker）
make smoke                                 # 确认基线是绿的（12 步全过）
```

> 学习项目的最大陷阱是"读完了但没跑过"。所以每天都有**必须动手改的练习**，
> 而且练习都设计成"改坏了会红"——你会看到测试怎么保护你。

---

## Day 1｜数据怎么流：跑通 + 分层骨架

### 读（按顺序，约 60 分钟）

| 顺序 | 文件 | 只看这几件事 |
| --- | --- | --- |
| 1 | `cmd/server/main.go` 的 `build()` | 依赖怎么被串起来；`deps` 里每个字段对应哪个中间件 |
| 2 | `internal/domain/model.go` | 实体自己的不变量：`CanServe()`、`MatchesCity()` |
| 3 | `internal/domain/ad/repository.go` | 接口刻意有多小（每个方法都有人用） |
| 4 | `internal/interfaces/http/router.go` | 哪些路由要登录、哪些不要 |

### 动手（约 45 分钟）

**练习 1.1** 改端口，体会"组合根在哪"

改 `docker-compose.yml` 里 server 的 `HTTP_ADDR: ":8082"` 与端口映射，然后：

```bash
docker compose up -d server && curl -s localhost:8082/health
```
问你：这个端口是从哪一路传到 `http.Server` 的？（答案：`config.Load()` → `cfg.HTTPAddr` → `main`）

**练习 1.2** 给投放结果加一个字段

1. `internal/interfaces/http/handlers.go` 的 `Select`，在返回的 `gin.H` 里加 `"advertiser_id": result.AdvertiserID`；
2. 重启，跑 `python scripts/smoke.py`；
3. 观察：`service.SelectResult` 里本来就有 `AdvertiserID`，所以**只需要改 handler**。
   反问你：如果要加的信息 service 没有（比如"这条广告的创建时间"），该改哪几层？
   → `repository` 查出 → `model` 带字段 → `SelectResult` 加字段 → handler 输出。这就是"改需求时的改动路径"。

### 验收题（合上代码回答）

1. 画出依赖方向：`cmd → ? → ?`，`repository` 的实现被谁引用？
2. `service` 能不能 import `gin`？能不能 import `gorm`？为什么不能？
3. 为什么 `model` 包里没有任何内部 import？

### 收获一句话

> "分层不是画图，是**约束谁能引用谁**。这套约束的直接回报是：12 个测试不需要任何中间件就能跑完。"

---

## Day 2｜业务规则怎么扩展：策略 + 责任链

### 读（约 60 分钟）

| 文件 | 重点 |
| --- | --- |
| `internal/application/pricing/pricing.go` | 三个方法为什么必须成套；工厂的 `default` 返回 error 而不是零值 |
| `internal/application/delivery/filter.go` | `Check` 为什么返回"原因"；`DefaultChain` 的顺序为什么这么排 |
| `internal/application/delivery/delivery.go` 的 `Select` | 召回 → 过滤 → 排序 → 扣费 → 凭证 → 事件 |

### 动手（约 60 分钟）

**练习 2.1（必做）加第三种计费方式：按有效播放计费（cpv）**

目标：验证"加一种计费只新增文件，不改已有逻辑"。

1. `internal/domain/model.go` 加常量 `BidCPV BidType = "cpv"`；
2. `internal/application/pricing/pricing.go` 新增：
   ```go
   type cpvPricing struct{}
   func (cpvPricing) Name() string { return "cpv" }
   func (cpvPricing) ECPM(ad *model.Ad, pCTR float64) float64 { return float64(ad.BidFen) * pCTR * 1000 }
   func (cpvPricing) ImpressionPrice(*model.Ad) int64 { return 0 }
   func (cpvPricing) ClickPrice(ad *model.Ad) int64 { return ad.BidFen }
   ```
3. 工厂加一行 `case model.BidCPV: return cpvPricing{}, nil`；
4. `internal/application/service_test.go` 加一个子测试断言 `ECPM` 与 `ClickPrice`；
5. `go test ./...`。

**检验点**：`delivery.go` / `httpapi` / `grpcapi` 一个字都没改 —— 这就是开闭原则的具体形态。
额外的收获：`AdService.Create` 里的"计费方式合法性校验"也不用改，因为它调的是
`NewPricing()`（"支持哪些方式"只由工厂决定，没有第二处白名单）。如果你的代码里存在
"工厂 + 一个 switch 校验"，那就是同一份知识写了两遍——加第三种方式时就会漏掉一处。

**练习 2.2（选做）加"设备定向"过滤器**

1. `domain.Ad` 加 `Devices string` 字段（`AutoMigrate` 会自动加列，重启 server 即生效）；
2. `filter.go` 加 `deviceFilter`：`req.Device` 不在列表里就返回 `false, "设备不匹配"`；
3. `NewDeviceFilter()` + 加进 `DefaultChain`（放在 `cityFilter` 后面）；
4. `AdService.Create` 的入参加 `Devices []string`（复用 `normalizeCities` 的思路）；
5. 加测试：`Select` 传 `device: "android"` 时应返回 `skipped["device: 设备不匹配"] == 1`。

### 验收题

1. 为什么 `Pricing` 的三个方法要放在**同一个**接口里？（提示：只抽 ECPM 会怎样）
2. 过滤链里为什么"状态"排在"预算"前面？（提示：判定顺序 = 成本顺序）
3. 如果过滤链返回 `false` 但**不给原因**，线上排查会难看在哪？

### 收获一句话

> "扩展性是设计出来的，不是重构出来的：加计费方式、加过滤条件都只需要新增文件 + 注册一行。"

---

## Day 3｜钱不能错：Redis 与计费

### 读（约 60 分钟）

| 文件 | 重点（逐行看） |
| --- | --- |
| `internal/infra/cache/cache.go` 的 `spendScript` | 为什么"读-判-扣"必须在 Lua 里一次完成 |
| `internal/application/delivery/delivery.go` 的 `Select` 末尾 | CPM 曝光就扣钱；CPC 曝光不扣 |
| `internal/application/delivery/delivery.go` 的 `Click` | 点击时扣钱；预算刚用完仍然放行（跳转优先） |
| `internal/domain/model.go` 的 `ClickToken` | 价格与预算上限为什么冻结在凭证里 |

### 动手（约 60 分钟）

**练习 3.1 亲手改坏一次（先储备边界测试，再改坏）**

> 这个练习我已经替你把测试写好了：`TestBudgetBoundaryExactlyOneImpression`
> （CPM 出价 200000 分/千次 → 单次曝光 200 分，日预算恰好 200 分）。

1. 确认基线绿：`go test ./internal/application/ -run TestBudgetBoundary -v`；
2. 把 `internal/testkit/cache.go` 里预算判断那一行改成：
   ```go
   if budgetFen > 0 && spent+amountFen >= budgetFen {   // 原本是 >
   ```
3. 再跑同一个测试，你会看到：
   ```
   预算刚好够时首播应成功并扣满 200 分，实际 charge=0 err=没有可用广告
   ```
   方向是"**少花**"——预算刚好够的那次曝光被判成已耗尽，广告提前停投。
   反过来把 `>` 写成 `<` 就是"**超投**"。两种都不 panic、不报错，只有边界测试能拦。
4. 改回 `>`，确认恢复绿色。

**练习 3.1b 一个必须知道的坑：改 Lua 不会被离线测试发现**

`internal/infra/cache/cache.go` 里那条 Lua 是所有测试**碰不到**的——测试用的是 `testkit.Cache`。
所以：如果你只改 Lua（把 `>` 改成 `>=`），`go test ./...` 依然全绿，**但生产环境行为变了**。

这正是本项目强调"替身与生产实现语义对齐"的原因，也是这类架构的真实风险：
**两套实现 = 两处知识**。要覆盖 Lua 只能起真 Redis（`docker compose up -d redis`）
写一个 `cache` 层集成测试——本项目刻意没做（属于"没做的部分"，见 README 末尾）。
被面试官问到时，这个回答本身就是加分项：

> "我的离线测试跑在内存实现上，所以 Lua 脚本的实际语义没有被测试覆盖。
> 我在 memory 实现里逐条对齐了语义（原子扣减、预算边界、凭证 TTL），
> 但如果要真正保证两者一致，应该在 CI 里加一个基于 testcontainers 的 Redis 集成测试。"

**练习 3.2 用非原子写法替换 Lua（只在心里/纸上推演，或临时改）**

把 `SpendBudget` 改成：
```go
spent, _ := c.rdb.Get(ctx, key).Int64()   // 读
if spent+amount > budget { return spent, ErrBudgetExhausted }  // 判
c.rdb.IncrBy(ctx, key, amount)            // 扣
```
问你：两个并发请求同时读到 `spent=0`（预算 5 分）、各扣 5 分，结果是什么？
→ 最终 `spent=10`，**投超预算**。这就是必须用 Lua（或 `INCRBY` 后校验回滚）的原因。

**练习 3.3 去掉凭证里的价格**

把 `ClickToken.PriceFen` 删掉，改成点击时去 `ad.BidFen` 取价 —— 然后想：
如果广告主在用户点击前把出价从 200 分改成 50 分，这次点击该收多少？
账单会随改价漂移，报表就对不上了。

### 验收题

1. CPC 和 CPM 各自"什么时候动钱"？为什么不能统一？
2. 预算刚好用完时用户点击，为什么仍然跳转、只是不计费？
3. 点击凭证 TTL 30 分钟到期的后果是什么？为什么可接受？

### 收获一句话

> "计费系统的第一原则是**账实一致**：价格在发生那一刻冻结，扣减必须原子，失败必须可见。"

---

## Day 4｜两个入口 + 异步：gRPC 与 Kafka

### 读（约 60 分钟）

| 顺序 | 文件 | 重点 |
| --- | --- | --- |
| 1 | `api/proto/adx/v1/delivery.proto` | 为什么没有 error、`skipped` 为什么进 proto |
| 2 | `internal/interfaces/grpc/server.go` | 一行业务都没有：只有翻译 + error 语义 |
| 3 | `internal/infra/mq/mq.go` | `RequiredAcks: RequireAll`、手动提交、失败重试 |
| 4 | `cmd/worker/main.go` | 消费端只做一件事：幂等落库 |

### 动手（约 60 分钟）

**练习 4.1 改 proto 并重新生成**

1. 给 `SelectAdRequest` 加字段 `string device_id = 4;`（设备指纹，暂不使用）；
2. `make proto`（内部是 `buf lint && buf generate`）；
3. 观察 `api/gen/adx/v1/delivery.pb.go` 的变化；
4. `go build ./...` —— 因为 proto 字段是平级新增，旧的调用方不用改（这就是"字段编号不复用"的意义）。

**练习 4.2 加一个新 RPC（体验契约先行）**

1. proto 加 `rpc Health(HealthRequest) returns (HealthResponse);`；
2. `make proto`；
3. `grpcapi/server.go` 实现方法，返回 `{status: "ok", ads_serving: N}`（N 用 `ads.ListRunning` 数出来）；
4. 在 `grpcapi/server_test.go` 里加一个调用断言。

**练习 4.3 观察事件幂等**

1. `cmd/worker` 的 handler 里加一行 `log.Printf("event=%s type=%s", event.ID, event.Type)`；
2. 起完整栈后，用 `kafka-console-producer` 把同一条事件发两遍；
3. 观察：同一条事件写两次，`event` 表只有一行、报表不翻倍 —— 因为主键冲突被忽略了。

### 验收题

1. "没有广告可投"为什么用 `filled=false` 而不是返回 gRPC error？
2. 生产者为什么用 `kafka.Hash` 按 adID 分区？（提示：同一广告的事件顺序）
3. 手动提交 offset 解决了什么问题？处理失败却仍提交的代价是什么？
4. HTTP 和 gRPC 两个入口怎么保证行为一致？（答案：业务只在 service 里）

### 收获一句话

> "协议是适配器，业务是内核。gRPC 层写业务 = 两个入口迟早行为不一致。"

---

## Day 5｜可维护性 + 讲出来

### 读（约 40 分钟）

`docs/patterns.md` 第九节"可维护性 10 条"，逐条去代码里找一次：
错误映射在 `httpapi/handlers.go` 的 `respondError`；口径统一在 `service.Report`；
默认安全在 `AdService.Create`（`draft`）和 `auth.go`（限定 HS256）……

### 动手（约 50 分钟）

**练习 5.1 亲身体会"口径只算一次"**

1. 把 `Report` 结构体里的 `CTR`/`CPC` 删掉，改成在 `httpapi/handlers.go` 里现算；
2. 再给 gRPC 加一个 `Report` 方法，也现算一遍；
3. 问你：两处算法会不会分叉？三个月后有人只改了 HTTP 那处呢？
4. 改回来。

**练习 5.2 提交一次像样的 commit**

```bash
git init && git add . && git commit -m "feat(delivery): 投放链路支持 CPC/CPM 与预算原子扣减

- 策略模式封装计费：新增计费方式只需实现 Pricing + 工厂注册一行
- 责任链过滤：返回具体拦截原因，空投放也能解释
- 预算扣减走 Redis Lua，避免并发超投
- 12 个测试覆盖计费口径/边界与 gRPC 集成（bufconn）"
```

（这本身就是可维护性的一部分：别人能靠 commit 理解你为什么这么改。）

### 复述训练（约 40 分钟）

用下面的 3 分钟模板**出声讲**两遍，第二遍不看稿：

> "这是一个广告投放系统的后端，业务只做三件事：建广告、投放选广告、曝光点击计费。
> **架构上**分三层：handler 只做参数和错误映射，service 放业务规则，repository 隔离存储；
> 依赖是单向的，service 只依赖自己声明的接口，所以 12 个测试不用任何中间件就能跑完
> （内存替身收敛在 `internal/testkit`，只被测试引用，不进生产二进制）。
> **设计上**有两个关键点：计费方式用策略模式封装，CPC/CPM 三种行为（排序分、曝光价、点击价）
> 必须成套变；投放过滤用责任链，每个条件返回具体原因，所以'广告为什么没投出去'
> 是接口里的一个字段，不是靠加日志猜。
> **正确性上**预算扣减用 Redis Lua 保证读-判-扣原子，点击凭证在签发时冻结价格，
> Kafka 手动提交 offset + 事件主键幂等，重复消费不会重复计数。
> 另外同一套 service 同时供 HTTP 和 gRPC 两个入口，gRPC 层没有一行业务。"

### 验收

- 不看代码说出 15 个文件各自干嘛（提示：按 README 的目录树过一遍）；
- 能回答 `docs/resume-guide.md` 里那 10 个追问。

---

## 压缩版

### 只有 3 天

| 天 | 内容 |
| --- | --- |
| 1 | Day 1 + Day 2（读骨架 + 加计费方式） |
| 2 | Day 3（Redis/计费正确性）+ 跑完整栈 `docker compose up` |
| 3 | Day 4 的 gRPC 部分 + Day 5 的复述训练 |

### 只有半天（面试前一晚）

1. `make up` + `make smoke`，看输出理解链路（20 分钟）；
2. 读 `README.md` 的"业务链路" + `docs/patterns.md` 的模式表（30 分钟）；
3. 背下 3 分钟讲稿，并对着 `docs/resume-guide.md` 的 Q&A 自问自答（1.5 小时）；
4. 睡前再读一遍 Day 3 的"钱不能错"——这是最容易被追问深的部分。

---

## 每天结束的自检（30 秒）

```bash
gofmt -l . && go vet ./... && go test ./...
python scripts/smoke.py
```

三条命令都绿 = 今天没把项目改坏。**学习也要有回归**，否则第二天会花一小时找自己昨天改坏的东西。

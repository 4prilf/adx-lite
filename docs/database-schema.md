# 数据库表结构、计费模型与花销可见性

本文回答三件事：

1. **有几张表、每个字段代表什么**（含索引取舍与"故意没有"的东西）；
2. **计费到底是怎么发生的**——为什么 SQL 里没有"余额"字段，为什么日终没有结算；
3. **广告主怎么看到自己的花销**——现有能力、缺口、以及要补齐该动哪里。

---

## 一、3 张 MySQL 表 + 4 类 Redis 键

表由 `cmd/server/main.go` 里**三次显式调用** `AutoMigrate` 创建——不在 `persistence.Open` 里偷偷建
（`Open` 只建连接池）。这样既避免父包↔子包的 import 环，也让"启动时会改表结构"成为可见的一步。

### 1.1 `accounts` — 广告主账号

```sql
CREATE TABLE accounts (
  id            BIGINT       NOT NULL AUTO_INCREMENT,
  username      VARCHAR(64)  NOT NULL,
  password_hash VARCHAR(100) NOT NULL,
  balance_fen   BIGINT       NOT NULL DEFAULT 0,
  created_at    DATETIME     NULL,
  PRIMARY KEY (id),
  UNIQUE KEY idx_accounts_username (username)
);
```

| 字段 | 含义 | 业务要点 |
| --- | --- | --- |
| `id` | 账户 ID | JWT 的 `Subject`；所有 `advertiser_id` 的来源 |
| `username` | 登录名（**唯一索引**） | 唯一索引 + MySQL 1062 错误翻译是**唯一的并发防重手段**（不是"先查再插"）。写入前已 `ToLower(TrimSpace())` |
| `password_hash` | bcrypt 哈希 | 明文密码从不落库；`accountResponse` 只回 3 个字段，哈希永不出现在响应里 |
| `balance_fen` | 账户余额（分） | ⚠️ **实质是死字段**：恒为 0。没有任何接口充值、也没有任何链路扣它。仓储里实现了 `AddBalance`（`balance_fen = balance_fen + ?`）但**无生产调用者** |
| `created_at` | 注册时间 | GORM `autoCreateTime` 自动填 |

**金额为什么全部用整数分**：`float64` 累加会产生对账误差，金额用整数是行业惯例。全项目所有 `*_fen` 都遵守这个约定。

### 1.2 `ads` — 广告（计划/单元/创意压成一条）

```sql
CREATE TABLE ads (
  id               BIGINT       NOT NULL AUTO_INCREMENT,
  advertiser_id    BIGINT       NOT NULL,
  title            VARCHAR(128) NOT NULL,
  landing_url      VARCHAR(512) NOT NULL,
  bid_type         VARCHAR(8)   NOT NULL,
  bid_fen          BIGINT       NOT NULL,
  daily_budget_fen BIGINT       NOT NULL DEFAULT 0,
  cities           VARCHAR(512) NOT NULL DEFAULT '',
  status           VARCHAR(16)  NOT NULL,
  created_at       DATETIME     NULL,
  PRIMARY KEY (id),
  KEY idx_ads_advertiser_id (advertiser_id),
  KEY idx_ads_status (status)
);
```

| 字段 | 含义 | 业务要点 |
| --- | --- | --- |
| `advertiser_id` | 归属广告主（**索引**） | 隔离边界：`GET /ads` 只查 `WHERE advertiser_id = JWT里的ID`；越权校验也比它 |
| `title` | 标题 | 契约"不超过 128 字"，**按 `[]rune` 计**（中文按字数） |
| `landing_url` | 落地页 | 必须 http/https 绝对地址；点击后 302 跳这里 |
| `bid_type` | 计费方式 | 只有 `cpc` / `cpm`。用**字符串**而非枚举整数：日志/报表/接口都可读 |
| `bid_fen` | 出价（分） | **含义随 `bid_type` 变**：CPC = 每次点击；CPM = 每一千次曝光 |
| `daily_budget_fen` | **每日预算上限**（分） | **不是余额！** 0 = 不限。**投放/点击全程不修改它**（见第二节） |
| `cities` | 地域定向 | ⚠️ **逗号串**（`上海,北京`）。领域层是 `[]string`、接口上是 JSON 数组，三处差异由 `adToModel`/`splitCities` 收口。空串 = 不限 |
| `status` | 状态（**索引**） | `draft`（新建默认）/ `running` / `paused`。索引服务于召回 SQL 的 `WHERE status='running'` |
| `created_at` | 创建时间 | **没有 `updated_at`**，状态变更不留审计 |

**两个值得注意的设计**：

- **`cities` 用单列逗号串而不是关联表**：省掉一张表和 JOIN。代价是**无法按地域反查广告**（`LIKE '%上海%'` 走不了索引）——但本项目的查询方向是"给定城市判断这条广告投不投"（内存里遍历 `[]string`），所以可接受。
- **`ads` 表里没有任何"运行期计数器"**（没有 `spent_fen` / `impression_count`）：消耗与效果全部从 `events` 表聚合，或从 Redis 读实时值。好处是没有"计数器和明细不一致"的问题。

### 1.3 `events` — 已计费的事件（**只追加，不修改**）

```sql
CREATE TABLE events (
  id            VARCHAR(64) NOT NULL,
  ad_id         BIGINT      NOT NULL,
  advertiser_id BIGINT      NOT NULL,
  type          VARCHAR(16) NOT NULL,
  city          VARCHAR(64) NOT NULL DEFAULT '',
  device        VARCHAR(16) NOT NULL DEFAULT '',
  price_fen     BIGINT      NOT NULL DEFAULT 0,
  occurred_at   DATETIME    NOT NULL,
  PRIMARY KEY (id),
  KEY idx_events_ad_id (ad_id),
  KEY idx_events_advertiser_id (advertiser_id),
  KEY idx_events_occurred_at (occurred_at)
);
```

| 字段 | 含义 | 业务要点 |
| --- | --- | --- |
| `id` | 事件 ID（**PK，varchar(64)，业务生成**） | **不是自增**。曝光是 `imp-<8字节hex>`；点击是 `clk-ev-<clickID>`。这是**幂等的唯一依托**：Kafka 重复投递时主键冲突被忽略 |
| `ad_id` | 哪条广告（**索引**） | 报表按它聚合 |
| `advertiser_id` | 哪个广告主（**索引**） | 冗余字段（可经 `ad_id` 关联出来），省一次 JOIN |
| `type` | 事件类型 | `impression` / `click`。报表用 `SUM(CASE WHEN type=... )` 拆成两个指标 |
| `city` / `device` | 事件发生的地域与设备 | 从投放请求带下来。**目前只存不用**——报表没有按这两个维度拆分的接口 |
| `price_fen` | **这次事件实际收了多少钱（分）** | 账本核心：CPM 曝光的 = `出价/1000`；CPC 曝光的 = 0、CPC 点击的 = 出价；预算耗尽时 = 0 |
| `occurred_at` | 事件发生时间（**索引**） | 报表按"今天 0 点起"过滤；跨天归档靠它 |

**三个关键设计**：

1. **只追加、不修改**：事件是"已经发生的事实"，没有任何 `UPDATE`。这让"重复消费""并发写入"都变简单。
2. **`price_fen` 存在事件里，而不是查询时算**：价格一旦发生就不该随出价调整而变，否则广告主改一次出价，历史报表会全变——**对账时这是灾难**。
3. **主键用 `业务生成 ID` 而不是自增**：因为幂等来自主键冲突；自增 ID 由数据库生成，Kafka 重复投递会插入两行（两个不同 ID），去重就失效了。

### 1.4 Redis 的 4 类键（"隐形表"）

MySQL 只存"静态配置和账本"，热路径上的钱与凭证全在 Redis：

| Redis 键 | 类型 | TTL | 含义 |
| --- | --- | --- | --- |
| `adx:budget:<adID>:<YYYY-MM-DD>` | 计数器 | 90000s | 该广告**当天已消耗**（分）。Lua 原子"读-判-扣" |
| `adx:click:<clickID>` | JSON | 1800s | 点击门票：`{price_fen, budget_fen, landing_url, ...}`，**价格在签发时冻结** |
| `adx:freq:<userID>:<adID>:<YYYYMMDDHH>` | 计数器 | 3600s | 该用户在该广告上的**本小时曝光次数**（固定窗口频控，上限默认 3） |
| `adx:clk-dedupe:<clickID>` | 标记 | 86400s | **点击幂等标记**（`SET NX`）：同一张门票只计一次费 |

**日期塞进 key 是"日预算自动重置"的实现技巧**：`...:2026-10-18` 与 `...:2026-10-19` 是两个不同的 key，
所以第二天自然从 0 开始，**不需要任何定时任务**；配合 TTL，垃圾自动清理。

### 1.5 三张表的关系与四个"故意没有"

```
accounts.id ──1:N──▶ ads.advertiser_id        （广告主拥有广告）
ads.id      ──1:N──▶ events.ad_id             （广告产生事件）
accounts.id ──1:N──▶ events.advertiser_id     （冗余，省一次 JOIN）
```

| 没有的东西 | 为什么 |
| --- | --- |
| **任何外键约束** | 靠应用层保证。分布式系统里外键会阻碍分库分表与批量导入，很多团队主动禁用；代价是可能出现孤儿数据 |
| `updated_at` / 软删除 `deleted_at` | 状态变更不留审计；广告不可删除（只有 `status` 三态） |
| 独立的账务流水表（充值/扣款记录） | 账户余额功能整体没做（`balance_fen` 恒为 0） |
| 计划/单元/创意三层拆表 | 本项目把三层压成一条 `ads` 记录：业务简单但链路完整 |

**索引的取舍**：`events` 上三个索引都直接对应报表的 `WHERE ad_id=? AND occurred_at>=?`；
`ads.status` 的索引对应召回的 `WHERE status='running'`。**索引跟着实际查询路径走，不是"能加就加"。**

---

## 二、计费模型：上限在 SQL、已花在 Redis、日终无结算

这一节解释最容易误解的一点：**`daily_budget_fen` 是"上限"，不是"余额"**。

### 2.1 两个数字，两个存储

```
ads 表（SQL，配置）                        Redis（状态）
daily_budget_fen = 10000 分（100 元）      adx:budget:7:2026-10-18 = 已花 3400 分
                    ↑ 广告主设的"上限"                      ↑ 今天"已花"
                    ↑ 全程不变                             ↑ 每次曝光/点击都在涨

能不能继续投？  已花(3400) < 上限(10000)  → 能
```

**关键**：`daily_budget_fen` 在任何代码路径下都**不会被 UPDATE**（可以 grep 验证）。
它不是"剩下的钱"，而是"每天允许花到多少"的静态配置。

### 2.2 收费是"边发生边扣"，与上限无关

| | 说明 |
| --- | --- |
| **什么时候收** | **每一次曝光（CPM）或点击（CPC）发生时立刻收**——不是日终、不是达阈值时 |
| **收多少** | 每次固定单价：CPM = `出价/1000`（整数向下取整）；CPC 点击 = 出价 |
| **上限的作用** | 只决定**"还能不能继续收"**，不决定"怎么收" |
| **没到上限** | 就是当天**投得少**（流量少/定向窄/竞价没赢），按实际发生量收费。**不补收、不结转** |
| **到了上限** | 后续请求被 `budgetFilter` 拦下（`skipped["budget: 预算已耗尽"]`），流量让给次高价广告；**次日额度自动恢复** |

**用具体数字**（CPM 出价 5000 → 单次曝光 5 分；日上限 10000 分）：

```
上限能支撑的曝光次数 = 10000 / 5 = 2000 次

情况 A：这天只有 800 次曝光（城市定向窄）
  Redis  adx:budget:7:2026-10-18 = 4000
  events 800 行 impression，每行 price_fen = 5
  报表   impressions=800, cost_fen=4000（40 元）
  → 收 40 元；剩余 60 元额度作废（不补收、不结转）

情况 B：这天跑满 2000 次曝光
  第 2000 次扣完，Redis = 10000（正好到上限）
  第 2001 次请求 → budgetFilter: 10000 >= 10000 → 拦下 → 补位
  → 收 100 元（上限）

情况 C：预算刚好用完时又来一次点击（CPC）
  Lua 返回预算不足 → charged=0 → **不收费，但仍 302 跳转**
  → 用户不受平台的预算问题影响
```

**为什么日终没有任何结算动作**：因为钱在每次曝光/点击落地时就扣完了。Redis 的 Lua 做的不是"记账"，
而是"**读-判-扣**"——判定与扣减在同一原子操作里完成，所以不存在"待结算"的状态。

**总花费怎么算**（两个口径，结论一致）：

```sql
-- 实际实现：逐笔累加（Events.Stats）
SELECT COALESCE(SUM(price_fen), 0) AS cost_fen
FROM events WHERE ad_id = ? AND occurred_at >= 今天0点
```

| 口径 | 算式 | 说明 |
| --- | --- | --- |
| 直觉算法 | `曝光次数 × 单次单价` = 800 × 5 | 便于心算 |
| **实现算法** | `SUM(price_fen)` 逐笔累加 | 避免"先乘后舍入"的偏差：单次价是 `出价/1000` 的整数除法，逐笔记录实际收了多少再累加，才是真实金额 |

### 2.3 钱和账为什么不需要"同步"

**Redis 与 MySQL 之间没有同步机制**，它们是主从定位：

| | Redis `adx:budget` | MySQL `events` |
| --- | --- | --- |
| 存的是 | 一个**聚合数字** | **每笔明细** |
| 角色 | **拦截用的快速缓存**（enforcement cache） | **账本（system of record）** |
| 丢了会怎样 | 当天可能超投（账还在） | **账没了**，只能靠备份 |
| 怎么恢复 | **可以从 `events` 重建** | 只能靠备份 |

一致性靠**写入顺序**（先钱后账），导出一条不变量：

> **Redis 累计值 ≥ events 表当天 `SUM(price_fen)`**

因为 ① 先扣钱 ② 再发 Kafka ③ worker 落库；而 ②③ 都可能失败（`_ = Publish` 忽略、worker 重试后跳过）。
**差值 = 丢了的事件，且差值永不为负**——不会出现"账比钱多"（那意味着白送流量）。

对账方式：

```sql
-- 账（权威）
SELECT COALESCE(SUM(price_fen),0) FROM events
WHERE ad_id = 7 AND occurred_at >= '2026-10-18 00:00:00';
-- 钱（拦截缓存）：docker compose exec redis redis-cli GET adx:budget:7:2026-10-18
```

两个值应相等，或**钱略大于账**。**账 > 钱**才是真 bug。Redis 若全丢，可从 `events` 重建
（方向是单向的：`events` → Redis，永不反向）。本项目**没有实现自动重建与对账任务**。

### 2.4 这个系统其实"不收款"

必须说清楚：**系统只"记账"，不"收钱"**。

| 环节 | 现状 |
| --- | --- |
| 扣减记账 | ✔ Redis Lua 原子扣减 + `events` 逐笔记录 |
| 花销可见 | ✔ `GET /ads/:id/report`（见第三节） |
| **真实资金划转** | ✘ 没有支付网关、没有发票、没有账户余额扣减 |
| 账户余额 | ✘ `accounts.balance_fen` 恒为 0，`AddBalance` 无调用者（死代码） |

"收费"的落地形态是**一条条 `events` 记录**，供后续对账/开票使用。要接真实收款，需要补三件事：
从 `events` 按周期聚合账单 → 从账户余额扣 → 余额不足暂停全部广告（这正是未被调用的
`Account.CanAfford` 想象中要做的事）。

---

## 三、广告主怎么看到自己的花销

### 3.1 唯一的自助入口：`GET /api/v1/ads/:id/report`

```json
{
  "ad_id": 7, "date": "2026-10-18",
  "impressions": 800, "clicks": 12,
  "cost_fen": 4000,
  "ctr": 0.015, "cpc_fen": 333.33
}
```

调用链：`report.Handler.Report` → `ReportService.Daily` →（校验归属 403/404）→ `Events.Stats` 聚合 SQL。
`cost_fen` 就是**当天的花费**，`ctr`/`cpc_fen` 是派生指标（口径只在 service 算一次）。

### 3.2 现有能力与缺口

| 能做 | 做不到 |
| --- | --- |
| 看**今天**的曝光/点击/花费/CTR/CPC | **查不了历史日期**（没有 `?date=` 参数，永远是"今天 0 点到现在"） |
| 看**单条广告**的当天数据 | **没有账户级汇总**（一次只能查一条广告，`GET /ads` 列表里不带花费） |
| 归属校验（别人的广告 → 403） | **没有时间序列**（看不到按小时/按天的趋势） |
| — | **没有维度拆分**（虽然 `events` 存了 `city`/`device`，但没有按它们聚合的接口） |
| — | **没有明细下钻**（看不到"这 800 次曝光分别是什么时候"） |
| — | **没有账单/结算概念**（无周期账单、无充值记录） |

**所以一个广告主想知道"这个月总共花了多少"，现在的答案是**：他做不到——接口只给"今天"，
而且一条广告一条广告地查。这属于"明确没做"的部分，不是 bug，但**是产品上最明显的缺口**。

### 3.3 运营/开发侧怎么看（现在实际靠这个）

```bash
# 某条广告今天的账
docker compose exec mysql mysql -uadx -padx adx -e \
  "select type, count(*), sum(price_fen) from events
   where ad_id=7 and occurred_at >= curdate() group by type;"

# 某个广告主今天所有广告的花费（账户级汇总的 SQL 版）
docker compose exec mysql mysql -uadx -padx adx -e \
  "select ad_id, sum(price_fen) from events
   where advertiser_id=1 and occurred_at >= curdate() group by ad_id;"

# 实时"已花"（可能与账略有差异，见 2.3）
docker compose exec redis redis-cli GET adx:budget:7:2026-10-18

# 最近 5 笔事件明细
docker compose exec mysql mysql -uadx -padx adx -e \
  "select id,type,price_fen,occurred_at from events order by occurred_at desc limit 5;"
```

也就是说：**花销的"数据"是齐的（`events` 里有全部明细），但"查询能力"只给了最小的一条口子。**
数据模型没有问题，缺的是读侧的接口。

### 3.4 要补齐"花销可见性"，该动哪里

按投入从小到大（都不需要改数据模型，因为 `events` 已经有全部所需字段）：

| 改动 | 做法 | 解决什么 |
| --- | --- | --- |
| **① 报表加日期参数** | `Daily(ctx, advertiserID, adID, date string)`，把 `Events.Stats` 的 `since` 换成 `[当天0点, 次日0点)` | 能查历史某一天 |
| **② 加账户级汇总接口** | `GET /api/v1/reports?from=&to=`，新方法 `Events.SumByAdvertiser(advertiserID, from, to)`，一条 `GROUP BY ad_id` 的 SQL | 一次看全部广告的花费（也能做出"本月共花"） |
| **③ 列表带花费** | `GET /ads` 的响应里加 `today_cost_fen`：先查 `ads`，再一条 `WHERE advertiser_id=? AND occurred_at>=curdate() GROUP BY ad_id` 补齐（注意避免 N+1） | 列表页直接看到每条广告花了多少 |
| **④ 维度拆分** | 聚合 SQL 加 `GROUP BY city` / `GROUP BY device`（字段已存在，还缺一个 `(ad_id, occurred_at, city)` 组合索引） | "哪个城市效果好" |
| **⑤ 账单/结算** | 新表 `billing_statements`（周期账单）+ `account_transactions`（充值流水），配定时任务与余额扣减 | 真正的收费闭环 |

**①②③ 是"让现有数据可见"，改动小、收益直接；④⑤ 是新的产品能力。**
需要注意的是：加 ①②③ 时要复用**同一条口径**（`SUM(price_fen)`）——这正是把 CTR/CPC 放在
service 里算而不是让调用方各自除的原因，否则新接口很容易算出与旧接口不一致的金额。

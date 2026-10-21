# 完整栈踩坑记录：只有真跑起来才会暴露的四个问题

单元测试全绿不代表完整栈能跑通（测试跑在 `internal/testkit` 的替身上）。这份记录是同一天里把
`docker compose up` 真正跑起来后遇到的四个问题——**每个都是"演示档位发现不了"的类型**，
也正是面试里"问题定位与修复"最值钱的素材。

> 共同点：它们的根因都在**适配器层**（Redis/MySQL/Kafka/编排），
> 而业务逻辑（service）在测试替身与真实中间件下完全一致。换句话说，
> 分层帮你把"业务对不对"和"接上真中间件对不对"分成了两个独立问题。

---

## 1. 点击一直是 410：`Scan(&struct)` 扫不了 JSON

**现象**

完整栈里投放正常（`filled=true`、有 `click_url`），但点进去返回 `410 Gone`。
而单元测试里点击永远是 302（替身直接存结构体，没有序列化这一步）。

**定位过程**

```bash
# 凭证到底有没有写进 Redis？
docker compose exec redis redis-cli --scan
# adx:click:clk-1affeecb1d96e9d7     ← 在的
```

键在，说明 SaveClick 没问题，问题在读取：

```go
// 错的
err := c.rdb.Get(ctx, key).Scan(&token)   // token 是 struct

// 对的
payload, err := c.rdb.Get(ctx, key).Bytes()
err = json.Unmarshal(payload, &token)
```

`go-redis` 的 `Scan` 只处理字符串/数字/字节，把 JSON 字符串扫进结构体会返回
`can't scan into dest[0]`，于是上层判定"凭证无效"→ 410。

**为什么单元测试发现不了**

测试替身是 `m.clicks[clickID] = clickEntry{token: token}`——直接存结构体，没有序列化。
**两套实现 = 两处知识**，这就是它的代价。

**修法**：`Bytes()` + `json.Unmarshal`，解析失败包成 `ErrClickTokenMissing`
（日志里能看出是"格式不对"而不是"过期"）。

**仍然缺的**：没有任何自动化测试覆盖这条 Redis 路径。
要做对应该加一个 `testcontainers` 或按环境变量跳过的 Redis 集成测试
（`ADX_TEST_REDIS_ADDR` 存在才跑）。这是这个项目明确没做的部分。

**面试怎么讲**

> "演示档位用内存实现，所以 Redis 的真实语义没被测试覆盖——我的点击凭证就栽在这上面：
> 写进去是 JSON，读的时候用 Scan 结构体，一直 410。定位靠的是先去 Redis 里确认键在不在，
> 这一步把问题从'业务逻辑'缩小到'序列化'。"

---

## 2. worker 起来了、事件也进 Kafka 了，但数据库一直是空的

**现象**

`docker compose ps` 全部 healthy，Kafka 里能拉到消息（`kafka-console-consumer` 有输出），
`events` 表 0 行，worker 日志只有一行"开始消费"。

**定位过程**

```bash
# 消息在不在？
docker compose exec kafka /opt/kafka/bin/kafka-console-consumer.sh \
  --bootstrap-server localhost:9092 --topic adx.events --from-beginning --max-messages 3
# {"ID":"imp-60ceff...","Type":"impression",...}   ← 在

# 消费者分到分区了吗？
docker compose exec kafka /opt/kafka/bin/kafka-consumer-groups.sh \
  --bootstrap-server localhost:9092 --describe --group adx-worker --members --verbose
# #PARTITIONS 0    ASSIGNMENT -      ← 关键：进了组，但一个分区都没分到
```

**根因**

worker 启动时 topic 还不存在（topic 是第一次 produce 时自动创建的），
`JoinGroup` 拿到的是空分配；kafka-go 这一版**不会因为 topic 事后出现而重新分配**。

**修法**：把"建 topic"变成编排里的显式一步，并让 worker 等它完成：

```yaml
kafka-init:                     # 一次性容器
  image: apache/kafka:3.8.0
  depends_on:
    kafka:
      condition: service_healthy
  command: ["/bin/sh", "-c",
            "/opt/kafka/bin/kafka-topics.sh --bootstrap-server kafka:9092 \
             --create --if-not-exists --topic adx.events --partitions 3 --replication-factor 1"]
  restart: "no"

worker:
  depends_on:
    kafka-init:
      condition: service_completed_successfully
```

**顺带验证的一点**：`docker compose restart worker` 之后分配立刻变成 `3 (0,1,2)`，
消息马上落库——说明消费逻辑本身是对的，坏的只是**启动顺序**。

**面试怎么讲**

> "消费者不该负责创建业务 topic。我用一个 init 容器建 topic，worker 依赖它
> `service_completed_successfully` 再启动。这个 bug 的迷惑性在于所有容器都是 healthy，
> 日志也没有错误——只能靠 `consumer-groups --describe` 看分区分配才能发现。"

---

## 3. MySQL 起不来：宿主机端口被占

**现象**

```
Error response from daemon: ports are not available: exposing port TCP 0.0.0.0:3306
-> listen tcp 0.0.0.0:3306: bind: Only one usage of each socket address
```

**根因**：这台机器本地已经装了 MySQL（3306 和 3307 都在监听）。

**修法（比改端口更彻底）**：**数据中间件不向宿主机发布端口**。
server/worker 通过 compose 内部网络的 `mysql:3306`、`redis:6379`、`kafka:9092` 访问，
发布宿主端口只是为了外部客户端调试，而这个项目不需要。

```bash
# 需要连进去看数据时：
docker compose exec mysql mysql -uadx -padx adx -e "select count(*) from events;"
docker compose exec redis redis-cli --scan
```

**为什么值得写下来**：`ports` 冲突是"在我机器上能跑"的最典型来源。
一旦项目改成"不发布端口"，换一台机器也不会再撞。

---

## 4. 冒烟脚本在完整栈上误报两次

**现象 A**：第 5 步"草稿态不应该被投出来"失败，返回了 `filled=true`。

**根因**：脚本假设库里只有它自己那条广告。单元测试用的是独立替身，所以从没暴露；
MySQL 是持久的，上一轮那条 `running` 广告也在投同一个城市，于是"草稿没被投出来"
变成了"**别的广告被投出来了**"。

**修法**：隔离要自己造——每次用**唯一城市**（由用户名派生）做定向：

```python
city = "测试-" + args.username
```

并且在投放断言里加上 `plan["ad_id"] == ad_id`，确保投出来的就是刚建的那条。

**现象 B**：第 11 步报表 `impressions=0`。

**根因**：完整栈里事件走 Kafka 异步落库，报表是**最终一致**的。
读完到事件落库之间的窗口通常是几十毫秒到几百毫秒。

**修法**：轮询最多 8 秒，而不是立刻断言（替身/单机环境下第一轮就命中）。

**这一段的价值**：它区分了"产品 bug"和"测试假设错"。
把测试假设错当成产品 bug 去改代码，是新手最常犯的排查错误。

---

## 小结：四个问题分别验证了什么

| 问题 | 层次 | 学到的东西 |
| --- | --- | --- |
| 点击 410 | Redis 适配器 | 两套实现 = 两处知识；键在 ≠ 读得出来 |
| worker 不消费 | 编排/Kafka | healthy ≠ 在干活；要看分区分配 |
| MySQL 端口冲突 | 编排 | 内部依赖不需要发布宿主端口 |
| 冒烟误报 | 测试设计 | 隔离与最终一致要显式处理 |

> 这四个问题的共同教训：**测试替身只能证明业务逻辑自洽，证明不了中间件接对了**。
> 替身该留（离线测试很快），但"跑一遍真栈"这一步不能被它替代。

跑完整栈的完整命令：

```bash
docker compose up -d --build
curl -s localhost:8080/health
python scripts/smoke.py --base http://127.0.0.1:8080 --username docker_run_1

# 看数据
docker compose exec mysql mysql -uadx -padx adx -e "select id,ad_id,type,price_fen from events order by occurred_at desc limit 5;"
```

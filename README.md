# adx-lite · 广告投放系统

基于 Go 的广告投放后端学习项目，覆盖完整业务闭环：广告管理、投放决策、曝光/点击计费与按天报表。

**技术栈**：Gin · gRPC · GORM · MySQL · Redis · Kafka · JWT · Docker

## 环境要求

| 依赖 | 用途 | 是否必需 |
| --- | --- | --- |
| Docker（含 Compose） | 运行完整技术栈 | 必需 |
| Make | 执行封装命令（可直接使用等效 docker 命令） | 可选 |
| Python 3 | 端到端冒烟测试 | 可选 |
| Go 1.23+ | 单元测试 | 可选 |

## 快速开始

```bash
make up        # 等效于 docker compose up -d --build
```

该命令通过 Compose 编排启动 6 个容器：

- **mysql / redis / kafka**：基础中间件，仅在 Compose 内部网络可达，不发布宿主端口
- **kafka-init**：一次性任务，创建业务 topic `adx.events` 后退出
- **server**：业务入口，HTTP `:8080`（对外）、gRPC `:9090`（仅绑定回环地址）
- **worker**：Kafka 消费者，负责事件幂等落库

首次执行需拉取镜像并构建，约 3–5 分钟；后续启动约十几秒。启动完成后进行健康检查：

```bash
curl -s localhost:8080/health
# {"status":"ok"}
```

## 端到端验证

```bash
make smoke     # 注册 → 登录 → 建广告 → 开启 → 投放 → 点击 → 报表 → 越权检查，共 12 步
```

## 单元测试

```bash
go test ./...  # 全部离线运行，不依赖任何中间件（测试替身位于 internal/testkit）
```

## 运维操作

```bash
# 查看业务数据（通过 Compose 内部网络访问）
docker compose exec mysql mysql -uadx -padx adx \
  -e "select id, ad_id, type, price_fen from events limit 5;"
docker compose exec redis redis-cli --scan

# 停止服务并清除数据卷
make down      # 等效于 docker compose down -v
```

## 更多文档

端点调用链、数据库设计、架构取舍与踩坑记录见 [`docs/`](docs/) 目录。

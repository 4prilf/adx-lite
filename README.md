# adx-lite · 广告投放系统（学习版）

Go 编写的广告投放后端：广告主建广告 → 媒体请求投放 → 曝光/点击计费 → 按天报表。
技术栈：Gin / gRPC / GORM / MySQL / Redis / Kafka / JWT / Docker。

## 前置要求

- Docker（含 docker compose）
- Make（Windows 下可直接用下面的 docker 命令代替）
- Python 3（可选，跑冒烟脚本）
- Go 1.23+（可选，跑单元测试）

## 跑起来

```bash
make up        # 等价于：docker compose up -d --build
```

起 6 个容器：MySQL + Redis + Kafka + 建 topic 的 init 容器 + server（HTTP :8080 / gRPC :9090）+ worker。
首次拉镜像并构建约 3~5 分钟，之后十几秒。起来后验证：

```bash
curl -s localhost:8080/health     # {"status":"ok"}
```

## 验证：12 步端到端冒烟

```bash
make smoke      # 注册→登录→建广告→开启→投放→点击→报表→越权检查
```

## 跑测试（不需要任何中间件）

```bash
go test ./...   # 全部离线，测试替身在 internal/testkit
```

## 常用命令

```bash
# 看数据（中间件不发布宿主端口，走 compose 内部网络）
docker compose exec mysql mysql -uadx -padx adx -e "select id,ad_id,type,price_fen from events limit 5;"
docker compose exec redis redis-cli --scan

# 关闭并清空数据卷
make down      # 等价于：docker compose down -v
```

## 更多文档

端点调用链、表结构、设计模式取舍、踩坑记录等见 [`docs/`](docs/) 目录。

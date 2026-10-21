# 调用链：delivery.*Handler.Click

起点 `delivery.*Handler.Click`；箭头 = 调用方向，向下 8 层（加 -callers 可看谁调用了它）。

## 调用图

```mermaid
flowchart TD
  n_adx_lite_internal_interfaces_http_delivery_Handler_Click["delivery.*Handler.Click internal/interfaces/http/delivery/handler.go:90"]:::handler
  n_adx_lite_internal_interfaces_http_respond_BadRequest["respond.BadRequest internal/interfaces/http/respond/respond.go:26"]:::handler
  n_adx_lite_internal_application_delivery_DeliveryService_Click["appdelivery.*DeliveryService.Click internal/application/delivery/delivery.go:182"]:::strategy
  n_adx_lite_internal_application_delivery_newID["appdelivery.newID internal/application/delivery/delivery.go:215"]:::strategy
  n_adx_lite_internal_application_BudgetSpender_SpendBudget["application.BudgetSpender.SpendBudget internal/application/ports.go:26"]:::port
  n_adx_lite_internal_application_ClickStore_LoadClick["application.ClickStore.LoadClick internal/application/ports.go:32"]:::port
  n_adx_lite_internal_application_EventPublisher_Publish["application.EventPublisher.Publish internal/application/ports.go:44"]:::port
  n_adx_lite_internal_infra_cache_Client_LoadClick["cache.*Client.LoadClick internal/infra/cache/cache.go:113"]:::cache
  n_adx_lite_internal_infra_cache_Client_SpendBudget["cache.*Client.SpendBudget internal/infra/cache/cache.go:67"]:::cache
  n_adx_lite_internal_testkit_Cache_SpendBudget["testkit.*Cache.SpendBudget internal/testkit/cache.go:55"]:::testkit
  n_adx_lite_internal_infra_cache_Client_SpentToday["cache.*Client.SpentToday internal/infra/cache/cache.go:88"]:::cache
  n_adx_lite_internal_infra_cache_budgetKey["cache.budgetKey internal/infra/cache/cache.go:151"]:::cache
  n_adx_lite_internal_infra_cache_clickKey["cache.clickKey internal/infra/cache/cache.go:155"]:::cache
  n_adx_lite_internal_testkit_Cache_SpentToday["testkit.*Cache.SpentToday internal/testkit/cache.go:71"]:::testkit
  n_adx_lite_internal_testkit_budgetKey["testkit.budgetKey internal/testkit/cache.go:116"]:::testkit
  n_adx_lite_internal_interfaces_http_delivery_Handler_Click --> n_adx_lite_internal_application_delivery_DeliveryService_Click
  n_adx_lite_internal_interfaces_http_delivery_Handler_Click --> n_adx_lite_internal_interfaces_http_respond_BadRequest
  n_adx_lite_internal_application_delivery_DeliveryService_Click --> n_adx_lite_internal_application_BudgetSpender_SpendBudget
  n_adx_lite_internal_application_delivery_DeliveryService_Click --> n_adx_lite_internal_application_ClickStore_LoadClick
  n_adx_lite_internal_application_delivery_DeliveryService_Click --> n_adx_lite_internal_application_EventPublisher_Publish
  n_adx_lite_internal_application_delivery_DeliveryService_Click --> n_adx_lite_internal_application_delivery_newID
  n_adx_lite_internal_application_BudgetSpender_SpendBudget -. 实现 .-> n_adx_lite_internal_infra_cache_Client_SpendBudget
  n_adx_lite_internal_application_BudgetSpender_SpendBudget -. 实现 .-> n_adx_lite_internal_testkit_Cache_SpendBudget
  n_adx_lite_internal_application_ClickStore_LoadClick -. 实现 .-> n_adx_lite_internal_infra_cache_Client_LoadClick
  n_adx_lite_internal_infra_cache_Client_LoadClick --> n_adx_lite_internal_infra_cache_clickKey
  n_adx_lite_internal_infra_cache_Client_SpendBudget --> n_adx_lite_internal_infra_cache_Client_SpentToday
  n_adx_lite_internal_infra_cache_Client_SpendBudget --> n_adx_lite_internal_infra_cache_budgetKey
  n_adx_lite_internal_testkit_Cache_SpendBudget --> n_adx_lite_internal_testkit_Cache_SpentToday
  n_adx_lite_internal_testkit_Cache_SpendBudget --> n_adx_lite_internal_testkit_budgetKey
  n_adx_lite_internal_infra_cache_Client_SpentToday --> n_adx_lite_internal_infra_cache_budgetKey
  n_adx_lite_internal_testkit_Cache_SpentToday --> n_adx_lite_internal_testkit_budgetKey
  classDef entry fill:#1f2937,stroke:#111827,color:#f9fafb,stroke-width:2px
  classDef router fill:#0e7490,stroke:#155e75,color:#ecfeff
  classDef middleware fill:#0e7490,stroke:#155e75,color:#ecfeff,stroke-dasharray:3 3
  classDef handler fill:#2563eb,stroke:#1d4ed8,color:#eff6ff,stroke-width:2px
  classDef service fill:#7c3aed,stroke:#6d28d9,color:#f5f3ff,stroke-width:2px
  classDef strategy fill:#a855f7,stroke:#9333ea,color:#faf5ff
  classDef domain fill:#059669,stroke:#047857,color:#ecfdf5
  classDef port fill:#10b981,stroke:#047857,color:#ecfdf5,stroke-dasharray:4 2
  classDef repo fill:#d97706,stroke:#b45309,color:#fffbeb
  classDef cache fill:#dc2626,stroke:#b91c1c,color:#fef2f2
  classDef mq fill:#ea580c,stroke:#c2410c,color:#fff7ed
  classDef config fill:#64748b,stroke:#475569,color:#f8fafc
  classDef testkit fill:#94a3b8,stroke:#64748b,color:#0f172a
  classDef test fill:#cbd5e1,stroke:#94a3b8,color:#0f172a
  classDef other fill:#e5e7eb,stroke:#9ca3af,color:#111827
```

**图例**（按架构层着色；虚线 = 接口/端口/中间件）

- `entry` — 入口
- `router` — 路由
- `middleware` — 中间件
- `handler` — 接口层
- `service` — 应用层
- `strategy` — 策略/责任链
- `domain` — 领域层
- `port` — 端口
- `repo` — 持久化
- `cache` — 缓存
- `mq` — 消息
- `config` — 配置

## 节点清单

| 角色 | 函数 | 位置 | 出度 | 入度 |
| --- | --- | --- | --- | --- |
| 接口层 | `delivery.*Handler.Click` | internal/interfaces/http/delivery/handler.go:90 | 2 | 0 |
| 接口层 | `respond.BadRequest` | internal/interfaces/http/respond/respond.go:26 | 0 | 7 |
| 策略/责任链 | `appdelivery.*DeliveryService.Click` | internal/application/delivery/delivery.go:182 | 4 | 1 |
| 策略/责任链 | `appdelivery.newID` | internal/application/delivery/delivery.go:215 | 0 | 2 |
| 端口 | `application.BudgetSpender.SpendBudget` | internal/application/ports.go:26 | 0 | 2 |
| 端口 | `application.ClickStore.LoadClick` | internal/application/ports.go:32 | 0 | 1 |
| 端口 | `application.EventPublisher.Publish` | internal/application/ports.go:44 | 0 | 2 |
| 缓存 | `cache.*Client.LoadClick` | internal/infra/cache/cache.go:113 | 1 | 0 |
| 缓存 | `cache.*Client.SpendBudget` | internal/infra/cache/cache.go:67 | 2 | 0 |
| 测试替身 | `testkit.*Cache.SpendBudget` | internal/testkit/cache.go:55 | 2 | 0 |
| 缓存 | `cache.*Client.SpentToday` | internal/infra/cache/cache.go:88 | 1 | 1 |
| 缓存 | `cache.budgetKey` | internal/infra/cache/cache.go:151 | 0 | 2 |
| 缓存 | `cache.clickKey` | internal/infra/cache/cache.go:155 | 0 | 2 |
| 测试替身 | `testkit.*Cache.SpentToday` | internal/testkit/cache.go:71 | 1 | 1 |
| 测试替身 | `testkit.budgetKey` | internal/testkit/cache.go:116 | 0 | 2 |

---

<sub>由 go-callflow 生成 · module `adx-lite` · 函数 284 · 调用边 172 · 模块外调用 144</sub>

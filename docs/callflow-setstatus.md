# 调用链：ad.*Handler.SetAdStatus

起点 `ad.*Handler.SetAdStatus`；箭头 = 调用方向，向下 8 层（加 -callers 可看谁调用了它）。

## 调用图

```mermaid
flowchart TD
  n_adx_lite_internal_interfaces_http_ad_Handler_SetAdStatus["ad.*Handler.SetAdStatus internal/interfaces/http/ad/handler.go:91"]:::handler
  n_adx_lite_internal_infra_middleware_AccountID["middleware.AccountID internal/infra/middleware/middleware.go:57"]:::middleware
  n_adx_lite_internal_interfaces_http_ad_newAdResponse["ad.newAdResponse internal/interfaces/http/ad/handler.go:26"]:::handler
  n_adx_lite_internal_interfaces_http_respond_BadRequest["respond.BadRequest internal/interfaces/http/respond/respond.go:26"]:::handler
  n_adx_lite_internal_interfaces_http_respond_Failure["respond.Failure internal/interfaces/http/respond/respond.go:33"]:::handler
  n_adx_lite_internal_interfaces_http_respond_PathID["respond.PathID internal/interfaces/http/respond/respond.go:52"]:::handler
  n_adx_lite_internal_application_ad_AdService_SetStatus["appad.*AdService.SetStatus internal/application/ad/service.go:86"]:::service
  n_adx_lite_internal_application_ad_AdService_Get["appad.*AdService.Get internal/application/ad/service.go:69"]:::service
  n_adx_lite_internal_domain_ad_Repository_UpdateStatus["domainad.Repository.UpdateStatus internal/domain/ad/repository.go:12"]:::port
  n_adx_lite_internal_domain_ad_Repository_FindByID["domainad.Repository.FindByID internal/domain/ad/repository.go:8"]:::port
  n_adx_lite_internal_infra_persistence_ad_Ads_UpdateStatus["persistencead.*Ads.UpdateStatus internal/infra/persistence/ad/gorm.go:77"]:::repo
  n_adx_lite_internal_infra_persistence_Translate["persistence.Translate internal/infra/persistence/mysql.go:48"]:::repo
  n_adx_lite_internal_infra_persistence_ad_Ads_FindByID["persistencead.*Ads.FindByID internal/infra/persistence/ad/gorm.go:35"]:::repo
  n_adx_lite_internal_infra_persistence_ad_adFromModel["persistencead.adFromModel internal/infra/persistence/ad/model.go:42"]:::repo
  n_adx_lite_internal_infra_persistence_ad_splitCities["persistencead.splitCities internal/infra/persistence/ad/model.go:58"]:::repo
  n_adx_lite_internal_interfaces_http_ad_Handler_SetAdStatus --> n_adx_lite_internal_application_ad_AdService_SetStatus
  n_adx_lite_internal_interfaces_http_ad_Handler_SetAdStatus --> n_adx_lite_internal_infra_middleware_AccountID
  n_adx_lite_internal_interfaces_http_ad_Handler_SetAdStatus --> n_adx_lite_internal_interfaces_http_ad_newAdResponse
  n_adx_lite_internal_interfaces_http_ad_Handler_SetAdStatus --> n_adx_lite_internal_interfaces_http_respond_BadRequest
  n_adx_lite_internal_interfaces_http_ad_Handler_SetAdStatus --> n_adx_lite_internal_interfaces_http_respond_Failure
  n_adx_lite_internal_interfaces_http_ad_Handler_SetAdStatus --> n_adx_lite_internal_interfaces_http_respond_PathID
  n_adx_lite_internal_interfaces_http_respond_PathID --> n_adx_lite_internal_interfaces_http_respond_BadRequest
  n_adx_lite_internal_application_ad_AdService_SetStatus --> n_adx_lite_internal_application_ad_AdService_Get
  n_adx_lite_internal_application_ad_AdService_SetStatus --> n_adx_lite_internal_domain_ad_Repository_UpdateStatus
  n_adx_lite_internal_application_ad_AdService_Get --> n_adx_lite_internal_domain_ad_Repository_FindByID
  n_adx_lite_internal_domain_ad_Repository_UpdateStatus -. 实现 .-> n_adx_lite_internal_infra_persistence_ad_Ads_UpdateStatus
  n_adx_lite_internal_domain_ad_Repository_FindByID -. 实现 .-> n_adx_lite_internal_infra_persistence_ad_Ads_FindByID
  n_adx_lite_internal_infra_persistence_ad_Ads_UpdateStatus --> n_adx_lite_internal_infra_persistence_Translate
  n_adx_lite_internal_infra_persistence_ad_Ads_FindByID --> n_adx_lite_internal_infra_persistence_Translate
  n_adx_lite_internal_infra_persistence_ad_Ads_FindByID --> n_adx_lite_internal_infra_persistence_ad_adFromModel
  n_adx_lite_internal_infra_persistence_ad_adFromModel --> n_adx_lite_internal_infra_persistence_ad_splitCities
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
| 接口层 | `ad.*Handler.SetAdStatus` | internal/interfaces/http/ad/handler.go:91 | 6 | 0 |
| 中间件 | `middleware.AccountID` | internal/infra/middleware/middleware.go:57 | 0 | 5 |
| 接口层 | `ad.newAdResponse` | internal/interfaces/http/ad/handler.go:26 | 0 | 4 |
| 接口层 | `respond.BadRequest` | internal/interfaces/http/respond/respond.go:26 | 0 | 7 |
| 接口层 | `respond.Failure` | internal/interfaces/http/respond/respond.go:33 | 0 | 8 |
| 接口层 | `respond.PathID` | internal/interfaces/http/respond/respond.go:52 | 1 | 3 |
| 应用层 | `appad.*AdService.SetStatus` | internal/application/ad/service.go:86 | 2 | 1 |
| 应用层 | `appad.*AdService.Get` | internal/application/ad/service.go:69 | 1 | 2 |
| 端口 | `domainad.Repository.UpdateStatus` | internal/domain/ad/repository.go:12 | 0 | 1 |
| 端口 | `domainad.Repository.FindByID` | internal/domain/ad/repository.go:8 | 0 | 2 |
| 持久化 | `persistencead.*Ads.UpdateStatus` | internal/infra/persistence/ad/gorm.go:77 | 1 | 0 |
| 持久化 | `persistence.Translate` | internal/infra/persistence/mysql.go:48 | 0 | 11 |
| 持久化 | `persistencead.*Ads.FindByID` | internal/infra/persistence/ad/gorm.go:35 | 2 | 0 |
| 持久化 | `persistencead.adFromModel` | internal/infra/persistence/ad/model.go:42 | 1 | 2 |
| 持久化 | `persistencead.splitCities` | internal/infra/persistence/ad/model.go:58 | 0 | 1 |

---

<sub>由 go-callflow 生成 · module `adx-lite` · 函数 284 · 调用边 172 · 模块外调用 144</sub>

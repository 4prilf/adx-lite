# 调用链：delivery.*Handler.Select

起点 `delivery.*Handler.Select`；箭头 = 调用方向，向下 6 层（含上游调用者一层）。

## 调用图

```mermaid
flowchart LR
  n_adx_lite_internal_interfaces_http_delivery_Handler_Select["delivery.*Handler.Select internal/interfaces/http/delivery/handler.go:46"]:::handler
  n_adx_lite_internal_interfaces_http_respond_BadRequest["respond.BadRequest internal/interfaces/http/respond/respond.go:26"]:::handler
  n_adx_lite_internal_interfaces_http_respond_Failure["respond.Failure internal/interfaces/http/respond/respond.go:33"]:::handler
  n_adx_lite_internal_application_delivery_DeliveryService_Select["appdelivery.*DeliveryService.Select internal/application/delivery/delivery.go:81"]:::strategy
  n_adx_lite_internal_application_delivery_Chain_Check["appdelivery.*Chain.Check internal/application/delivery/filter.go:111"]:::strategy
  n_adx_lite_internal_application_delivery_newID["appdelivery.newID internal/application/delivery/delivery.go:215"]:::strategy
  n_adx_lite_internal_application_pricing_NewPricing["pricing.NewPricing internal/application/pricing/pricing.go:64"]:::strategy
  n_adx_lite_internal_application_BudgetSpender_SpendBudget["application.BudgetSpender.SpendBudget internal/application/ports.go:26"]:::port
  n_adx_lite_internal_application_ClickStore_SaveClick["application.ClickStore.SaveClick internal/application/ports.go:31"]:::port
  n_adx_lite_internal_application_EventPublisher_Publish["application.EventPublisher.Publish internal/application/ports.go:44"]:::port
  n_adx_lite_internal_domain_ad_Repository_ListRunning["domainad.Repository.ListRunning internal/domain/ad/repository.go:11"]:::port
  n_adx_lite_internal_application_pricing_Pricing_ClickPrice["pricing.Pricing.ClickPrice internal/application/pricing/pricing.go:24"]:::port
  n_adx_lite_internal_application_pricing_Pricing_ECPM["pricing.Pricing.ECPM internal/application/pricing/pricing.go:20"]:::port
  n_adx_lite_internal_application_pricing_Pricing_ImpressionPrice["pricing.Pricing.ImpressionPrice internal/application/pricing/pricing.go:22"]:::port
  n_adx_lite_internal_application_delivery_Filter_Check["appdelivery.Filter.Check internal/application/delivery/filter.go:21"]:::port
  n_adx_lite_internal_application_delivery_Filter_Name["appdelivery.Filter.Name internal/application/delivery/filter.go:19"]:::port
  n_adx_lite_internal_infra_cache_Client_SaveClick["cache.*Client.SaveClick internal/infra/cache/cache.go:97"]:::cache
  n_adx_lite_internal_infra_cache_Client_SpendBudget["cache.*Client.SpendBudget internal/infra/cache/cache.go:67"]:::cache
  n_adx_lite_internal_infra_persistence_ad_Ads_ListRunning["persistencead.*Ads.ListRunning internal/infra/persistence/ad/gorm.go:60"]:::repo
  n_adx_lite_internal_testkit_Cache_SpendBudget["testkit.*Cache.SpendBudget internal/testkit/cache.go:55"]:::testkit
  n_adx_lite_internal_application_delivery_budgetFilter_Check["appdelivery.budgetFilter.Check internal/application/delivery/filter.go:63"]:::strategy
  n_adx_lite_internal_application_delivery_cityFilter_Check["appdelivery.cityFilter.Check internal/application/delivery/filter.go:49"]:::strategy
  n_adx_lite_internal_application_delivery_freqFilter_Check["appdelivery.freqFilter.Check internal/application/delivery/filter.go:86"]:::strategy
  n_adx_lite_internal_infra_cache_Client_SpentToday["cache.*Client.SpentToday internal/infra/cache/cache.go:88"]:::cache
  n_adx_lite_internal_infra_cache_budgetKey["cache.budgetKey internal/infra/cache/cache.go:151"]:::cache
  n_adx_lite_internal_infra_cache_clickKey["cache.clickKey internal/infra/cache/cache.go:155"]:::cache
  n_adx_lite_internal_infra_persistence_Translate["persistence.Translate internal/infra/persistence/mysql.go:48"]:::repo
  n_adx_lite_internal_infra_persistence_ad_adsFromModels["persistencead.adsFromModels internal/infra/persistence/ad/gorm.go:90"]:::repo
  n_adx_lite_internal_testkit_Cache_SpentToday["testkit.*Cache.SpentToday internal/testkit/cache.go:71"]:::testkit
  n_adx_lite_internal_testkit_budgetKey["testkit.budgetKey internal/testkit/cache.go:116"]:::testkit
  n_adx_lite_internal_application_BudgetStore_SpentToday["application.BudgetStore.SpentToday internal/application/ports.go:21"]:::port
  n_adx_lite_internal_application_FrequencyLimiter_AllowImpression["application.FrequencyLimiter.AllowImpression internal/application/ports.go:37"]:::port
  n_adx_lite_internal_domain_ad_Ad_MatchesCity["domainad.*Ad.MatchesCity internal/domain/ad/entity.go:99"]:::domain
  n_adx_lite_internal_infra_persistence_ad_adFromModel["persistencead.adFromModel internal/infra/persistence/ad/model.go:42"]:::repo
  n_adx_lite_internal_infra_cache_Client_AllowImpression["cache.*Client.AllowImpression internal/infra/cache/cache.go:136"]:::cache
  n_adx_lite_internal_infra_persistence_ad_splitCities["persistencead.splitCities internal/infra/persistence/ad/model.go:58"]:::repo
  n_adx_lite_internal_testkit_Cache_AllowImpression["testkit.*Cache.AllowImpression internal/testkit/cache.go:97"]:::testkit
  n_adx_lite_internal_interfaces_http_delivery_Handler_Select --> n_adx_lite_internal_application_delivery_DeliveryService_Select
  n_adx_lite_internal_interfaces_http_delivery_Handler_Select --> n_adx_lite_internal_interfaces_http_respond_BadRequest
  n_adx_lite_internal_interfaces_http_delivery_Handler_Select --> n_adx_lite_internal_interfaces_http_respond_Failure
  n_adx_lite_internal_application_delivery_DeliveryService_Select --> n_adx_lite_internal_application_BudgetSpender_SpendBudget
  n_adx_lite_internal_application_delivery_DeliveryService_Select --> n_adx_lite_internal_application_ClickStore_SaveClick
  n_adx_lite_internal_application_delivery_DeliveryService_Select --> n_adx_lite_internal_application_EventPublisher_Publish
  n_adx_lite_internal_application_delivery_DeliveryService_Select --> n_adx_lite_internal_application_delivery_Chain_Check
  n_adx_lite_internal_application_delivery_DeliveryService_Select --> n_adx_lite_internal_application_delivery_newID
  n_adx_lite_internal_application_delivery_DeliveryService_Select --> n_adx_lite_internal_application_pricing_NewPricing
  n_adx_lite_internal_application_delivery_DeliveryService_Select --> n_adx_lite_internal_application_pricing_Pricing_ClickPrice
  n_adx_lite_internal_application_delivery_DeliveryService_Select --> n_adx_lite_internal_application_pricing_Pricing_ECPM
  n_adx_lite_internal_application_delivery_DeliveryService_Select --> n_adx_lite_internal_application_pricing_Pricing_ImpressionPrice
  n_adx_lite_internal_application_delivery_DeliveryService_Select --> n_adx_lite_internal_domain_ad_Repository_ListRunning
  n_adx_lite_internal_application_delivery_Chain_Check --> n_adx_lite_internal_application_delivery_Filter_Check
  n_adx_lite_internal_application_delivery_Chain_Check --> n_adx_lite_internal_application_delivery_Filter_Name
  n_adx_lite_internal_application_BudgetSpender_SpendBudget -. 实现 .-> n_adx_lite_internal_infra_cache_Client_SpendBudget
  n_adx_lite_internal_application_BudgetSpender_SpendBudget -. 实现 .-> n_adx_lite_internal_testkit_Cache_SpendBudget
  n_adx_lite_internal_application_ClickStore_SaveClick -. 实现 .-> n_adx_lite_internal_infra_cache_Client_SaveClick
  n_adx_lite_internal_domain_ad_Repository_ListRunning -. 实现 .-> n_adx_lite_internal_infra_persistence_ad_Ads_ListRunning
  n_adx_lite_internal_application_delivery_Filter_Check -. 实现 .-> n_adx_lite_internal_application_delivery_Chain_Check
  n_adx_lite_internal_application_delivery_Filter_Check -. 实现 .-> n_adx_lite_internal_application_delivery_budgetFilter_Check
  n_adx_lite_internal_application_delivery_Filter_Check -. 实现 .-> n_adx_lite_internal_application_delivery_cityFilter_Check
  n_adx_lite_internal_application_delivery_Filter_Check -. 实现 .-> n_adx_lite_internal_application_delivery_freqFilter_Check
  n_adx_lite_internal_infra_cache_Client_SaveClick --> n_adx_lite_internal_infra_cache_clickKey
  n_adx_lite_internal_infra_cache_Client_SpendBudget --> n_adx_lite_internal_infra_cache_Client_SpentToday
  n_adx_lite_internal_infra_cache_Client_SpendBudget --> n_adx_lite_internal_infra_cache_budgetKey
  n_adx_lite_internal_infra_persistence_ad_Ads_ListRunning --> n_adx_lite_internal_infra_persistence_Translate
  n_adx_lite_internal_infra_persistence_ad_Ads_ListRunning --> n_adx_lite_internal_infra_persistence_ad_adsFromModels
  n_adx_lite_internal_testkit_Cache_SpendBudget --> n_adx_lite_internal_testkit_Cache_SpentToday
  n_adx_lite_internal_testkit_Cache_SpendBudget --> n_adx_lite_internal_testkit_budgetKey
  n_adx_lite_internal_application_delivery_budgetFilter_Check --> n_adx_lite_internal_application_BudgetStore_SpentToday
  n_adx_lite_internal_application_delivery_cityFilter_Check --> n_adx_lite_internal_domain_ad_Ad_MatchesCity
  n_adx_lite_internal_application_delivery_freqFilter_Check --> n_adx_lite_internal_application_FrequencyLimiter_AllowImpression
  n_adx_lite_internal_infra_cache_Client_SpentToday --> n_adx_lite_internal_infra_cache_budgetKey
  n_adx_lite_internal_infra_persistence_ad_adsFromModels --> n_adx_lite_internal_infra_persistence_ad_adFromModel
  n_adx_lite_internal_testkit_Cache_SpentToday --> n_adx_lite_internal_testkit_budgetKey
  n_adx_lite_internal_application_BudgetStore_SpentToday -. 实现 .-> n_adx_lite_internal_infra_cache_Client_SpentToday
  n_adx_lite_internal_application_BudgetStore_SpentToday -. 实现 .-> n_adx_lite_internal_testkit_Cache_SpentToday
  n_adx_lite_internal_application_FrequencyLimiter_AllowImpression -. 实现 .-> n_adx_lite_internal_infra_cache_Client_AllowImpression
  n_adx_lite_internal_application_FrequencyLimiter_AllowImpression -. 实现 .-> n_adx_lite_internal_testkit_Cache_AllowImpression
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
| 接口层 | `delivery.*Handler.Select` | internal/interfaces/http/delivery/handler.go:46 | 3 | 0 |
| 接口层 | `respond.BadRequest` | internal/interfaces/http/respond/respond.go:26 | 0 | 7 |
| 接口层 | `respond.Failure` | internal/interfaces/http/respond/respond.go:33 | 0 | 8 |
| 策略/责任链 | `appdelivery.*DeliveryService.Select` | internal/application/delivery/delivery.go:81 | 10 | 2 |
| 策略/责任链 | `appdelivery.*Chain.Check` | internal/application/delivery/filter.go:111 | 2 | 1 |
| 策略/责任链 | `appdelivery.newID` | internal/application/delivery/delivery.go:215 | 0 | 2 |
| 策略/责任链 | `pricing.NewPricing` | internal/application/pricing/pricing.go:64 | 0 | 2 |
| 端口 | `application.BudgetSpender.SpendBudget` | internal/application/ports.go:26 | 0 | 2 |
| 端口 | `application.ClickStore.SaveClick` | internal/application/ports.go:31 | 0 | 1 |
| 端口 | `application.EventPublisher.Publish` | internal/application/ports.go:44 | 0 | 2 |
| 端口 | `domainad.Repository.ListRunning` | internal/domain/ad/repository.go:11 | 0 | 1 |
| 端口 | `pricing.Pricing.ClickPrice` | internal/application/pricing/pricing.go:24 | 0 | 1 |
| 端口 | `pricing.Pricing.ECPM` | internal/application/pricing/pricing.go:20 | 0 | 1 |
| 端口 | `pricing.Pricing.ImpressionPrice` | internal/application/pricing/pricing.go:22 | 0 | 1 |
| 端口 | `appdelivery.Filter.Check` | internal/application/delivery/filter.go:21 | 0 | 1 |
| 端口 | `appdelivery.Filter.Name` | internal/application/delivery/filter.go:19 | 0 | 1 |
| 缓存 | `cache.*Client.SaveClick` | internal/infra/cache/cache.go:97 | 1 | 0 |
| 缓存 | `cache.*Client.SpendBudget` | internal/infra/cache/cache.go:67 | 2 | 0 |
| 持久化 | `persistencead.*Ads.ListRunning` | internal/infra/persistence/ad/gorm.go:60 | 2 | 0 |
| 测试替身 | `testkit.*Cache.SpendBudget` | internal/testkit/cache.go:55 | 2 | 0 |
| 策略/责任链 | `appdelivery.budgetFilter.Check` | internal/application/delivery/filter.go:63 | 1 | 0 |
| 策略/责任链 | `appdelivery.cityFilter.Check` | internal/application/delivery/filter.go:49 | 1 | 0 |
| 策略/责任链 | `appdelivery.freqFilter.Check` | internal/application/delivery/filter.go:86 | 1 | 0 |
| 缓存 | `cache.*Client.SpentToday` | internal/infra/cache/cache.go:88 | 1 | 1 |
| 缓存 | `cache.budgetKey` | internal/infra/cache/cache.go:151 | 0 | 2 |
| 缓存 | `cache.clickKey` | internal/infra/cache/cache.go:155 | 0 | 2 |
| 持久化 | `persistence.Translate` | internal/infra/persistence/mysql.go:48 | 0 | 11 |
| 持久化 | `persistencead.adsFromModels` | internal/infra/persistence/ad/gorm.go:90 | 1 | 2 |
| 测试替身 | `testkit.*Cache.SpentToday` | internal/testkit/cache.go:71 | 1 | 1 |
| 测试替身 | `testkit.budgetKey` | internal/testkit/cache.go:116 | 0 | 2 |
| 端口 | `application.BudgetStore.SpentToday` | internal/application/ports.go:21 | 0 | 1 |
| 端口 | `application.FrequencyLimiter.AllowImpression` | internal/application/ports.go:37 | 0 | 1 |
| 领域层 | `domainad.*Ad.MatchesCity` | internal/domain/ad/entity.go:99 | 0 | 1 |
| 持久化 | `persistencead.adFromModel` | internal/infra/persistence/ad/model.go:42 | 1 | 2 |
| 缓存 | `cache.*Client.AllowImpression` | internal/infra/cache/cache.go:136 | 1 | 0 |
| 持久化 | `persistencead.splitCities` | internal/infra/persistence/ad/model.go:58 | 0 | 1 |
| 测试替身 | `testkit.*Cache.AllowImpression` | internal/testkit/cache.go:97 | 1 | 0 |

---

<sub>由 go-callflow 生成 · module `adx-lite` · 函数 284 · 调用边 172 · 模块外调用 144</sub>

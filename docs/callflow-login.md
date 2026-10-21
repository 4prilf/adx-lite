# 调用链：account.*Handler.Login

起点 `account.*Handler.Login`；箭头 = 调用方向，向下 8 层（加 -callers 可看谁调用了它）。

## 调用图

```mermaid
flowchart TD
  n_adx_lite_internal_interfaces_http_account_Handler_Login["account.*Handler.Login internal/interfaces/http/account/handler.go:46"]:::handler
  n_adx_lite_internal_interfaces_http_respond_BadRequest["respond.BadRequest internal/interfaces/http/respond/respond.go:26"]:::handler
  n_adx_lite_internal_interfaces_http_respond_Failure["respond.Failure internal/interfaces/http/respond/respond.go:33"]:::handler
  n_adx_lite_internal_application_account_AuthService_ExpiresIn["appaccount.*AuthService.ExpiresIn internal/application/account/service.go:94"]:::service
  n_adx_lite_internal_application_account_AuthService_Login["appaccount.*AuthService.Login internal/application/account/service.go:66"]:::service
  n_adx_lite_internal_domain_account_Repository_FindByUsername["domainaccount.Repository.FindByUsername internal/domain/account/repository.go:8"]:::port
  n_adx_lite_internal_infra_persistence_account_Accounts_FindByUsername["persistenceaccount.*Accounts.FindByUsername internal/infra/persistence/account/gorm.go:53"]:::repo
  n_adx_lite_internal_infra_persistence_Translate["persistence.Translate internal/infra/persistence/mysql.go:48"]:::repo
  n_adx_lite_internal_infra_persistence_account_accountFromModel["persistenceaccount.accountFromModel internal/infra/persistence/account/gorm.go:25"]:::repo
  n_adx_lite_internal_interfaces_http_account_Handler_Login --> n_adx_lite_internal_application_account_AuthService_ExpiresIn
  n_adx_lite_internal_interfaces_http_account_Handler_Login --> n_adx_lite_internal_application_account_AuthService_Login
  n_adx_lite_internal_interfaces_http_account_Handler_Login --> n_adx_lite_internal_interfaces_http_respond_BadRequest
  n_adx_lite_internal_interfaces_http_account_Handler_Login --> n_adx_lite_internal_interfaces_http_respond_Failure
  n_adx_lite_internal_application_account_AuthService_Login --> n_adx_lite_internal_domain_account_Repository_FindByUsername
  n_adx_lite_internal_domain_account_Repository_FindByUsername -. 实现 .-> n_adx_lite_internal_infra_persistence_account_Accounts_FindByUsername
  n_adx_lite_internal_infra_persistence_account_Accounts_FindByUsername --> n_adx_lite_internal_infra_persistence_Translate
  n_adx_lite_internal_infra_persistence_account_Accounts_FindByUsername --> n_adx_lite_internal_infra_persistence_account_accountFromModel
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
| 接口层 | `account.*Handler.Login` | internal/interfaces/http/account/handler.go:46 | 4 | 0 |
| 接口层 | `respond.BadRequest` | internal/interfaces/http/respond/respond.go:26 | 0 | 7 |
| 接口层 | `respond.Failure` | internal/interfaces/http/respond/respond.go:33 | 0 | 8 |
| 应用层 | `appaccount.*AuthService.ExpiresIn` | internal/application/account/service.go:94 | 0 | 1 |
| 应用层 | `appaccount.*AuthService.Login` | internal/application/account/service.go:66 | 1 | 1 |
| 端口 | `domainaccount.Repository.FindByUsername` | internal/domain/account/repository.go:8 | 0 | 1 |
| 持久化 | `persistenceaccount.*Accounts.FindByUsername` | internal/infra/persistence/account/gorm.go:53 | 2 | 0 |
| 持久化 | `persistence.Translate` | internal/infra/persistence/mysql.go:48 | 0 | 11 |
| 持久化 | `persistenceaccount.accountFromModel` | internal/infra/persistence/account/gorm.go:25 | 0 | 2 |

---

<sub>由 go-callflow 生成 · module `adx-lite` · 函数 284 · 调用边 172 · 模块外调用 144</sub>

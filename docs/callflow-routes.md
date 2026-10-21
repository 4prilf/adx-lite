# 调用链总览：入口 → 分层

从 50 个入口出发、向下 3 层。入口 = 程序 `main` + 路由装配函数 + 导出端点方法。（要看端口由谁实现，用 `flow -from <函数>`，推断边会以虚线画出）

## 调用图

```mermaid
flowchart TD
  n_adx_lite_cmd_server_build["main.build cmd/server/main.go:186"]:::entry
  n_adx_lite_cmd_server_closeAll["main.closeAll cmd/server/main.go:104"]:::entry
  n_adx_lite_cmd_worker_main["main.main cmd/worker/main.go:26"]:::entry
  n_adx_lite_cmd_server_main["main.main cmd/server/main.go:41"]:::entry
  n_adx_lite_cmd_server_productionDeps["main.productionDeps cmd/server/main.go:140"]:::entry
  n_adx_lite_internal_interfaces_http_router_New["router.New internal/interfaces/http/router/router.go:24"]:::router
  n_adx_lite_internal_interfaces_http_router__func_internal_interfaces_http_router_router_go_34_["router.func@router.go:34 internal/interfaces/http/router/router.go:34"]:::router
  n_adx_lite_internal_interfaces_http_account_Handler_Login["account.*Handler.Login internal/interfaces/http/account/handler.go:46"]:::handler
  n_adx_lite_internal_interfaces_http_ad_Handler_CreateAd["ad.*Handler.CreateAd internal/interfaces/http/ad/handler.go:40"]:::handler
  n_adx_lite_internal_interfaces_http_ad_Handler_GetAd["ad.*Handler.GetAd internal/interfaces/http/ad/handler.go:77"]:::handler
  n_adx_lite_internal_interfaces_http_ad_Handler_ListAds["ad.*Handler.ListAds internal/interfaces/http/ad/handler.go:63"]:::handler
  n_adx_lite_internal_interfaces_http_ad_Handler_SetAdStatus["ad.*Handler.SetAdStatus internal/interfaces/http/ad/handler.go:91"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdRequest_Descriptor["adxv1.*SelectAdRequest.Descriptor api/gen/adx/v1/delivery.pb.go:71"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdRequest_GetCity["adxv1.*SelectAdRequest.GetCity api/gen/adx/v1/delivery.pb.go:82"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdRequest_GetDevice["adxv1.*SelectAdRequest.GetDevice api/gen/adx/v1/delivery.pb.go:89"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdRequest_GetUserId["adxv1.*SelectAdRequest.GetUserId api/gen/adx/v1/delivery.pb.go:75"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdRequest_ProtoMessage["adxv1.*SelectAdRequest.ProtoMessage api/gen/adx/v1/delivery.pb.go:56"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdRequest_ProtoReflect["adxv1.*SelectAdRequest.ProtoReflect api/gen/adx/v1/delivery.pb.go:58"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdRequest_Reset["adxv1.*SelectAdRequest.Reset api/gen/adx/v1/delivery.pb.go:45"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdRequest_String["adxv1.*SelectAdRequest.String api/gen/adx/v1/delivery.pb.go:52"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdResponse_Descriptor["adxv1.*SelectAdResponse.Descriptor api/gen/adx/v1/delivery.pb.go:143"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdResponse_GetAdId["adxv1.*SelectAdResponse.GetAdId api/gen/adx/v1/delivery.pb.go:154"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdResponse_GetBidType["adxv1.*SelectAdResponse.GetBidType api/gen/adx/v1/delivery.pb.go:189"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdResponse_GetClickUrl["adxv1.*SelectAdResponse.GetClickUrl api/gen/adx/v1/delivery.pb.go:175"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdResponse_GetFilled["adxv1.*SelectAdResponse.GetFilled api/gen/adx/v1/delivery.pb.go:147"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdResponse_GetLandingUrl["adxv1.*SelectAdResponse.GetLandingUrl api/gen/adx/v1/delivery.pb.go:168"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdResponse_GetPriceFen["adxv1.*SelectAdResponse.GetPriceFen api/gen/adx/v1/delivery.pb.go:182"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdResponse_GetScore["adxv1.*SelectAdResponse.GetScore api/gen/adx/v1/delivery.pb.go:196"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdResponse_GetSkipped["adxv1.*SelectAdResponse.GetSkipped api/gen/adx/v1/delivery.pb.go:203"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdResponse_GetTitle["adxv1.*SelectAdResponse.GetTitle api/gen/adx/v1/delivery.pb.go:161"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdResponse_ProtoMessage["adxv1.*SelectAdResponse.ProtoMessage api/gen/adx/v1/delivery.pb.go:128"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdResponse_ProtoReflect["adxv1.*SelectAdResponse.ProtoReflect api/gen/adx/v1/delivery.pb.go:130"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdResponse_Reset["adxv1.*SelectAdResponse.Reset api/gen/adx/v1/delivery.pb.go:117"]:::handler
  n_adx_lite_api_gen_adx_v1_SelectAdResponse_String["adxv1.*SelectAdResponse.String api/gen/adx/v1/delivery.pb.go:124"]:::handler
  n_adx_lite_api_gen_adx_v1_deliveryServiceClient_SelectAd["adxv1.*deliveryServiceClient.SelectAd api/gen/adx/v1/delivery_grpc.pb.go:55"]:::handler
  n_adx_lite_api_gen_adx_v1_NewDeliveryServiceClient["adxv1.NewDeliveryServiceClient api/gen/adx/v1/delivery_grpc.pb.go:51"]:::handler
  n_adx_lite_api_gen_adx_v1_RegisterDeliveryServiceServer["adxv1.RegisterDeliveryServiceServer api/gen/adx/v1/delivery_grpc.pb.go:98"]:::handler
  n_adx_lite_api_gen_adx_v1_UnimplementedDeliveryServiceServer_SelectAd["adxv1.UnimplementedDeliveryServiceServer.SelectAd api/gen/adx/v1/delivery_grpc.pb.go:86"]:::handler
  n_adx_lite_internal_interfaces_http_delivery_Handler_Click["delivery.*Handler.Click internal/interfaces/http/delivery/handler.go:90"]:::handler
  n_adx_lite_internal_interfaces_http_delivery_Handler_Select["delivery.*Handler.Select internal/interfaces/http/delivery/handler.go:46"]:::handler
  n_adx_lite_internal_interfaces_http_delivery_WithClock["delivery.WithClock internal/interfaces/http/delivery/handler.go:38"]:::handler
  n_adx_lite_internal_interfaces_grpc_Server_SelectAd["interfacesgrpc.*Server.SelectAd internal/interfaces/grpc/server.go:51"]:::handler
  n_adx_lite_internal_interfaces_grpc_Listen["interfacesgrpc.Listen internal/interfaces/grpc/server.go:114"]:::handler
  n_adx_lite_internal_interfaces_grpc_NewServer["interfacesgrpc.NewServer internal/interfaces/grpc/server.go:39"]:::handler
  n_adx_lite_internal_interfaces_grpc_NewServerInstance["interfacesgrpc.NewServerInstance internal/interfaces/grpc/server.go:107"]:::handler
  n_adx_lite_internal_interfaces_grpc_WithClock["interfacesgrpc.WithClock internal/interfaces/grpc/server.go:34"]:::handler
  n_adx_lite_internal_interfaces_http_report_Handler_Report["report.*Handler.Report internal/interfaces/http/report/handler.go:25"]:::handler
  n_adx_lite_internal_interfaces_http_respond_BadRequest["respond.BadRequest internal/interfaces/http/respond/respond.go:26"]:::handler
  n_adx_lite_internal_interfaces_http_respond_Failure["respond.Failure internal/interfaces/http/respond/respond.go:33"]:::handler
  n_adx_lite_internal_interfaces_http_respond_PathID["respond.PathID internal/interfaces/http/respond/respond.go:52"]:::handler
  n_adx_lite_internal_infra_middleware_AccountID["middleware.AccountID internal/infra/middleware/middleware.go:57"]:::middleware
  n_adx_lite_internal_infra_middleware_Auth["middleware.Auth internal/infra/middleware/middleware.go:39"]:::middleware
  n_adx_lite_internal_infra_middleware_CORS["middleware.CORS internal/infra/middleware/middleware.go:82"]:::middleware
  n_adx_lite_internal_infra_middleware_RequestLog["middleware.RequestLog internal/infra/middleware/middleware.go:70"]:::middleware
  n_adx_lite_internal_interfaces_http_account_New["account.New internal/interfaces/http/account/handler.go:22"]:::handler
  n_adx_lite_internal_interfaces_http_ad_New["ad.New internal/interfaces/http/ad/handler.go:21"]:::handler
  n_adx_lite_internal_interfaces_http_ad_newAdResponse["ad.newAdResponse internal/interfaces/http/ad/handler.go:26"]:::handler
  n_adx_lite_api_gen_adx_v1_file_adx_v1_delivery_proto_rawDescGZIP["adxv1.file_adx_v1_delivery_proto_rawDescGZIP api/gen/adx/v1/delivery.pb.go:258"]:::handler
  n_adx_lite_internal_interfaces_http_delivery_New["delivery.New internal/interfaces/http/delivery/handler.go:26"]:::handler
  n_adx_lite_internal_interfaces_grpc_skippedOf["interfacesgrpc.skippedOf internal/interfaces/grpc/server.go:87"]:::handler
  n_adx_lite_cmd_server_build --> n_adx_lite_cmd_server_productionDeps
  n_adx_lite_cmd_server_build --> n_adx_lite_internal_interfaces_http_router_New
  n_adx_lite_cmd_server_main --> n_adx_lite_cmd_server_build
  n_adx_lite_cmd_server_main --> n_adx_lite_internal_interfaces_grpc_Listen
  n_adx_lite_cmd_server_main --> n_adx_lite_internal_interfaces_grpc_NewServer
  n_adx_lite_cmd_server_main --> n_adx_lite_internal_interfaces_grpc_NewServerInstance
  n_adx_lite_cmd_server_productionDeps --> n_adx_lite_cmd_server_closeAll
  n_adx_lite_internal_interfaces_http_router_New --> n_adx_lite_internal_infra_middleware_Auth
  n_adx_lite_internal_interfaces_http_router_New --> n_adx_lite_internal_infra_middleware_CORS
  n_adx_lite_internal_interfaces_http_router_New --> n_adx_lite_internal_infra_middleware_RequestLog
  n_adx_lite_internal_interfaces_http_router_New --> n_adx_lite_internal_interfaces_http_account_New
  n_adx_lite_internal_interfaces_http_router_New --> n_adx_lite_internal_interfaces_http_ad_New
  n_adx_lite_internal_interfaces_http_router_New --> n_adx_lite_internal_interfaces_http_delivery_New
  n_adx_lite_internal_interfaces_http_account_Handler_Login --> n_adx_lite_internal_interfaces_http_respond_BadRequest
  n_adx_lite_internal_interfaces_http_account_Handler_Login --> n_adx_lite_internal_interfaces_http_respond_Failure
  n_adx_lite_internal_interfaces_http_ad_Handler_CreateAd --> n_adx_lite_internal_infra_middleware_AccountID
  n_adx_lite_internal_interfaces_http_ad_Handler_CreateAd --> n_adx_lite_internal_interfaces_http_ad_newAdResponse
  n_adx_lite_internal_interfaces_http_ad_Handler_CreateAd --> n_adx_lite_internal_interfaces_http_respond_BadRequest
  n_adx_lite_internal_interfaces_http_ad_Handler_CreateAd --> n_adx_lite_internal_interfaces_http_respond_Failure
  n_adx_lite_internal_interfaces_http_ad_Handler_GetAd --> n_adx_lite_internal_infra_middleware_AccountID
  n_adx_lite_internal_interfaces_http_ad_Handler_GetAd --> n_adx_lite_internal_interfaces_http_ad_newAdResponse
  n_adx_lite_internal_interfaces_http_ad_Handler_GetAd --> n_adx_lite_internal_interfaces_http_respond_Failure
  n_adx_lite_internal_interfaces_http_ad_Handler_GetAd --> n_adx_lite_internal_interfaces_http_respond_PathID
  n_adx_lite_internal_interfaces_http_ad_Handler_ListAds --> n_adx_lite_internal_infra_middleware_AccountID
  n_adx_lite_internal_interfaces_http_ad_Handler_ListAds --> n_adx_lite_internal_interfaces_http_ad_newAdResponse
  n_adx_lite_internal_interfaces_http_ad_Handler_ListAds --> n_adx_lite_internal_interfaces_http_respond_Failure
  n_adx_lite_internal_interfaces_http_ad_Handler_SetAdStatus --> n_adx_lite_internal_infra_middleware_AccountID
  n_adx_lite_internal_interfaces_http_ad_Handler_SetAdStatus --> n_adx_lite_internal_interfaces_http_ad_newAdResponse
  n_adx_lite_internal_interfaces_http_ad_Handler_SetAdStatus --> n_adx_lite_internal_interfaces_http_respond_BadRequest
  n_adx_lite_internal_interfaces_http_ad_Handler_SetAdStatus --> n_adx_lite_internal_interfaces_http_respond_Failure
  n_adx_lite_internal_interfaces_http_ad_Handler_SetAdStatus --> n_adx_lite_internal_interfaces_http_respond_PathID
  n_adx_lite_api_gen_adx_v1_SelectAdRequest_Descriptor --> n_adx_lite_api_gen_adx_v1_file_adx_v1_delivery_proto_rawDescGZIP
  n_adx_lite_api_gen_adx_v1_SelectAdResponse_Descriptor --> n_adx_lite_api_gen_adx_v1_file_adx_v1_delivery_proto_rawDescGZIP
  n_adx_lite_internal_interfaces_http_delivery_Handler_Click --> n_adx_lite_internal_interfaces_http_respond_BadRequest
  n_adx_lite_internal_interfaces_http_delivery_Handler_Select --> n_adx_lite_internal_interfaces_http_respond_BadRequest
  n_adx_lite_internal_interfaces_http_delivery_Handler_Select --> n_adx_lite_internal_interfaces_http_respond_Failure
  n_adx_lite_internal_interfaces_grpc_Server_SelectAd --> n_adx_lite_api_gen_adx_v1_SelectAdRequest_GetCity
  n_adx_lite_internal_interfaces_grpc_Server_SelectAd --> n_adx_lite_api_gen_adx_v1_SelectAdRequest_GetDevice
  n_adx_lite_internal_interfaces_grpc_Server_SelectAd --> n_adx_lite_api_gen_adx_v1_SelectAdRequest_GetUserId
  n_adx_lite_internal_interfaces_grpc_Server_SelectAd --> n_adx_lite_internal_interfaces_grpc_skippedOf
  n_adx_lite_internal_interfaces_grpc_NewServerInstance --> n_adx_lite_api_gen_adx_v1_RegisterDeliveryServiceServer
  n_adx_lite_internal_interfaces_http_report_Handler_Report --> n_adx_lite_internal_infra_middleware_AccountID
  n_adx_lite_internal_interfaces_http_report_Handler_Report --> n_adx_lite_internal_interfaces_http_respond_Failure
  n_adx_lite_internal_interfaces_http_report_Handler_Report --> n_adx_lite_internal_interfaces_http_respond_PathID
  n_adx_lite_internal_interfaces_http_respond_PathID --> n_adx_lite_internal_interfaces_http_respond_BadRequest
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
| 入口 | `main.build` | cmd/server/main.go:186 | 9 | 1 |
| 入口 | `main.closeAll` | cmd/server/main.go:104 | 0 | 1 |
| 入口 | `main.main` | cmd/worker/main.go:26 | 8 | 0 |
| 入口 | `main.main` | cmd/server/main.go:41 | 6 | 0 |
| 入口 | `main.productionDeps` | cmd/server/main.go:140 | 10 | 1 |
| 路由 | `router.New` | internal/interfaces/http/router/router.go:24 | 7 | 1 |
| 路由 | `router.func@router.go:34` | internal/interfaces/http/router/router.go:34 | 0 | 0 |
| 接口层 | `account.*Handler.Login` | internal/interfaces/http/account/handler.go:46 | 4 | 0 |
| 接口层 | `ad.*Handler.CreateAd` | internal/interfaces/http/ad/handler.go:40 | 5 | 0 |
| 接口层 | `ad.*Handler.GetAd` | internal/interfaces/http/ad/handler.go:77 | 5 | 0 |
| 接口层 | `ad.*Handler.ListAds` | internal/interfaces/http/ad/handler.go:63 | 4 | 0 |
| 接口层 | `ad.*Handler.SetAdStatus` | internal/interfaces/http/ad/handler.go:91 | 6 | 0 |
| 接口层 | `adxv1.*SelectAdRequest.Descriptor` | api/gen/adx/v1/delivery.pb.go:71 | 1 | 0 |
| 接口层 | `adxv1.*SelectAdRequest.GetCity` | api/gen/adx/v1/delivery.pb.go:82 | 0 | 1 |
| 接口层 | `adxv1.*SelectAdRequest.GetDevice` | api/gen/adx/v1/delivery.pb.go:89 | 0 | 1 |
| 接口层 | `adxv1.*SelectAdRequest.GetUserId` | api/gen/adx/v1/delivery.pb.go:75 | 0 | 1 |
| 接口层 | `adxv1.*SelectAdRequest.ProtoMessage` | api/gen/adx/v1/delivery.pb.go:56 | 0 | 0 |
| 接口层 | `adxv1.*SelectAdRequest.ProtoReflect` | api/gen/adx/v1/delivery.pb.go:58 | 0 | 0 |
| 接口层 | `adxv1.*SelectAdRequest.Reset` | api/gen/adx/v1/delivery.pb.go:45 | 0 | 0 |
| 接口层 | `adxv1.*SelectAdRequest.String` | api/gen/adx/v1/delivery.pb.go:52 | 0 | 0 |
| 接口层 | `adxv1.*SelectAdResponse.Descriptor` | api/gen/adx/v1/delivery.pb.go:143 | 1 | 0 |
| 接口层 | `adxv1.*SelectAdResponse.GetAdId` | api/gen/adx/v1/delivery.pb.go:154 | 0 | 0 |
| 接口层 | `adxv1.*SelectAdResponse.GetBidType` | api/gen/adx/v1/delivery.pb.go:189 | 0 | 0 |
| 接口层 | `adxv1.*SelectAdResponse.GetClickUrl` | api/gen/adx/v1/delivery.pb.go:175 | 0 | 0 |
| 接口层 | `adxv1.*SelectAdResponse.GetFilled` | api/gen/adx/v1/delivery.pb.go:147 | 0 | 0 |
| 接口层 | `adxv1.*SelectAdResponse.GetLandingUrl` | api/gen/adx/v1/delivery.pb.go:168 | 0 | 0 |
| 接口层 | `adxv1.*SelectAdResponse.GetPriceFen` | api/gen/adx/v1/delivery.pb.go:182 | 0 | 0 |
| 接口层 | `adxv1.*SelectAdResponse.GetScore` | api/gen/adx/v1/delivery.pb.go:196 | 0 | 0 |
| 接口层 | `adxv1.*SelectAdResponse.GetSkipped` | api/gen/adx/v1/delivery.pb.go:203 | 0 | 0 |
| 接口层 | `adxv1.*SelectAdResponse.GetTitle` | api/gen/adx/v1/delivery.pb.go:161 | 0 | 0 |
| 接口层 | `adxv1.*SelectAdResponse.ProtoMessage` | api/gen/adx/v1/delivery.pb.go:128 | 0 | 0 |
| 接口层 | `adxv1.*SelectAdResponse.ProtoReflect` | api/gen/adx/v1/delivery.pb.go:130 | 0 | 0 |
| 接口层 | `adxv1.*SelectAdResponse.Reset` | api/gen/adx/v1/delivery.pb.go:117 | 0 | 0 |
| 接口层 | `adxv1.*SelectAdResponse.String` | api/gen/adx/v1/delivery.pb.go:124 | 0 | 0 |
| 接口层 | `adxv1.*deliveryServiceClient.SelectAd` | api/gen/adx/v1/delivery_grpc.pb.go:55 | 0 | 0 |
| 接口层 | `adxv1.NewDeliveryServiceClient` | api/gen/adx/v1/delivery_grpc.pb.go:51 | 0 | 0 |
| 接口层 | `adxv1.RegisterDeliveryServiceServer` | api/gen/adx/v1/delivery_grpc.pb.go:98 | 0 | 1 |
| 接口层 | `adxv1.UnimplementedDeliveryServiceServer.SelectAd` | api/gen/adx/v1/delivery_grpc.pb.go:86 | 0 | 0 |
| 接口层 | `delivery.*Handler.Click` | internal/interfaces/http/delivery/handler.go:90 | 2 | 0 |
| 接口层 | `delivery.*Handler.Select` | internal/interfaces/http/delivery/handler.go:46 | 3 | 0 |
| 接口层 | `delivery.WithClock` | internal/interfaces/http/delivery/handler.go:38 | 0 | 0 |
| 接口层 | `interfacesgrpc.*Server.SelectAd` | internal/interfaces/grpc/server.go:51 | 6 | 0 |
| 接口层 | `interfacesgrpc.Listen` | internal/interfaces/grpc/server.go:114 | 0 | 2 |
| 接口层 | `interfacesgrpc.NewServer` | internal/interfaces/grpc/server.go:39 | 0 | 1 |
| 接口层 | `interfacesgrpc.NewServerInstance` | internal/interfaces/grpc/server.go:107 | 1 | 1 |
| 接口层 | `interfacesgrpc.WithClock` | internal/interfaces/grpc/server.go:34 | 0 | 0 |
| 接口层 | `report.*Handler.Report` | internal/interfaces/http/report/handler.go:25 | 4 | 0 |
| 接口层 | `respond.BadRequest` | internal/interfaces/http/respond/respond.go:26 | 0 | 7 |
| 接口层 | `respond.Failure` | internal/interfaces/http/respond/respond.go:33 | 0 | 8 |
| 接口层 | `respond.PathID` | internal/interfaces/http/respond/respond.go:52 | 1 | 3 |
| 中间件 | `middleware.AccountID` | internal/infra/middleware/middleware.go:57 | 0 | 5 |
| 中间件 | `middleware.Auth` | internal/infra/middleware/middleware.go:39 | 1 | 1 |
| 中间件 | `middleware.CORS` | internal/infra/middleware/middleware.go:82 | 0 | 1 |
| 中间件 | `middleware.RequestLog` | internal/infra/middleware/middleware.go:70 | 0 | 1 |
| 接口层 | `account.New` | internal/interfaces/http/account/handler.go:22 | 0 | 1 |
| 接口层 | `ad.New` | internal/interfaces/http/ad/handler.go:21 | 0 | 1 |
| 接口层 | `ad.newAdResponse` | internal/interfaces/http/ad/handler.go:26 | 0 | 4 |
| 接口层 | `adxv1.file_adx_v1_delivery_proto_rawDescGZIP` | api/gen/adx/v1/delivery.pb.go:258 | 0 | 2 |
| 接口层 | `delivery.New` | internal/interfaces/http/delivery/handler.go:26 | 0 | 1 |
| 接口层 | `interfacesgrpc.skippedOf` | internal/interfaces/grpc/server.go:87 | 0 | 1 |

---

<sub>由 go-callflow 生成 · module `adx-lite` · 函数 284 · 调用边 172 · 模块外调用 144</sub>

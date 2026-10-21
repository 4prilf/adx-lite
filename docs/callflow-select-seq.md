# 分层时序：delivery.*Handler.Select

起点 `delivery.*Handler.Select`；泳道按架构角色聚合，序号即调用顺序。

## 分层时序图

```mermaid
sequenceDiagram
  autonumber
  participant L3 as 接口层
  participant L4b as 策略/责任链
  participant L5p as 端口
  participant L6r as 持久化
  participant L6c as 缓存
  participant L7t as 测试替身
  L3->>L4b: appdelivery.*DeliveryService.Select
  L4b->>L5p: appdelivery.Filter.Check
  L4b->>L5p: appdelivery.Filter.Name
  L4b->>L5p: application.BudgetSpender.SpendBudget
  L5p->>L6c: cache.*Client.SpendBudget
  L5p->>L7t: testkit.*Cache.SpendBudget
  L4b->>L5p: application.ClickStore.SaveClick
  L5p->>L6c: cache.*Client.SaveClick
  L4b->>L5p: application.EventPublisher.Publish
  L4b->>L5p: pricing.Pricing.ClickPrice
  L4b->>L5p: pricing.Pricing.ECPM
  L4b->>L5p: pricing.Pricing.ImpressionPrice
  L4b->>L5p: domainad.Repository.ListRunning
  L5p->>L6r: persistencead.*Ads.ListRunning
```

---

<sub>由 go-callflow 生成 · module `adx-lite` · 函数 284 · 调用边 172 · 模块外调用 144</sub>

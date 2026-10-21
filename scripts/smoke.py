"""adx-lite 冒烟测试：注册 → 登录 → 建广告 → 开启 → 投放 → 点击 → 报表。

对着演示档位或完整栈都能跑：

    python scripts/smoke.py                                  # 演示档位（:8081）
    python scripts/smoke.py --base http://127.0.0.1:8080     # 完整栈（MySQL/Redis/Kafka）

两个设计要点：

1. **隔离**：每次用唯一城市（由用户名派生）做定向，这样库里历史广告再多也不会串味。
   冒烟脚本跑在持久的 MySQL 上时，"只投上海"会被上一轮留下的广告顶掉——
   测试的隔离要自己造，不能指望库里只有一条数据。
2. **最终一致**：完整栈里事件走 Kafka 异步落库，报表要轮询而不是立刻断言。
"""

from __future__ import annotations

import argparse
import json
import sys
import time
import urllib.error
import urllib.request


def call(base, method, path, payload=None, token=None, follow=True):
    data = json.dumps(payload).encode("utf-8") if payload is not None else None
    request = urllib.request.Request(base + path, data=data, method=method)
    request.add_header("Content-Type", "application/json")
    if token:
        request.add_header("Authorization", "Bearer " + token)

    opener = urllib.request.build_opener() if follow else urllib.request.build_opener(_NoRedirect)
    try:
        with opener.open(request, timeout=10) as response:
            body = response.read().decode()
            return response.status, (json.loads(body) if body.strip().startswith("{") else body)
    except urllib.error.HTTPError as error:
        body = error.read().decode()
        try:
            return error.code, json.loads(body)
        except json.JSONDecodeError:
            return error.code, body


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    """不跟随重定向：验证点击接口是否返回 302 本身就是一个断言。"""

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def fail(message):
    print(f"   ✗ {message}")
    return 1


def main():
    parser = argparse.ArgumentParser(description="adx-lite 冒烟测试")
    parser.add_argument("--base", default="http://127.0.0.1:8081", help="服务地址")
    parser.add_argument("--username", default="smoke_user", help="测试账号")
    parser.add_argument("--password", default="smoke123456", help="测试密码")
    args = parser.parse_args()
    base = args.base
    # 每次运行独占一个城市：库里历史数据再多也不会互相干扰。
    city = "测试-" + args.username
    foreign_city = city + "-外地"

    print(f"1) health 检查：{base}")
    status, body = call(base, "GET", "/health")
    print(f"   {status} {body}")
    if status != 200:
        print("   服务没起来：演示档位用 make mem；完整栈用 docker compose up -d")
        return 1

    print("2) 注册（已存在时忽略 409）")
    status, body = call(base, "POST", "/api/v1/accounts",
                        {"username": args.username, "password": args.password})
    print(f"   {status} {body if status == 201 else '(已存在，继续)'}")

    print("3) 登录拿 JWT")
    status, body = call(base, "POST", "/api/v1/sessions",
                        {"username": args.username, "password": args.password})
    if status != 200:
        return fail(f"登录失败：{status} {body}")
    token = body["access_token"]
    print(f"   {status} token 长度={len(token)} 有效期={body.get('expires_in')}s")

    print(f"4) 建广告（CPC 出价 200 分 / 日预算 100 元 / 只投「{city}」，状态 draft）")
    status, ad = call(base, "POST", "/api/v1/ads", {
        "title": "春季拉新",
        "landing_url": "https://example.com/promo",
        "bid_type": "cpc",
        "bid_fen": 200,
        "daily_budget_fen": 10000,
        "cities": [city],
    }, token=token)
    if status != 201:
        return fail(f"建广告失败：{status} {ad}")
    ad_id = ad["id"]
    print(f"   {status} ad_id={ad_id} status={ad['status']}")

    print("5) 草稿态不应该被投出来")
    status, body = call(base, "POST", "/api/v1/delivery/select",
                        {"user_id": 1001, "city": city, "device": "ios"})
    print(f"   {status} filled={body.get('filled')}")
    if body.get("filled"):
        return fail(f"草稿广告被投出来了（返回 ad_id={body.get('ad_id')}），检查 status 过滤")

    print("6) 开启广告")
    status, body = call(base, "POST", f"/api/v1/ads/{ad_id}/status", {"status": "running"}, token=token)
    print(f"   {status} status={body.get('status')}")

    print("7) 投放（定向城市命中，且必须是刚建的那条）")
    status, plan = call(base, "POST", "/api/v1/delivery/select",
                        {"user_id": 1001, "city": city, "device": "ios"})
    print(f"   {status} filled={plan.get('filled')} ad_id={plan.get('ad_id')} "
          f"score={plan.get('score')} price={plan.get('price_fen')} charge={plan.get('charge_fen')}")
    if not plan.get("filled"):
        return fail("没有投出广告")
    if plan.get("ad_id") != ad_id:
        return fail(f"投出的不是自己的广告（期望 {ad_id}，实际 {plan.get('ad_id')}）")
    click_url = plan["click_url"]

    print("8) 投放（非定向城市，应被地域拦下并给出原因）")
    status, plan_other = call(base, "POST", "/api/v1/delivery/select",
                              {"user_id": 1002, "city": foreign_city, "device": "ios"})
    print(f"   {status} filled={plan_other.get('filled')} skipped={plan_other.get('skipped')}")
    if plan_other.get("filled"):
        return fail("地域定向失效，非定向城市也投出了广告")

    print("9) 点击（应 302 跳转，不跟随）")
    status, _ = call(base, "GET", click_url, follow=False)
    print(f"   {status}（期望 302）")
    if status != 302:
        return fail("点击没有 302：凭证可能没存进 Redis，或读取方式不对")

    print("10) 重复点同一个凭证（幂等：事件 ID 由 click_id 派生 + Redis 原子标记 → 只计一次费）")
    status, _ = call(base, "GET", click_url, follow=False)
    print(f"   {status}")

    print("11) 报表（曝光 ≥1 / 点击 1（重复点击被幂等去重）/ 消耗 = 200 分）")
    # 完整栈里事件异步落库，报表是最终一致的：轮询最多 8 秒。
    report = {}
    for _ in range(16):
        status, report = call(base, "GET", f"/api/v1/ads/{ad_id}/report", token=token)
        if status == 200 and report.get("impressions", 0) > 0:
            break
        time.sleep(0.5)
    print(f"   {status} {report}")
    if status != 200:
        return fail("报表接口报错")
    if report.get("impressions", 0) < 1:
        return fail("曝光事件没有落库：检查 Kafka 消费者是否拿到分区（kafka-init 是否执行）")
    # 同一个凭证点两次：第二次被 Redis 侧的原子幂等标记拦下（不扣钱、不发事件），
    # 且事件 ID 由 click_id 派生，所以落库也只算一次点击、消耗也只算一次。
    if report.get("clicks", 0) != 1:
        return fail(f"重复点击应被幂等去重（期望 clicks=1，实际 {report.get('clicks')}）")
    if report.get("cost_fen", 0) != 200:
        return fail(f"重复点击不应重复计费（期望 cost_fen=200，实际 {report.get('cost_fen')}）")

    print("12) 越权检查（另一个账号读这条广告的报表，应 403）")
    call(base, "POST", "/api/v1/accounts", {"username": args.username + "_other", "password": args.password})
    status, other = call(base, "POST", "/api/v1/sessions",
                         {"username": args.username + "_other", "password": args.password})
    if status != 200:
        return fail(f"另一个账号登录失败：{status}")
    status, body = call(base, "GET", f"/api/v1/ads/{ad_id}/report", token=other["access_token"])
    print(f"   {status} {body}")
    if status != 403:
        return fail(f"越权没有被拦（期望 403，实际 {status}）")

    print("\n冒烟完成 ✅")
    return 0


if __name__ == "__main__":
    sys.exit(main())

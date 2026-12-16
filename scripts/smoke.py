#!/usr/bin/env python3
"""End-to-end smoke test for the account + ledger API.

Usage:
  python3 scripts/smoke.py [base_url] [session_token]

Without a token the script uses the first-run setup on a fresh instance, or
SMOKE_EMAIL / SMOKE_PASSWORD on an initialized instance. It creates throwaway
data, verifies posting idempotency, budget semantics and the forecast.
"""
import json
import os
import sys
import time
import urllib.error
import urllib.request
import uuid

BASE = sys.argv[1] if len(sys.argv) > 1 else "http://localhost:8080/api/v1"
TOKEN = sys.argv[2] if len(sys.argv) > 2 else os.environ.get("API_TOKEN", "")


def call(method, path, body=None, auth=True):
    data = json.dumps(body).encode() if body is not None else None
    headers = {"Content-Type": "application/json"}
    if auth and TOKEN:
        headers["Authorization"] = "Bearer " + TOKEN
    req = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
    started = time.perf_counter()
    try:
        with urllib.request.urlopen(req, timeout=10) as res:
            raw = res.read().decode()
            return res.status, (json.loads(raw) if raw else None), (time.perf_counter() - started) * 1000
    except urllib.error.HTTPError as err:
        return err.code, json.loads(err.read().decode() or "{}"), (time.perf_counter() - started) * 1000


def authenticate():
    global TOKEN
    if TOKEN:
        return
    status, state, _ = call("GET", "/setup/status", auth=False)
    assert status == 200, (status, state)
    email = os.environ.get("SMOKE_EMAIL") or "smoke-admin-%s@local" % uuid.uuid4().hex[:8]
    password = os.environ.get("SMOKE_PASSWORD") or "smoke-password-123"
    if state.get("needs_setup"):
        status, body, _ = call("POST", "/setup", {
            "email": email, "password": password, "display_name": "Smoke Admin",
            "ledger_name": "冒烟账本", "base_currency": "CNY", "timezone": "Asia/Shanghai",
        }, auth=False)
        assert status == 201, (status, body)
        TOKEN = body["token"]
        print("initialized administrator", email, file=sys.stderr)
        return
    if not os.environ.get("SMOKE_EMAIL"):
        print("实例已初始化：请传入会话令牌，或设置 SMOKE_EMAIL / SMOKE_PASSWORD。", file=sys.stderr)
        sys.exit(2)
    status, body, _ = call("POST", "/auth/login", {"email": email, "password": password}, auth=False)
    assert status == 200, (status, body)
    TOKEN = body["token"]


def main():
    authenticate()
    suffix = uuid.uuid4().hex[:8]
    today = time.strftime("%Y-%m-%d")

    _, ledger, _ = call("GET", "/ledger")
    currency = ledger["base_currency"]

    status, account, _ = call("POST", "/accounts", {
        "name": "冒烟账户-" + suffix, "type": "bank", "currency_code": currency,
        "opening_balance_minor": 100000,
    })
    assert status == 201, (status, account)

    _, categories, _ = call("GET", "/categories?kind=expense")
    parent = categories["data"][0]["id"]
    status, category, _ = call("POST", "/categories", {
        "name": "冒烟分类-" + suffix, "kind": "expense", "parent_id": parent,
    })
    assert status == 201, (status, category)

    status, expense, _ = call("POST", "/transactions", {
        "kind": "expense", "account_id": account["id"], "amount_minor": 1234,
        "category_id": category["id"], "occurred_on": today,
    })
    assert status == 201, (status, expense)

    status, sub, _ = call("POST", "/subscriptions", {
        "name": "冒烟订阅-" + suffix, "category_id": category["id"],
        "account_id": account["id"], "currency_code": currency, "amount_minor": 2100,
        "cycle_unit": "month", "cycle_interval": 1, "anchor_date": today,
        "auto_renew": True,
    })
    assert status == 201, (status, sub)

    _, occurrences, _ = call("GET", "/occurrences?source_id=" + sub["id"])
    occurrence = occurrences["data"][0]

    _, first, first_ms = call("POST", "/occurrences/%s/post" % occurrence["id"], {})
    _, second, second_ms = call("POST", "/occurrences/%s/post" % occurrence["id"], {})
    assert first["created"] is True, first
    assert second["created"] is False, second
    assert first["transaction"]["id"] == second["transaction"]["id"], "posting is not idempotent"

    status, budget, _ = call("POST", "/budgets", {
        "period": "month", "scope": "category", "category_id": category["id"],
        "amount_minor": 5000, "start_month": today[:7],
    })
    assert status == 201, (status, budget)
    _, usage, _ = call("GET", "/budgets/usage?month=" + today[:7])
    mine = [u for u in usage["data"] if u["budget_id"] == budget["id"]][0]
    # 1234 manual expense + 2100 posted subscription, both in the same category.
    assert mine["spent_minor"] == 3334, mine

    _, summary, summary_ms = call("GET", "/reports/summary?from=%s-01&to=%s-31" % (today[:7], today[:7]))
    _, forecast, forecast_ms = call("GET", "/reports/subscriptions/forecast?months=12")
    _, accounts, _ = call("GET", "/accounts")
    balance = [a for a in accounts["data"] if a["id"] == account["id"]][0]["balance_minor"]

    print(json.dumps({
        "base_currency": currency,
        "account_balance_minor": balance,
        "budget_spent_minor": mine["spent_minor"],
        "budget_ratio": mine["used_ratio"],
        "post_first_created": first["created"],
        "post_second_created": second["created"],
        "same_transaction": first["transaction"]["id"] == second["transaction"]["id"],
        "summary_rows": len(summary["data"]),
        "forecast_months": len(forecast["months"]),
        "latency_ms": {
            "post_first": round(first_ms, 2),
            "post_second": round(second_ms, 2),
            "summary": round(summary_ms, 2),
            "forecast": round(forecast_ms, 2),
        },
    }, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()

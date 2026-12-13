#!/usr/bin/env python3
import csv
import io
import json
import os
import secrets
from concurrent.futures import ThreadPoolExecutor
from decimal import Decimal
from pathlib import Path
from urllib.error import HTTPError
from urllib.request import Request, urlopen


BASE = os.getenv("API_URL", "http://127.0.0.1:8080").rstrip("/")
DECEMBER = "?from=2026-12-01&to=2026-12-31"
CSV_FILE = Path(__file__).resolve().parent.parent / "examples" / "december.csv"


def call(path, method="GET", data=None, token=None, key=None):
    headers = {}
    body = None
    if token:
        headers["Authorization"] = f"Bearer {token}"
    if key:
        headers["Idempotency-Key"] = key
    if isinstance(data, bytes):
        body = data
        headers["Content-Type"] = "text/csv"
    elif data is not None:
        body = json.dumps(data).encode()
        headers["Content-Type"] = "application/json"
    request = Request(BASE + path, data=body, headers=headers, method=method)
    try:
        response = urlopen(request, timeout=12)
    except HTTPError as error:
        response = error
    with response:
        payload = response.read().decode()
        if response.headers.get_content_type() == "application/json":
            payload = json.loads(payload)
        return response.status, payload


def expect(result, status):
    actual, body = result
    assert actual == status, (status, actual, body)
    if status >= 400:
        assert body["request_id"] and body["error"]["code"], body
    return body


def new_user():
    credentials = {"email": f"demo-{secrets.token_hex(8)}@example.test", "password": secrets.token_urlsafe(25)}
    expect(call("/api/auth/register", "POST", credentials), 201)
    return expect(call("/api/auth/login", "POST", credentials), 200)["access_token"]


def run():
    assert expect(call("/ping"), 200) == "pong"
    expect(call("/api/budgets"), 401)
    expect(call("/api/auth/login", "POST", {"email":"wrong@example.test","password":"long-incorrect-password"}), 401)
    token, other = new_user(), new_user()

    def budget(limit, owner=token):
        return call("/api/budgets", "POST", {"month":"2026-12","category":"Транспорт","limit":limit}, owner)

    def budgets(month="", owner=token):
        query = "?month=" + month if month else ""
        return expect(call("/api/budgets" + query, token=owner), 200)

    def expense(amount, key, day="2026-12-02", owner=token):
        return call("/api/transactions", "POST",
                    {"date":day,"category":" ТРАНСПОРТ ","amount":amount,"description":"Абонемент или поездка"}, owner, key)

    def report(owner=token):
        return expect(call("/api/reports/summary" + DECEMBER, token=owner), 200)

    assert budgets() == budgets() == []
    expect(budget("3000.00"), 201)
    expected = [{"month": "2026-12", "category": "Транспорт", "limit": "3000.00"}]
    assert budgets() == budgets() == expected
    assert budgets("2026-12") == budgets("2026-12") == expected
    assert budgets("2026-11") == budgets("2026-11") == []
    expect(budget("100", other), 201)
    assert budgets(owner=other)[0]["limit"] == "100.00"
    assert budgets() == expected
    print("Бюджеты двух аккаунтов проверены за декабрь и за всё время.", flush=True)
    expect(expense("2240.00", "base", "2026-12-01"), 201)
    initial = report()
    assert initial["categories"][0]["remaining"] == "760.00", initial
    assert report() == initial
    print("Бюджет 3000.00 ₽, расходы 2240.00 ₽, остаток 760.00 ₽.", flush=True)

    keys = ["purchase-a", "purchase-b"]
    with ThreadPoolExecutor(max_workers=2) as pool:
        candidates = list(pool.map(lambda key: expense("500.00", key), keys))
    assert sorted(code for code, _ in candidates) == [201, 409], candidates
    index = 0 if candidates[0][0] == 201 else 1
    saved = expect(candidates[index], 201)
    rejected = expect(candidates[1 - index], 409)["error"]
    assert rejected["code"] == "BUDGET_EXCEEDED" and rejected["remaining"] == "260.00", rejected
    assert report()["categories"][0]["used_percent"] == 91.33, report()
    print("Два запроса по 500.00 ₽ → HTTP 201 и 409. Итог 2740.00 ₽, использовано 91,33%.", flush=True)

    assert expect(expense("500.00", keys[index]), 200)["id"] == saved["id"]
    expect(expense("400.00", keys[index]), 409)
    assert len(expect(call("/api/transactions" + DECEMBER, token=token), 200)) == 2
    print("Повтор с тем же ключом вернул исходный ID. В списке осталось две покупки.", flush=True)

    assert expect(budget("2700"), 409)["error"]["code"] == "BUDGET_BELOW_SPENT"
    assert budgets()[0]["limit"] == budgets("2026-12")[0]["limit"] == "3000.00"
    expect(budget("3500"), 200)
    assert budgets()[0]["limit"] == budgets("2026-12")[0]["limit"] == "3500.00"
    assert report()["categories"][0]["used_percent"] == 78.29
    expect(budget("3000"), 200)
    assert budgets("2026-12") == budgets() == expected
    assert budgets("2026-12", other)[0]["limit"] == "100.00"

    expect(expense("1", "base", owner=other), 201)
    assert report(other)["total"] == "1.00"
    assert len(expect(call("/api/transactions", token=other), 200)) == 1
    other_csv = expect(call("/api/transactions/export.csv" + DECEMBER, token=other), 200)
    assert [row["amount"] for row in csv.DictReader(io.StringIO(other_csv))] == ["1.00"]
    assert report()["total"] == "2740.00"

    file = CSV_FILE.read_bytes()
    import_path = "/api/transactions/import.csv"
    malformed = file + b'2026-12-17,"broken'
    expect(call(import_path, "POST", malformed, token, "broken-file"), 400)
    assert report()["total"] == "2740.00"
    imported = expect(call(import_path, "POST", file, token, "december-demo"), 200)
    assert (imported["read"], imported["added"], imported["replayed"], imported["rejected"]) == (3,1,0,2), imported
    assert [(row["row"],row["error"]["code"]) for row in imported["errors"]] == [
        (2,"INVALID_ARGUMENT"),(3,"BUDGET_EXCEEDED")], imported
    again = expect(call(import_path, "POST", file, token, "december-demo"), 200)
    assert (again["added"], again["replayed"], again["rejected"]) == (0,1,2), again
    assert expect(call(import_path, "POST", file + b"\n", token, "december-demo"), 409)["error"]["code"] == "IDEMPOTENCY_CONFLICT"
    print("CSV → 1 добавлена, 2 отклонены. Повтор → 0 добавлено, 1 ранее проведена.", flush=True)

    final = report()
    assert final["categories"][0]["used_percent"] == 100 and final["total"] == "3000.00", final
    exported = expect(call("/api/transactions/export.csv" + DECEMBER, token=token), 200)
    rows = list(csv.DictReader(io.StringIO(exported)))
    assert len(rows) == 3 and sum(Decimal(row["amount"]) for row in rows) == Decimal(final["total"]), rows
    assert any(row["description"] == "Билет, метро" for row in rows)
    expect(call("/api/reports/summary?from=2026-12-31&to=2026-12-01", token=token), 400)
    print("Итог 3000.00 ₽, три покупки, 100% бюджета. CSV выгрузка совпала с отчётом.", flush=True)
    print("Проверены: авторизация, изоляция пользователей, пересчёт кеша, конфликт, повтор и экспорт.", flush=True)


if __name__ == "__main__":
    run()

#!/usr/bin/env python3
"""Проверка двух сервисов через HTTP, включая перезапуск Ledger."""

import json
import os
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
from datetime import date
from decimal import Decimal


ROOT = Path(__file__).resolve().parents[1]
HTTP = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def free_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def request(base, method, path, expected=200, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(
        base + path, data=data, method=method,
        headers={"Content-Type": "application/json"},
    )
    try:
        response = HTTP.open(req, timeout=3)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        text = response.read().decode()
        statuses = (expected,) if isinstance(expected, int) else expected
        if response.code not in statuses:
            raise AssertionError(f"{method} {path}: got {response.code} {text}, expected {expected}")
        return text if path == "/ping" else json.loads(text, parse_float=Decimal)


def wait_ready(base, process):
    deadline = time.monotonic() + 15
    while time.monotonic() < deadline:
        if process.poll() is not None:
            raise RuntimeError(f"service exited with code {process.returncode}")
        try:
            if request(base, "GET", "/ready") == {"status": "ok"}:
                return
        except (OSError, AssertionError):
            pass
        time.sleep(0.1)
    raise RuntimeError("service did not become ready")


def stop(process):
    if process is None or process.poll() is not None:
        return
    process.terminate()
    try:
        process.wait(timeout=12)
    except subprocess.TimeoutExpired:
        process.kill()
        process.wait()
        raise RuntimeError("service failed to shut down gracefully")


def verify_api(base, category, today):
    assert request(base, "GET", "/ping") == "pong"
    assert request(base, "GET", "/ready") == {"status": "ok"}
    for limit in (500, 1000):
        request(base, "POST", "/api/budgets", 201, {"category": category, "limit": limit})
    budgets = request(base, "GET", "/api/budgets")
    saved = [b for b in budgets if b["category"] == category]
    assert len(saved) == 1 and saved[0]["limit"] == 1000, saved

    entry = {"category": category, "description": "smoke test", "date": today}
    tx = request(base, "POST", "/api/transactions", 201, dict(entry, amount=600))
    assert tx["id"] > 0, tx
    error = request(base, "POST", "/api/transactions", 409, dict(entry, amount=500))
    assert error == {"error": "budget exceeded"}, error
    request(base, "POST", "/api/transactions", 400, dict(entry, amount=0))
    summary = request(base, "POST", "/api/transactions/bulk?workers=4", 200, [
        dict(entry, amount=100), dict(entry, amount=1, date="2026-02-30"),
    ])
    assert summary["accepted"] == 1 and summary["rejected"] == 1, summary
    assert len(summary["errors"]) == 1 and summary["errors"][0]["index"] == 1, summary

    rows = request(base, "GET", "/api/transactions")
    saved_rows = [row for row in rows if row["category"] == category]
    assert len(saved_rows) == 2 and saved_rows[1]["id"] == tx["id"], saved_rows
    assert sum(row["amount"] for row in saved_rows) == 700, saved_rows

    report_path = f"/api/reports/summary?from={today}&to={today}"
    report = request(base, "GET", report_path)
    assert report == request(base, "GET", report_path), report
    totals = {item["category"]: item["amount"] for item in report["by_category"]}
    assert totals[category] == 700, totals
    print(f"PASS: budget, HTTP 400/409, mixed bulk, report: 700.00 ({category})")
    return budgets, rows, report_path, report


def main():
    category = f"smoke-{time.time_ns()}"
    today = date.today().isoformat()
    api_url = os.environ.get("API_URL")
    if api_url:
        verify_api(api_url.rstrip("/"), category, today)
        return

    ledger = gateway = None
    ledger_port, gateway_port = free_port(), free_port()
    while gateway_port == ledger_port:
        gateway_port = free_port()
    gateway_base = f"http://127.0.0.1:{gateway_port}"
    env = os.environ.copy()
    env.update({
        "LEDGER_LISTEN_ADDR": f"127.0.0.1:{ledger_port}",
        "LEDGER_ADDR": f"127.0.0.1:{ledger_port}",
        "GATEWAY_ADDR": f"127.0.0.1:{gateway_port}",
        "REDIS_DB": env.get("SMOKE_REDIS_DB", "15"),
    })
    with tempfile.TemporaryDirectory(prefix="cashcraft-smoke-") as tmp:
        ledger_log = Path(tmp) / "ledger.log"
        gateway_log = Path(tmp) / "gateway.log"
        with ledger_log.open("w") as ledger_output, gateway_log.open("w") as gateway_output:
            def start(name, output):
                return subprocess.Popen(
                    [str(ROOT / ".bin" / name)], cwd=ROOT, env=env,
                    stdout=output, stderr=subprocess.STDOUT,
                )

            try:
                ledger = start("ledger", ledger_output)
                gateway = start("gateway", gateway_output)
                wait_ready(gateway_base, gateway)
                budgets, rows, report_path, report = verify_api(gateway_base, category, today)
                logs = ledger_log.read_text()
                assert "cache=miss" in logs and "cache=hit" in logs, logs
                print("PASS: Ledger report cache miss -> hit")

                stop(ledger)
                assert ledger.returncode == 0, ledger.returncode
                assert request(gateway_base, "GET", "/ping") == "pong"
                request(gateway_base, "GET", "/ready", 503)
                request(gateway_base, "GET", "/api/budgets", (500, 504))
                ledger = start("ledger", ledger_output)
                wait_ready(gateway_base, gateway)
                assert request(gateway_base, "GET", "/api/budgets") == budgets
                assert request(gateway_base, "GET", "/api/transactions") == rows
                assert request(gateway_base, "GET", report_path) == report
                print("PASS: Gateway readiness, gRPC reconnection, data retained after Ledger restart")

                stop(gateway)
                assert gateway.returncode == 0, gateway.returncode
                gateway = start("gateway", gateway_output)
                wait_ready(gateway_base, gateway)
                assert request(gateway_base, "GET", "/api/budgets") == budgets
                assert request(gateway_base, "GET", "/api/transactions") == rows
                print("PASS: data retained after Gateway restart")
            except Exception:
                print("Ledger log:\n" + ledger_log.read_text(), file=sys.stderr)
                print("Gateway log:\n" + gateway_log.read_text(), file=sys.stderr)
                raise
            finally:
                try:
                    stop(gateway)
                finally:
                    stop(ledger)


if __name__ == "__main__":
    main()

#!/usr/bin/env python3
"""Benchmark a published Brain function on a local development stack."""
import argparse
import collections
import concurrent.futures
import http.client
import json
import math
import os
import re
import sqlite3
from pathlib import Path
import sys
import threading
import time
from urllib.parse import urlsplit


def percentile(values, fraction):
    if not values:
        return None
    return round(sorted(values)[max(0, math.ceil(len(values) * fraction) - 1)], 3)


def latency(values):
    if not values:
        return {"samples": 0}
    return {"samples": len(values), "min_ms": round(min(values), 3),
            "mean_ms": round(sum(values) / len(values), 3),
            "p50_ms": percentile(values, .50), "p95_ms": percentile(values, .95),
            "p99_ms": percentile(values, .99), "max_ms": round(max(values), 3)}


def endpoint(url):
    u = urlsplit(url)
    if (u.scheme != "http" or u.hostname not in ("127.0.0.1", "localhost", "::1")
            or u.username or u.password or u.fragment or not u.path):
        raise ValueError("use a local http:// URL with a function path")
    return u.hostname, u.port or 80, u.path + ("?" + u.query if u.query else "")


def request(conn, method, path, body, headers):
    started = time.perf_counter()
    try:
        conn.request(method, path, body=body, headers=headers)
        response = conn.getresponse()
        response.read()
        return str(response.status), (time.perf_counter() - started) * 1000
    except (OSError, http.client.HTTPException):
        conn.close()
        return "transport_error", (time.perf_counter() - started) * 1000


METRIC = "brain_cortex_function_stage_duration_seconds"
MODES = ("cold neuron execution", "warm neuron execution")


def scrape(host, port, token, timeout):
    if not token:
        return None
    conn = http.client.HTTPConnection(host, port, timeout=timeout)
    try:
        conn.request("GET", "/_system/metrics", headers={"Authorization": "Bearer " + token})
        response = conn.getresponse()
        if response.status != 200:
            raise RuntimeError("metrics endpoint returned HTTP %s" % response.status)
        lines = response.read().decode("utf-8").splitlines()
    finally:
        conn.close()
    result = {}
    for line in lines:
        match = re.fullmatch(re.escape(METRIC) + r'_(count|sum)\{stage="(cold neuron execution|warm neuron execution)"\}\s+(\S+)', line)
        if match:
            kind, mode, value = match.groups()
            result[(mode, kind)] = float(value)
    return result


def metric_delta(before, after):
    if before is None or after is None:
        return None
    result = {}
    for mode in MODES:
        count = after.get((mode, "count"), 0) - before.get((mode, "count"), 0)
        seconds = after.get((mode, "sum"), 0) - before.get((mode, "sum"), 0)
        if count < 0 or seconds < -1e-9:
            raise RuntimeError("metrics decreased; Brain may have restarted")
        result[mode] = {"count": int(count), "mean_neuron_ms": round(seconds * 1000 / count, 3) if count else None}
    total = sum(v["count"] for v in result.values())
    result["profiled_successes"] = total
    result["warm_hit_rate_percent"] = round(100 * result[MODES[1]]["count"] / total, 2) if total else None
    return result


def log_watermark(path):
    if not path.is_file():
        return None
    with sqlite3.connect(path.resolve().as_uri() + "?mode=ro", uri=True, timeout=5) as db:
        return db.execute("SELECT COALESCE(MAX(sequence),0) FROM function_logs").fetchone()[0]


def log_report(path, watermark, project, name):
    if watermark is None:
        return None
    with sqlite3.connect(path.resolve().as_uri() + "?mode=ro", uri=True, timeout=5) as db:
        rows = db.execute(
            "SELECT record_json FROM function_logs WHERE sequence>? AND project_id=? AND name=? ORDER BY sequence",
            (watermark, project, name)).fetchall()
    groups = {"warm": [], "cold": [], "unprofiled": []}
    stage_values = collections.defaultdict(list)
    for (record,) in rows:
        log = json.loads(record)
        if log.get("status") != "success":
            continue
        steps = {step["name"]: step for step in log.get("steps", [])}
        mode = "warm" if "warm sandbox hit" in steps else ("cold" if "sandbox startup" in steps else "unprofiled")
        ms = log["duration_ns"] / 1e6 if "duration_ns" in log else log["duration_ms"]
        groups[mode].append(ms)
        for stage in ("sandbox execution", "cortex queue wait", "cortex assignment", "warm pool lookup and wait", "sandbox startup", "sandbox invocation"):
            if stage in steps:
                step = steps[stage]
                stage_values[stage].append(step["duration_ns"] / 1e6 if "duration_ns" in step else step["duration_ms"])
    profiled = len(groups["warm"]) + len(groups["cold"])
    return {"matching_records": len(rows), "profiled_successes": profiled,
            "warm_hit_rate_percent": round(100 * len(groups["warm"]) / profiled, 2) if profiled else None,
            "function_log_latency_by_mode": {mode: latency(values) for mode, values in groups.items()},
            "stage_latency": {stage: latency(values) for stage, values in stage_values.items()}}


def run(args):
    url = args.url or ("http://127.0.0.1:18082/%s/admin/functions" % args.project if args.draft_source else "http://127.0.0.1:18082/%s/functions/%s" % (args.project, args.name))
    host, port, path = endpoint(url)
    metric_host, metric_port, _ = endpoint(args.metrics_url or url)
    token = os.environ.get("BRAIN_METRICS_TOKEN")
    bearer = os.environ.get("BRAIN_BENCH_USER_TOKEN")
    headers = {"Accept": "application/json"}
    if bearer:
        headers["Authorization"] = "Bearer " + bearer
    body = None
    if args.method != "GET":
        body = json.dumps(json.loads(args.data)).encode()
        headers["Content-Type"] = "application/json"
    if args.draft_source:
        operator_token = os.environ.get("BRAIN_BENCH_OPERATOR_TOKEN")
        if not operator_token:
            raise ValueError("draft benchmarking requires BRAIN_BENCH_OPERATOR_TOKEN")
        with open(args.draft_source, encoding="utf-8") as file:
            source = file.read()
        body = json.dumps({"operation": "functions.run", "project_id": args.project, "name": args.name, "source": source, "input": json.loads(args.data)}).encode()
        headers["Authorization"] = "Bearer " + operator_token
        headers["Content-Type"] = "application/json"
        args.method = "POST"
    conn = http.client.HTTPConnection(host, port, timeout=args.timeout)
    try:
        # A preflight call is always excluded from measured results.
        status, _ = request(conn, args.method, path, body, headers)
        if not status.startswith("2"):
            raise RuntimeError("preflight failed (%s); publish the function, check its method and permissions" % status)
        for _ in range(args.warmup):
            time.sleep(args.warmup_delay)
            status, _ = request(conn, args.method, path, body, headers)
            if not status.startswith("2"):
                raise RuntimeError("warmup failed (%s)" % status)
    finally:
        conn.close()
    time.sleep(args.warmup_delay)
    before = scrape(metric_host, metric_port, token, args.timeout)
    log_path = Path(args.log_db)
    log_warning = None
    try:
        watermark = log_watermark(log_path)
    except (OSError, sqlite3.Error) as error:
        watermark = None
        log_warning = str(error)
    lock = threading.Lock()
    next_index = 0
    start = time.perf_counter()

    def worker():
        nonlocal next_index
        local = []
        conn = http.client.HTTPConnection(host, port, timeout=args.timeout)
        try:
            while True:
                with lock:
                    i = next_index
                    next_index += 1
                if i >= args.requests:
                    break
                if args.rate:
                    remaining = start + i / args.rate - time.perf_counter()
                    if remaining > 0:
                        time.sleep(remaining)
                local.append(request(conn, args.method, path, body, headers))
        finally:
            conn.close()
        return local

    with concurrent.futures.ThreadPoolExecutor(max_workers=args.concurrency) as executor:
        futures = [executor.submit(worker) for _ in range(args.concurrency)]
        rows = [row for future in futures for row in future.result()]
    elapsed = time.perf_counter() - start
    after = scrape(metric_host, metric_port, token, args.timeout)
    successes = [ms for status, ms in rows if status.startswith("2")]
    metrics = metric_delta(before, after)
    result = {
        "requests": len(rows), "concurrency": args.concurrency,
        "target_requests_per_second": args.rate or None,
        "excluded_warmup_requests": args.warmup + 1,
        "elapsed_seconds": round(elapsed, 3),
        "requests_per_second": round(len(rows) / elapsed, 2),
        "successful_requests_per_second": round(len(successes) / elapsed, 2),
        "successes": len(successes), "failures": len(rows) - len(successes),
        "status_counts": dict(sorted(collections.Counter(status for status, _ in rows).items())),
        "http_success_latency": latency(successes),
        "http_all_attempt_latency": latency([ms for _, ms in rows]),
        "neuron_metrics": metrics,
    }
    try:
        result["local_function_logs"] = log_report(log_path, watermark, args.project, args.name)
    except (OSError, sqlite3.Error, ValueError, KeyError) as error:
        result["local_function_logs"] = None
        log_warning = str(error)
    if log_warning:
        result["log_warning"] = "local log analysis unavailable: " + log_warning
    elif result["local_function_logs"] is not None and result["local_function_logs"]["matching_records"] != len(rows):
        result["log_warning"] = "matching local logs differ from request count; check project ID, concurrent traffic or log persistence"
    if metrics is None:
        result["metrics_warning"] = "set BRAIN_METRICS_TOKEN in both Brain and benchmark environments for warm/cold counts"
    elif metrics["profiled_successes"] != len(successes):
        result["metrics_warning"] = "cluster-wide profiled successes differ from HTTP successes; check unrelated traffic, missing profiles or host failures"
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", help="override default local function or draft endpoint")
    parser.add_argument("--project", default="local-demo")
    parser.add_argument("--name", default="hello")
    parser.add_argument("--draft-source", help="read unchanged local module source and run authenticated operator draft tests")
    parser.add_argument("--metrics-url", help="optional Brain metrics origin, if testing through the admin proxy")
    parser.add_argument("--method", choices=("GET", "POST", "PUT", "PATCH"), default="GET")
    parser.add_argument("--data", default="null", help="JSON body for non-GET methods")
    parser.add_argument("--requests", type=int, default=1000)
    parser.add_argument("--concurrency", type=int, default=10)
    parser.add_argument("--rate", type=float, default=0, help="aggregate target requests/sec; 0 means unpaced")
    parser.add_argument("--warmup", type=int, default=20)
    parser.add_argument("--warmup-delay", type=float, default=.2)
    parser.add_argument("--timeout", type=float, default=20)
    parser.add_argument("--output", help="optional JSON report path")
    parser.add_argument("--log-db", default=".local/function-logs.sqlite", help="local Brain log database for read-only per-stage statistics")
    args = parser.parse_args()
    if (not 1 <= args.requests <= 100000 or not 1 <= args.concurrency <= 128
            or not 0 <= args.warmup <= 10000 or not math.isfinite(args.rate) or args.rate < 0
            or not math.isfinite(args.warmup_delay) or args.warmup_delay < 0
            or not math.isfinite(args.timeout) or args.timeout <= 0):
        parser.error("invalid request, concurrency, rate, warmup or timeout settings")
    try:
        result = run(args)
        encoded = json.dumps(result, indent=2)
        print(encoded)
        if args.output:
            with open(args.output, "w", encoding="utf-8") as file:
                file.write(encoded + "\n")
        return 1 if result["failures"] else 0
    except (ValueError, RuntimeError, OSError, http.client.HTTPException) as error:
        print("benchmark failed: " + str(error), file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())

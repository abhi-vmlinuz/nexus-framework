#!/usr/bin/env python3
"""
scripts/export-bundle.py - Self-describing evidence bundle for a Nexus event.

Collects everything a college, a sponsor or a support engineer needs to
interpret one event, into nexus-export-<event>-<date>/:

  manifest.json                    contents, versions, time range, hashes
  events/events.jsonl              raw engine event log (source of truth)
  events/events.csv                same events, flattened for spreadsheets
  metrics/session_latency.csv      Prometheus recording rules (if reachable)
  metrics/peak_concurrency.csv
  metrics/vpn_pool.csv
  metrics/pod_hours_by_challenge.csv   needs per-pod series (phase T2) - see NOTES
  dashboards/                     Grafana PNG exports are manual - see NOTES
  report/report.pdf + report.csv   from scripts/event-report.py

Usage (on the engine host):
    python3 scripts/export-bundle.py --event euphoria-2027
    python3 scripts/export-bundle.py --events /var/lib/nexus/events.jsonl \\
        --prom-url http://127.0.0.1:9090 --out-dir /tmp

Stdlib only. Missing inputs are recorded in the manifest, never fatal.
"""

import argparse
import csv
import hashlib
import json
import os
import platform
import shutil
import subprocess
import sys
import urllib.parse
import urllib.request
from datetime import datetime, timezone

NOTES = {
    "metrics/pod_hours_by_challenge.csv": "needs per-pod series (telemetry phase T2); filled automatically once deployed",
    "dashboards": "Grafana panel PNG exports are manual: share panel -> download PNG",
}


def prom_query(base_url, expr, timeout=10):
    """Instant-query Prometheus; returns the first sample value or None."""
    url = f"{base_url.rstrip('/')}/api/v1/query?query={urllib.parse.quote(expr)}"
    try:
        with urllib.request.urlopen(url, timeout=timeout) as res:
            data = json.load(res)
    except Exception as e:  # unreachable Prometheus must not kill the bundle
        print(f"[warn] prometheus query failed ({expr}): {e}", file=sys.stderr)
        return None
    result = data.get("data", {}).get("result", [])
    if not result:
        return None
    return float(result[0]["value"][1])


def write_csv(path, header, rows):
    with open(path, "w", newline="", encoding="utf-8") as f:
        w = csv.writer(f)
        w.writerow(header)
        w.writerows(rows)


def flatten_event(ev):
    """One event -> a flat row dict (nested values JSON-encoded)."""
    row = {}
    for k, v in ev.items():
        row[k] = json.dumps(v) if isinstance(v, (dict, list)) else v
    return row


def sha256(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def main():
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[1])
    ap.add_argument("--event", default="event", help="Event name for the bundle dir")
    ap.add_argument("--events", default="/var/lib/nexus/events.jsonl", help="engine event log")
    ap.add_argument("--prom-url", default=os.environ.get("PROM_URL", "http://127.0.0.1:9090"))
    ap.add_argument("--out-dir", default=".", help="Where the bundle directory is created")
    ap.add_argument("--report", default="", help="Existing report PDF to include (optional)")
    args = ap.parse_args()

    stamp = datetime.now(timezone.utc).strftime("%Y%m%d")
    bundle = os.path.join(args.out_dir, f"nexus-export-{args.event}-{stamp}")
    for sub in ("events", "metrics", "dashboards", "report"):
        os.makedirs(os.path.join(bundle, sub), exist_ok=True)

    notes = []

    # -- events: raw copy + flattened CSV ------------------------------------
    events = []
    if os.path.exists(args.events):
        shutil.copy2(args.events, os.path.join(bundle, "events", "events.jsonl"))
        with open(args.events, encoding="utf-8") as f:
            for line in f:
                line = line.strip()
                if not line:
                    continue
                try:
                    events.append(json.loads(line))
                except json.JSONDecodeError:
                    continue
        if events:
            keys = []
            for ev in events:
                for k in flatten_event(ev):
                    if k not in keys:
                        keys.append(k)
            write_csv(
                os.path.join(bundle, "events", "events.csv"),
                keys,
                [[flatten_event(ev).get(k, "") for k in keys] for ev in events],
            )
    else:
        notes.append(f"event log not found at {args.events}")
    ts = sorted(ev.get("ts", "") for ev in events if ev.get("ts"))
    time_range = {"from": ts[0], "to": ts[-1]} if ts else None

    # -- metrics: recording rules via the Prometheus HTTP API ----------------
    metrics = {
        "session_latency.csv": (
            ["quantile", "seconds"],
            [("p95", "nexus:spawn_latency_p95:5m"), ("p99", "nexus:spawn_latency_max:5m")],
        ),
        "peak_concurrency.csv": (
            ["metric", "value"],
            [("peak_concurrent_sessions", "nexus:peak_concurrency:max")],
        ),
        "vpn_pool.csv": (
            ["metric", "value"],
            [("vpn_pool_ratio", "nexus:vpn_pool:ratio")],
        ),
    }
    prom_ok = prom_query(args.prom_url, "up") is not None or prom_query(
        args.prom_url, "vector(1)"
    ) is not None
    for filename, (header, series) in metrics.items():
        rows = []
        if prom_ok:
            for label, expr in series:
                val = prom_query(args.prom_url, expr)
                if val is not None:
                    rows.append([label, val])
        path = os.path.join(bundle, "metrics", filename)
        if rows:
            write_csv(path, header, rows)
        else:
            with open(path, "w", encoding="utf-8") as f:
                f.write(f"# no data: prometheus unreachable or rule not loaded ({args.prom_url})\n")
    with open(os.path.join(bundle, "metrics", "pod_hours_by_challenge.csv"), "w") as f:
        f.write(f"# placeholder - {NOTES['metrics/pod_hours_by_challenge.csv']}\n")

    # -- report: run the existing generator ----------------------------------
    report_pdf = os.path.join(bundle, "report", "report.pdf")
    report_csv = os.path.join(bundle, "report", "report.csv")
    gen = os.path.join(os.path.dirname(os.path.abspath(__file__)), "event-report.py")
    if events:
        subprocess.run(
            [sys.executable, gen, "--input", args.events, "--pdf", report_pdf, "--csv", report_csv],
            check=False,
        )
    elif args.report and os.path.exists(args.report):
        shutil.copy2(args.report, report_pdf)

    # -- manifest: self-describing, hashed ------------------------------------
    files = []
    for root, _, names in os.walk(bundle):
        for n in sorted(names):
            p = os.path.join(root, n)
            files.append(
                {
                    "path": os.path.relpath(p, bundle),
                    "bytes": os.path.getsize(p),
                    "sha256": sha256(p),
                }
            )
    manifest = {
        "bundle": os.path.basename(bundle),
        "generated_at": datetime.now(timezone.utc).isoformat(),
        "host": platform.node(),
        "python": platform.python_version(),
        "event_log": args.events,
        "event_time_range": time_range,
        "event_count": len(events),
        "prometheus": args.prom_url,
        "files": files,
        "notes": notes + [f"{k}: {v}" for k, v in NOTES.items()],
    }
    with open(os.path.join(bundle, "manifest.json"), "w", encoding="utf-8") as f:
        json.dump(manifest, f, indent=2)
    print(f"[+] Bundle written to {bundle} ({len(files)} files, {len(events)} events)")


if __name__ == "__main__":
    main()

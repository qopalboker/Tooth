"""Sample aggregate health counters and resources from the synthetic load environment."""
import argparse
import datetime
import json
import os
from pathlib import Path
import re
import subprocess
import time

POSTGRES = """
SELECT json_build_object(
    'connections', count(*),
    'active', count(*) FILTER (WHERE state = 'active'),
    'max', current_setting('max_connections')::integer,
    'sms_pending', (SELECT count(*) FROM patient_sms_jobs WHERE state = 'pending'),
    'sms_due', (SELECT count(*) FROM patient_sms_jobs WHERE state = 'pending'
      AND COALESCE(retry_at, due_at) <= now()),
    'sms_failed', (SELECT count(*) FROM patient_sms_jobs WHERE state = 'failed'),
    'outbox_pending', (SELECT count(*) FROM outbox_events WHERE dispatched_at IS NULL)
) FROM pg_stat_activity WHERE backend_type = 'client backend'
  AND pid <> pg_backend_pid()
"""


def command(*args):
    return subprocess.check_output(args, text=True, timeout=15).strip()


def process_tree(roots):
    owners = dict(roots)
    children = {}
    for entry in Path("/proc").iterdir():
        if entry.name.isdigit():
            try:
                fields = (entry / "stat").read_text().rsplit(")", 1)[1].split()
            except (FileNotFoundError, ProcessLookupError, PermissionError):
                continue
            children[int(entry.name)] = (int(fields[1]), int(fields[11]) + int(fields[12]), int(fields[21]))
    for pid in children:
        current = pid
        while current not in owners and current in children and children[current][0] != current:
            current = children[current][0]
        if current in owners:
            owners[pid] = owners[current]
    return {pid: (owners[pid], ticks, rss) for pid, (_, ticks, rss) in children.items() if pid in owners}


def local_resources(current, previous, duration):
    usage = {}
    page_size = os.sysconf("SC_PAGE_SIZE")
    cpu_ticks = os.sysconf("SC_CLK_TCK")
    for pid, (service, ticks, rss) in current.items():
        values = usage.setdefault(service, {"cpu_pct": 0.0, "rss_bytes": 0})
        values["rss_bytes"] += rss * page_size
        if pid in previous and duration:
            values["cpu_pct"] += max(0, ticks - previous[pid][1]) * 100 / cpu_ticks / duration
    return usage


def redis_metrics(info):
    desired = {"connected_clients", "blocked_clients", "used_memory", "maxmemory", "evicted_keys", "rejected_connections"}
    pairs = (line.split(":", 1) for line in info.splitlines() if ":" in line)
    return {key: int(value) for key, value in pairs if key in desired}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    source = parser.add_mutually_exclusive_group(required=True)
    source.add_argument("--project", help="disposable Compose project using compose.yaml")
    source.add_argument("--pids", help="comma-separated service=PID pairs for local fixture processes")
    parser.add_argument("--interval", type=float, default=5)
    parser.add_argument("--seconds", type=float, default=15 * 60)
    args = parser.parse_args()
    if args.interval <= 0 or args.seconds <= 0 or os.getenv("BITA_LOAD_SYNTHETIC") != "1":
        parser.error("Use positive durations and a disposable synthetic load fixture")
    roots = {}
    if args.project:
        if not re.fullmatch(r"[a-z0-9][a-z0-9_-]*", args.project):
            parser.error("Invalid Compose project name")
    else:
        db = os.environ.get("BITA_LOAD_PG_URL", "")
        redis_port = os.environ.get("BITA_LOAD_REDIS_PORT", "")
        if not re.fullmatch(r"postgres(?:ql)?://bita_phase2@127\.0\.0\.1:\d+/bita_phase2\?sslmode=disable", db):
            parser.error("Provide the dedicated loopback PostgreSQL URL")
        if not redis_port.isdecimal():
            parser.error("Provide the fixture Redis port")
        for spec in args.pids.split(","):
            name, pid = spec.split("=", 1)
            roots[int(pid)] = name

    start = time.monotonic()
    previous = process_tree(roots) if roots else {}
    previous_time = start
    while time.monotonic() - start < args.seconds:
        now = time.monotonic()
        if args.project:
            compose = ("docker", "compose", "-p", args.project)
            pg = (*compose, "exec", "-T", "postgres", "psql", "-XAt", "-U", "bita_dev", "-d", "bita_dev")
            redis = (*compose, "exec", "-T", "redis", "redis-cli")
            containers = command(*compose, "ps", "-q").split()
            stats = command("docker", "stats", "--no-stream", "--format", "{{json .}}", *containers)
            resources = {entry["Name"]: {"cpu": entry["CPUPerc"], "memory": entry["MemUsage"]}
                         for line in stats.splitlines() if (entry := json.loads(line))}
        else:
            pg = ("psql", "-XAt", db)
            redis = ("redis-cli", "-h", "127.0.0.1", "-p", redis_port)
            current = process_tree(roots)
            resources = local_resources(current, previous, now - previous_time)
            previous, previous_time = current, now
        postgres = json.loads(command(*pg, "-c", POSTGRES))
        redis_values = redis_metrics(command(*redis, "INFO"))
        redis_values["ping"] = command(*redis, "PING")
        sample = {"utc": datetime.datetime.now(datetime.timezone.utc).isoformat(),
                  "postgres": postgres, "redis": redis_values, "resources": resources}
        print(json.dumps(sample, sort_keys=True), flush=True)
        time.sleep(args.interval)


if __name__ == "__main__":
    main()

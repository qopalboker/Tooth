"""Summarize locally captured k6 samples without exporting request paths or identifiers."""
import argparse
from collections import defaultdict
from datetime import datetime
import gzip
import json
from statistics import mean


def quantile(sorted_values, fraction):
    index = (len(sorted_values) - 1) * fraction
    lower = int(index)
    next_value = sorted_values[min(lower + 1, len(sorted_values) - 1)]
    return sorted_values[lower] + (next_value - sorted_values[lower]) * (index - lower)


def trend(values):
    values = sorted(values)
    return {
        "avg": round(mean(values), 2),
        "p95": round(quantile(values, .95), 2),
        "p99": round(quantile(values, .99), 2),
        "count": len(values),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("metrics", help="compressed k6 JSON stream")
    parser.add_argument("resources", nargs="?", help="NDJSON from sample.py")
    args = parser.parse_args()
    times = defaultdict(list)
    response_ms = defaultdict(list)
    operation_ms = defaultdict(list)
    failed = defaultdict(list)
    timeouts = defaultdict(int)
    ack = defaultdict(list)
    socket_changes = []
    capacities = []
    race_batches = []
    with gzip.open(args.metrics, "rt", encoding="utf-8") as file:
        for line in file:
            item = json.loads(line)
            if item["type"] != "Point":
                continue
            datum, kind = item["data"], item["metric"]
            value, tags = datum["value"], datum["tags"]
            phase = tags.get("phase")
            if kind == "http_req_duration" and phase:
                response_ms[phase].append(value)
                if phase in ("plateau", "race"):
                    operation_ms[tags["name"]].append(value)
            elif kind == "http_reqs" and phase:
                times[phase].append(datetime.fromisoformat(datum["time"]))
                timeouts[phase] += tags.get("error_code") == "1050"
            elif kind == "http_req_failed" and phase:
                failed[phase].append(value)
            elif kind == "bita_ws_ack_ms":
                ack[tags["role"]].append(value)
            elif kind == "bita_active_websockets":
                socket_changes.append((datetime.fromisoformat(datum["time"]), tags["vu"], value))
            elif kind == "bita_race_batch_ms":
                race_batches.append(value)
            elif kind == "vus":
                capacities.append((datetime.fromisoformat(datum["time"]), int(value)))
    results = {"http": {}, "operations_ms": {name: trend(values) for name, values in operation_ms.items()},
               "ws_ack_ms": {role: trend(values) for role, values in ack.items()}}
    for phase, values in response_ms.items():
        seconds = (max(times[phase]) - min(times[phase])).total_seconds()
        if phase == "race" and race_batches:
            seconds = sum(race_batches) / 1000
            results["race_batch_ms"] = race_batches
        if phase == "plateau":
            # Use configured window rather than first/last HTTP point to count quiet time.
            seconds = 600 if max(value for _, value in capacities) >= 100 else 20
        results["http"][phase] = {
            "duration_ms": trend(values),
            "requests_per_second": round(len(times[phase]) / seconds, 2) if seconds else None,
            "error_pct": round(100 * mean(failed[phase]), 3),
            "timeouts": timeouts[phase],
            "timeout_pct": round(100 * timeouts[phase] / len(times[phase]), 3),
        }

    if capacities and (peak_vus := max(value for _, value in capacities)) > 0:
        results["peak_vus"] = peak_vus
        peak_window = [timestamp for timestamp, value in capacities if value == results["peak_vus"]]
        results["observed_peak_window_seconds"] = round((max(peak_window) - min(peak_window)).total_seconds(), 2)
    if socket_changes:
        sockets, peak = {}, 0
        for _, vu, value in sorted(socket_changes):
            sockets[vu] = value
            peak = max(peak, sum(sockets.values()))
        results["peak_active_ws"] = int(peak)

    if args.resources:
        samples = []
        phase = "plateau" if times["plateau"] else "race"
        begin, end = min(times[phase]), max(times[phase])
        with open(args.resources, encoding="utf-8") as file:
            for line in file:
                sample = json.loads(line)
                if begin <= datetime.fromisoformat(sample["utc"]) <= end:
                    samples.append(sample)
        if not samples:
            raise ValueError(f"No resource samples overlap {phase}")
        results["resource_samples"] = len(samples)
        for group in ("postgres", "redis"):
            results[group] = {
                name: max(sample[group][name] for sample in samples)
                for name in samples[0][group] if isinstance(samples[0][group][name], int)
            }
        results["redis"]["ping"] = sorted({sample["redis"]["ping"] for sample in samples})
        services = defaultdict(lambda: defaultdict(list))
        for sample in samples:
            for name, resource in sample["resources"].items():
                if "cpu_pct" in resource:
                    services[name]["cpu_pct"].append(resource["cpu_pct"])
                    services[name]["rss_mib"].append(resource["rss_bytes"] / 2**20)
                else:
                    services[name]["cpu_pct"].append(float(resource["cpu"].rstrip("%")))
                    # Docker outputs are independent of locale when read through the CLI JSON format.
                    size = resource["memory"].split(" / ", 1)[0].strip()
                    units = {"GiB": 1024, "MiB": 1, "KiB": 1 / 1024, "B": 1 / 2**20}
                    for unit, factor in units.items():
                        if size.endswith(unit):
                            services[name]["rss_mib"].append(float(size[:-len(unit)]) * factor)
                            break
        results["resources_peak"] = {
            name: {metric: round(max(values), 2) for metric, values in metrics.items()} for name, metrics in services.items()
        }
        results["cpu_p95_pct"] = {
            name: round(quantile(sorted(metrics["cpu_pct"]), .95), 2) for name, metrics in services.items()
        }
    print(json.dumps(results, indent=2, sort_keys=True))


if __name__ == "__main__":
    main()

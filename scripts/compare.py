"""Run both SQLite paths with identical inputs in a disposable directory (psutil)."""
import hashlib
import json
import os
import subprocess
import tempfile
from pathlib import Path

import psutil


def profile(args, file):
    proc = psutil.Popen(args, env={**os.environ, "GOMEMLIMIT": "192MiB"})
    peak = 0
    while proc.poll() is None:
        try:
            stats = proc.memory_info()
            peak = max(peak, getattr(stats, "peak_wset", stats.rss))
            proc.wait(0.025)
        except psutil.TimeoutExpired:
            pass
        except psutil.NoSuchProcess:
            break
    if proc.wait():
        raise RuntimeError(args)
    result = json.loads(file.read_text())
    result["working_set_peak_mib"] = round(peak / 1048576, 2)
    return result


with tempfile.TemporaryDirectory(prefix="Gemora-") as temp:
    base = Path(temp)
    exe = base / "pulse.exe"
    subprocess.run(["go", "build", "-o", exe, "./cmd/worldpulse"], check=True)
    reports = {}
    for mode in ["streamed", "deferred"]:
        directory = base / mode
        output = base / (mode + ".json")
        args = [exe, "sim", "--world", "worldpacks/benchmark-medium", "--years", "10",
                "--seed", "2813", "--batch-size", "28", "--db", base / (mode + ".db"),
                "--compact", "--vacuum", "--parquet-out", directory, "--summary-json", output]
        if mode == "deferred":
            args.append("--defer-rollup")
        record = profile(args, output)
        record["parquet_sha256"] = {p.name: hashlib.sha256(p.read_bytes()).hexdigest()
                                    for p in sorted(directory.glob("*.parquet"))}
        reports[mode] = record
    for field in ["parquet_sha256", "final_state_hash", "events_total", "news_delivered"]:
        assert reports["streamed"][field] == reports["deferred"][field], field
    assert len(record["parquet_sha256"]) == 5
    Path("data/compare-10y.json").write_text(json.dumps(reports, indent=2) + "\n")

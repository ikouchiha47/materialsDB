#!/usr/bin/env python3
"""Benchmark encoding formats for structure_json compression.

Compares: raw JSON, zlib, stripped JSON, stripped+zlib.
Measures: size reduction, decode latency, estimated DB size.

Usage:
    python scripts/bench_encoding.py                    # default: materials.db
    python scripts/bench_encoding.py /path/to/db.db     # custom path
"""

import gzip
import json
import sqlite3
import sys
import time
import zlib
from pathlib import Path


def strip_structure(data: dict) -> dict:
    """Convert verbose pymatgen JSON to compact array format.

    Before: {"lattice":[[...]],"sites":[{"species":[{"element":"Si","occu":1}],"abc":[0,0,0]}]}
    After:  {"l":[[...]],"s":[["Si",0,0,0]]}
    """
    return {
        "l": data["lattice"],
        "s": [
            [s["species"][0]["element"]] + s["abc"] + [s["species"][0].get("occu", 1.0)]
            for s in data["sites"]
        ],
    }


def measure_decode_latency(sample_jsons: list[str], iterations: int = 3) -> dict:
    """Measure avg decode latency per material across encodings."""
    results = {}

    # Pre-compress for decode-only benchmarks
    zlib_blobs = [zlib.compress(s.encode(), 9) for s in sample_jsons]
    stripped_blobs = [
        json.dumps(strip_structure(json.loads(s)), separators=(",", ":")).encode()
        for s in sample_jsons
    ]
    stripped_zlib_blobs = [zlib.compress(b, 9) for b in stripped_blobs]

    n = len(sample_jsons)

    # JSON parse only
    times = []
    for _ in range(iterations):
        t0 = time.perf_counter()
        for sj in sample_jsons:
            json.loads(sj)
        times.append((time.perf_counter() - t0) / n * 1000)
    results["json_parse"] = min(times)

    # zlib decompress + JSON parse
    times = []
    for _ in range(iterations):
        t0 = time.perf_counter()
        for blob in zlib_blobs:
            json.loads(zlib.decompress(blob))
        times.append((time.perf_counter() - t0) / n * 1000)
    results["zlib_then_json"] = min(times)

    # stripped JSON parse
    times = []
    for _ in range(iterations):
        t0 = time.perf_counter()
        for blob in stripped_blobs:
            json.loads(blob)
        times.append((time.perf_counter() - t0) / n * 1000)
    results["stripped_json_parse"] = min(times)

    # stripped+zlib decompress + JSON parse
    times = []
    for _ in range(iterations):
        t0 = time.perf_counter()
        for blob in stripped_zlib_blobs:
            json.loads(zlib.decompress(blob))
        times.append((time.perf_counter() - t0) / n * 1000)
    results["stripped_zlib_then_json"] = min(times)

    return results


def main():
    db_path = sys.argv[1] if len(sys.argv) > 1 else "materials.db"
    if not Path(db_path).exists():
        print(f"Error: {db_path} not found")
        sys.exit(1)

    conn = sqlite3.connect(db_path)
    cur = conn.cursor()

    # --- DB stats ---
    cur.execute(
        "SELECT COUNT(*), SUM(LENGTH(structure_json)), "
        "AVG(LENGTH(structure_json)), MIN(LENGTH(structure_json)), "
        "MAX(LENGTH(structure_json)) FROM materials"
    )
    count, total_json, avg_json, min_json, max_json = cur.fetchone()

    cur.execute("SELECT page_count * page_size FROM pragma_page_count(), pragma_page_size()")
    db_size = cur.fetchone()[0]

    print(f"Database: {db_path}")
    print(f"  Size:       {db_size / 1024 / 1024:.0f}MB")
    print(f"  Materials:  {count:,}")
    print(f"  JSON total: {total_json / 1024 / 1024:.0f}MB ({total_json / db_size * 100:.0f}% of DB)")
    print(f"  JSON avg:   {avg_json:.0f}B  min: {min_json}B  max: {max_json:,}B")
    print()

    # --- Per-sample comparison (small, medium, large) ---
    print("=== Per-material encoding comparison ===")
    print(f"{'material_id':<16} {'orig':>7} {'zlib':>7} {'strip':>7} {'s+zlib':>7}")
    print("-" * 60)

    queries = [
        ("SELECT material_id, structure_json FROM materials ORDER BY LENGTH(structure_json) LIMIT 3", "small"),
        ("SELECT material_id, structure_json FROM materials WHERE LENGTH(structure_json) BETWEEN 2000 AND 2500 LIMIT 3", "medium"),
        ("SELECT material_id, structure_json FROM materials ORDER BY LENGTH(structure_json) DESC LIMIT 3", "large"),
    ]
    for query, label in queries:
        cur.execute(query)
        for mid, sj in cur.fetchall():
            jb = sj.encode()
            zb = zlib.compress(jb, 9)
            data = json.loads(sj)
            sb = json.dumps(strip_structure(data), separators=(",", ":")).encode()
            szb = zlib.compress(sb, 9)
            print(f"{mid:<16} {len(jb):>6}B {len(zb):>6}B {len(sb):>6}B {len(szb):>6}B")

    print()

    # --- Estimate totals from 1000-sample ---
    print("=== Estimated total savings (1000-sample extrapolation) ===")
    cur.execute("SELECT structure_json FROM materials ORDER BY RANDOM() LIMIT 1000")
    sample_jsons = [row[0] for row in cur.fetchall()]

    total_orig = sum(len(s.encode()) for s in sample_jsons)
    total_zlib = sum(len(zlib.compress(s.encode(), 9)) for s in sample_jsons)

    total_stripped = 0
    total_stripped_zlib = 0
    for sj in sample_jsons:
        data = json.loads(sj)
        sb = json.dumps(strip_structure(data), separators=(",", ":")).encode()
        total_stripped += len(sb)
        total_stripped_zlib += len(zlib.compress(sb, 9))

    json_mb = total_json / 1024 / 1024
    non_json_mb = db_size / 1024 / 1024 - json_mb

    print(f"{'Encoding':<20} {'JSON portion':>12} {'Est DB size':>12} {'Savings':>10}")
    print("-" * 58)
    for label, sampled in [
        ("raw JSON", total_orig),
        ("zlib", total_zlib),
        ("stripped JSON", total_stripped),
        ("stripped+zlib", total_stripped_zlib),
    ]:
        ratio = sampled / total_orig
        new_json = json_mb * ratio
        new_db = non_json_mb + new_json
        savings = db_size / 1024 / 1024 - new_db
        print(f"{label:<20} {new_json:>10.0f}MB {new_db:>10.0f}MB {savings:>8.0f}MB")

    print()

    # --- Decode latency ---
    print("=== Decode latency (min of 3 runs, per material) ===")
    latencies = measure_decode_latency(sample_jsons)
    for label, ms in latencies.items():
        print(f"  {label:<25} {ms:.3f}ms")

    print()
    print("Note: Go's zlib/JSON will differ. Run Go benchmarks for production numbers.")

    conn.close()


if __name__ == "__main__":
    main()

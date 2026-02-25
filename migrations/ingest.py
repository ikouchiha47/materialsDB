#!/usr/bin/env python3
"""One-time parquet → SQLite migration for Materials Project trajectories.

Usage:
    python migrations/ingest.py --parquet /path/to/materials_base.parquet --output materials.db

Dependencies: duckdb, pymatgen
"""

import argparse
import json
import sqlite3
import struct
import time
import zlib
from pathlib import Path

import duckdb


def strip_structure(json_str: str) -> str:
    """Pymatgen JSON → stripped v1 format (with occu preserved)."""
    data = json.loads(json_str)
    stripped = {
        "l": data["lattice"],
        "s": [
            [s["species"][0]["element"]]
            + s["abc"]
            + [s["species"][0].get("occu", 1.0)]
            for s in data["sites"]
        ],
    }
    return json.dumps(stripped, separators=(",", ":"))


def encode_structure(json_str: str | None) -> bytes | None:
    """Encode pymatgen JSON to v1 wire format (header + zlib)."""
    if json_str is None:
        return None
    stripped = strip_structure(json_str).encode("utf-8")
    payload = zlib.compress(stripped, 6)
    header = struct.pack("BBBB", 0x53, 0x01, 0x01, 0x00)
    return header + payload


def sorted_elements_str(formula: str) -> str:
    """Extract sorted, space-separated elements from a chemical formula."""
    from pymatgen.core import Composition

    comp = Composition(formula)
    return " ".join(sorted(str(el) for el in comp.elements))


def main() -> None:
    parser = argparse.ArgumentParser(description="Ingest parquet into SQLite")
    parser.add_argument("--parquet", required=True, help="Path to materials_base.parquet")
    parser.add_argument("--output", default="materials.db", help="Output SQLite path")
    args = parser.parse_args()

    parquet_path = Path(args.parquet)
    if not parquet_path.exists():
        raise FileNotFoundError(f"Parquet file not found: {parquet_path}")

    db_path = Path(args.output)
    if db_path.exists():
        db_path.unlink()
        print(f"Removed existing {db_path}")

    # --- Read parquet with DuckDB ---
    print(f"Reading {parquet_path}...")
    t0 = time.time()
    duck = duckdb.connect()
    duck.execute(f"""
        CREATE VIEW raw AS SELECT * FROM read_parquet('{parquet_path}')
    """)

    total_rows = duck.execute("SELECT COUNT(*) FROM raw").fetchone()[0]
    print(f"Total rows in parquet: {total_rows:,} ({time.time() - t0:.1f}s)")

    # Deduplicate: best task per material_id (lowest energy_per_atom)
    print("Deduplicating materials...")
    materials_df = duck.execute("""
        WITH ranked AS (
            SELECT *,
                ROW_NUMBER() OVER (
                    PARTITION BY material_id
                    ORDER BY energy_per_atom ASC NULLS LAST
                ) AS rn
            FROM raw
        )
        SELECT
            material_id,
            task_id AS best_task_id,
            formula,
            nsites,
            structure_json,
            energy_per_atom,
            bandgap,
            max_force,
            hydrostatic_pressure,
            total_magmom
        FROM ranked WHERE rn = 1
    """).fetchdf()
    print(f"Unique materials: {len(materials_df):,}")

    # All tasks (for material_tasks table)
    print("Fetching all tasks...")
    tasks_df = duck.execute("""
        SELECT
            task_id,
            material_id,
            formula,
            nsites,
            energy_per_atom,
            bandgap,
            max_force,
            hydrostatic_pressure,
            total_magmom
        FROM raw
    """).fetchdf()
    print(f"Total tasks: {len(tasks_df):,}")

    duck.close()

    # --- Build SQLite ---
    print(f"Creating SQLite database: {db_path}")
    conn = sqlite3.connect(str(db_path))
    conn.execute("PRAGMA journal_mode = WAL")
    conn.execute("PRAGMA synchronous = NORMAL")

    # Apply schema
    schema_path = Path(__file__).parent / "schema.sql"
    schema_sql = schema_path.read_text()
    conn.executescript(schema_sql)
    print("Schema applied.")

    # Encode structures to v1 wire format (stripped JSON + zlib)
    print("Encoding structures (v1: stripped+zlib)...")
    t0 = time.time()
    materials_df["structure_json"] = materials_df["structure_json"].apply(encode_structure)
    print(f"Structures encoded ({time.time() - t0:.1f}s)")

    # Add element columns to materials
    print("Computing element data...")
    materials_df["elements"] = materials_df["formula"].apply(sorted_elements_str)
    materials_df["element_count"] = materials_df["elements"].apply(lambda x: len(x.split()))

    # Insert materials
    print("Inserting materials...")
    t0 = time.time()
    materials_cols = [
        "material_id", "best_task_id", "formula", "nsites", "structure_json",
        "energy_per_atom", "bandgap", "max_force", "hydrostatic_pressure",
        "total_magmom", "elements", "element_count",
    ]
    placeholders = ", ".join(["?"] * len(materials_cols))
    conn.executemany(
        f"INSERT INTO materials ({', '.join(materials_cols)}) VALUES ({placeholders})",
        materials_df[materials_cols].values.tolist(),
    )
    conn.commit()
    print(f"Inserted {len(materials_df):,} materials ({time.time() - t0:.1f}s)")

    # Insert tasks
    print("Inserting tasks...")
    t0 = time.time()
    tasks_cols = [
        "task_id", "material_id", "formula", "nsites",
        "energy_per_atom", "bandgap", "max_force",
        "hydrostatic_pressure", "total_magmom",
    ]
    placeholders = ", ".join(["?"] * len(tasks_cols))
    conn.executemany(
        f"INSERT INTO material_tasks ({', '.join(tasks_cols)}) VALUES ({placeholders})",
        tasks_df[tasks_cols].values.tolist(),
    )
    conn.commit()
    print(f"Inserted {len(tasks_df):,} tasks ({time.time() - t0:.1f}s)")

    # Apply FTS
    print("Building FTS5 index...")
    t0 = time.time()
    fts_path = Path(__file__).parent / "fts.sql"
    fts_sql = fts_path.read_text()
    conn.executescript(fts_sql)
    print(f"FTS5 index built ({time.time() - t0:.1f}s)")

    # ANALYZE
    print("Running ANALYZE...")
    conn.execute("ANALYZE")
    conn.commit()
    conn.close()

    size_mb = db_path.stat().st_size / (1024 * 1024)
    print(f"Done! Database: {db_path} ({size_mb:.1f} MB)")


if __name__ == "__main__":
    main()

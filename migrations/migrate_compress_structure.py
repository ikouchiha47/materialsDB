#!/usr/bin/env python3
"""One-time migration: compress existing TEXT structure_json to v1 BLOB format.

Reads all rows with TEXT structure_json (no 0x53 header), encodes them as
v1 (stripped JSON + zlib), and updates in batches.

Usage:
    python migrations/migrate_compress_structure.py [materials.db]
"""

import json
import sqlite3
import struct
import sys
import time
import zlib
from pathlib import Path


def strip_structure(json_str: str) -> str:
    """Pymatgen JSON → stripped v1 format."""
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


def encode_structure(json_str: str) -> bytes:
    """Encode pymatgen JSON to v1 wire format (header + zlib)."""
    stripped = strip_structure(json_str).encode("utf-8")
    payload = zlib.compress(stripped, 6)
    header = struct.pack("BBBB", 0x53, 0x01, 0x01, 0x00)
    return header + payload


def main() -> None:
    db_path = sys.argv[1] if len(sys.argv) > 1 else "materials.db"
    if not Path(db_path).exists():
        print(f"Error: {db_path} not found")
        sys.exit(1)

    conn = sqlite3.connect(db_path)
    conn.execute("PRAGMA journal_mode = WAL")

    # Check current column type — if already BLOB with headers, skip
    cur = conn.cursor()
    cur.execute("SELECT COUNT(*) FROM materials WHERE structure_json IS NOT NULL")
    total = cur.fetchone()[0]
    print(f"Total rows with structure_json: {total:,}")

    # Count legacy TEXT rows (first byte != 0x53)
    # TEXT rows when read as BLOB will not start with 0x53 (they start with '{')
    cur.execute(
        "SELECT COUNT(*) FROM materials "
        "WHERE structure_json IS NOT NULL AND typeof(structure_json) = 'text'"
    )
    legacy_count = cur.fetchone()[0]
    print(f"Legacy TEXT rows to migrate: {legacy_count:,}")

    if legacy_count == 0:
        print("Nothing to migrate.")
        conn.close()
        return

    # Process in batches
    batch_size = 1000
    migrated = 0
    errors = 0
    t0 = time.time()

    cur.execute(
        "SELECT id, structure_json FROM materials "
        "WHERE structure_json IS NOT NULL AND typeof(structure_json) = 'text'"
    )

    batch = []
    for row_id, json_str in cur:
        try:
            encoded = encode_structure(json_str)
            batch.append((encoded, row_id))
        except Exception as e:
            errors += 1
            if errors <= 5:
                print(f"  Error encoding row {row_id}: {e}")

        if len(batch) >= batch_size:
            conn.executemany(
                "UPDATE materials SET structure_json = ? WHERE id = ?", batch
            )
            conn.commit()
            migrated += len(batch)
            elapsed = time.time() - t0
            rate = migrated / elapsed if elapsed > 0 else 0
            print(f"  Migrated {migrated:,}/{legacy_count:,} ({rate:.0f} rows/s)")
            batch = []

    # Final batch
    if batch:
        conn.executemany(
            "UPDATE materials SET structure_json = ? WHERE id = ?", batch
        )
        conn.commit()
        migrated += len(batch)

    elapsed = time.time() - t0
    print(f"\nMigrated {migrated:,} rows in {elapsed:.1f}s ({errors} errors)")

    # VACUUM to reclaim space
    print("Running VACUUM (this may take a while)...")
    t0 = time.time()
    conn.execute("VACUUM")
    print(f"VACUUM done ({time.time() - t0:.1f}s)")

    # Report new size
    cur.execute("SELECT page_count * page_size FROM pragma_page_count(), pragma_page_size()")
    db_size = cur.fetchone()[0]
    print(f"New database size: {db_size / 1024 / 1024:.0f}MB")

    conn.close()


if __name__ == "__main__":
    main()

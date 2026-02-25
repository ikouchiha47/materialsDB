#!/bin/sh
# Enable swap on the persistent volume (512MB)
SWAP_FILE="/data/.swapfile"
if [ ! -f "$SWAP_FILE" ]; then
    echo "Creating 512MB swap file..."
    dd if=/dev/zero of="$SWAP_FILE" bs=1M count=512 2>/dev/null
    chmod 600 "$SWAP_FILE"
    mkswap "$SWAP_FILE" >/dev/null
fi
if ! swapon "$SWAP_FILE" 2>/dev/null; then
    echo "Warning: swap enable failed (non-fatal)"
fi

# Copy seed DB to volume if missing, empty, or corrupt
if [ -f /seed/materials.db ]; then
    NEED_SEED=false
    if [ ! -f "$DB_PATH" ] || [ ! -s "$DB_PATH" ]; then
        NEED_SEED=true
    elif command -v sqlite3 >/dev/null 2>&1; then
        # Quick integrity check — if pragma fails, DB is corrupt
        if ! sqlite3 "$DB_PATH" "SELECT count(1) FROM materials LIMIT 1;" >/dev/null 2>&1; then
            echo "Database is corrupt, re-seeding..."
            rm -f "$DB_PATH" "${DB_PATH}-wal" "${DB_PATH}-shm"
            NEED_SEED=true
        fi
    fi
    if [ "$NEED_SEED" = "true" ]; then
        echo "Seeding database from /seed/materials.db..."
        cp /seed/materials.db "$DB_PATH"
    fi
fi

# Run pending migrations
if [ -f /migrations/migrate_add_id.sql ] && command -v sqlite3 >/dev/null 2>&1; then
    HAS_ID=$(sqlite3 "$DB_PATH" "SELECT count(*) FROM pragma_table_info('materials') WHERE name='id';")
    if [ "$HAS_ID" = "0" ]; then
        echo "Running migration: migrate_add_id.sql..."
        sqlite3 "$DB_PATH" < /migrations/migrate_add_id.sql
        echo "Migration complete."
    fi
fi

exec /server

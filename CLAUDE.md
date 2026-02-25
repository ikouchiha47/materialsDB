# CLAUDE.md — Materials DB

## What This Is

A standalone Go HTTP API serving 145K Materials Project relaxation trajectories (1.58M tasks) from a single SQLite file. Deployed on Fly.io at **https://materials-db.fly.dev/**.

Data source: [Figshare MPtrj Dataset](https://figshare.com/articles/dataset/Materials_Project_Trjectory_MPtrj_Dataset/23713842?file=41619375) (CC-BY).

## Project Tree

```
materials-db/
├── cmd/server/
│   └── main.go                  # Entry point: wiring, route registration, graceful shutdown
├── internal/
│   ├── config/
│   │   └── config.go            # Centralized env var config (DB_PATH, ADDR, DISABLE_CACHE, ENABLE_GZIP)
│   ├── db/
│   │   ├── sqlite.go            # Channel-based connection pool, WAL pragmas, 1GB mmap, startup warmup
│   │   ├── query.sql            # sqlc annotated queries (source of truth)
│   │   ├── query.sql.go         # sqlc generated — DO NOT EDIT
│   │   ├── models.go            # sqlc generated — DO NOT EDIT
│   │   └── db.go                # sqlc generated — DO NOT EDIT
│   ├── handler/
│   │   └── handler.go           # HTTP handlers: search (with LRU caching), material, stats, index, health
│   ├── model/
│   │   └── model.go             # API request/response structs (decoupled from DB models)
│   ├── structure/
│   │   └── expand.go            # Base-to-full lattice expansion (pure Go math, no pymatgen)
│   ├── middleware/
│   │   ├── ratelimit.go         # Token bucket rate limiter with Retry-After headers
│   │   ├── ratelimit_test.go    # 6 tests
│   │   ├── singleflight.go      # Request dedup via httptest.ResponseRecorder capture/replay
│   │   └── singleflight_test.go # 6 tests
│   └── cache/
│       └── lru.go               # TTL-aware LRU wrapper (supports disabled mode via env)
├── migrations/
│   ├── schema.sql               # DDL: materials + material_tasks tables, indexes
│   ├── migrate_add_id.sql       # Adds integer PK `id` for cursor pagination
│   ├── fts.sql                  # FTS5 virtual table + population
│   └── ingest.py                # One-time parquet → SQLite migration (Python: duckdb + pymatgen)
├── scripts/
│   └── bench.sh                 # Query benchmarks (7 patterns, configurable runs)
├── web/templates/
│   └── index.html               # Search form with cursor pagination, copy-as-cURL
├── sqlc.yaml                    # sqlc config (emit_pointers_for_null_types: true)
├── go.mod / go.sum
├── Dockerfile                   # Multi-stage: golang:1.24-alpine → alpine:3.20 (~15MB image)
├── entrypoint.sh                # Swap setup, DB seed/integrity check, migration runner
├── fly.toml                     # Fly.io config: ord region, 512MB, 2GB volume
├── test_materials.db            # 4-material test DB (used as seed in Docker image)
├── .dockerignore                # Excludes materials.db (594MB) from build context
├── README.md                    # API docs with curl examples
└── CLAUDE.md                    # This file
```

## How It Works

### Request Flow

```
Client Request
      │
      ▼
Fly.io Proxy (SSL, HTTP/2, edge gzip)
      │
      ▼
Gzip Middleware (ONLY if ENABLE_GZIP=true — disabled by default, Fly proxy handles it)
      │
      ▼
Rate Limiter (token bucket per IP, 429 + Retry-After)
      │
      ▼
Singleflight (dedup concurrent identical requests)
      │
      ▼
LRU Cache hit? → return cached response (material + search results)
      │ miss
      ▼
Handler → SQLite query (WAL mode, sub-ms with warm mmap)
      │
      ▼
Cache store → return response
```

### SQLite Connection Pool (`internal/db/sqlite.go`)

Channel-based pool of N read-only connections (N = GOMAXPROCS, min 2):

1. `enableWAL()` opens a writable connection, sets `PRAGMA journal_mode = WAL`, closes it
2. Opens N read-only connections with pragmas:
   - `cache_size = 2000` (pages)
   - `mmap_size = 1073741824` (1GB per connection — covers full 592MB DB)
   - `temp_store = MEMORY`
   - `query_only = ON`
3. Each connection runs warmup queries hitting key indexes (PK, formula, bandgap, material_id FK)

Pool API: `pool.Get()` blocks until a connection is available, `pool.Put()` returns it.

### Search Logic (`internal/handler/handler.go`)

Search priority (first match wins):
1. **Elements** → FTS5 `MATCH` query (`elements MATCH 'Li AND Co AND O'`)
2. **Chemical system** → FTS5 + Go-side subset filter (`isSubset`)
3. **Formula + bandgap range** → sqlc `SearchByBandgapAndFormula`
4. **Bandgap range only** → sqlc `SearchByBandgapRange`
5. **Formula only** → exact match first, then prefix (`LIKE formula%`)

All formula searches are **case-insensitive** via `COLLATE NOCASE`.

### FTS5 Element Search

Raw SQL (not sqlc — FTS5 syntax unsupported by sqlc):
```sql
SELECT m.* FROM materials_fts f
JOIN materials m ON f.rowid = m.rowid
WHERE f.elements MATCH 'Li AND Co AND O'
  AND m.id > ?
ORDER BY m.id LIMIT ?;
```

Chemical system (subset filter):
```sql
WHERE f.elements MATCH 'Li OR Fe OR O' AND m.element_count <= 3
```
Then Go filters `isSubset(material.Elements, requestedSystem)`.

### Structure Expansion (`internal/structure/expand.go`)

Only invoked with `?include=structure`. Pure Go math:
- Extracts lattice parameters (a, b, c, alpha, beta, gamma, volume) from 3x3 matrix
- Converts fractional → Cartesian coordinates for each site

## Rate Limiting Algorithm

**Token bucket** via `golang.org/x/time/rate` (same algorithm as Kubernetes API server).

### How It Works

Each IP address gets its own `rate.Limiter` stored in a `sync.Map`. The limiter has:
- **Rate**: tokens refilled per second (e.g., 0.5 = 30/min)
- **Burst**: max tokens available at once (e.g., 5)

When a request arrives:
1. Look up (or create) the limiter for the client IP
2. Call `limiter.Reserve()` — if no tokens available, compute `Delay()`
3. If delay > 0: return **429 Too Many Requests** with `Retry-After: <seconds>`
4. If token available: allow request, set `X-RateLimit-Remaining` and `X-RateLimit-Reset` headers

A cleanup goroutine runs every 5 minutes, evicting limiters not seen in 10 minutes.

### Current Rate Limits

| Endpoint | Rate | Burst | Effective |
|----------|------|-------|-----------|
| `POST /api/search` | 0.5/s | 5 | ~30/min |
| `GET /api/material/{id}` | 2/s | 10 | ~120/min |
| `GET /` | 1/s | 10 | ~60/min |
| `GET /api/stats` | 0.167/s | 2 | ~10/min |
| `GET /health` | unlimited | — | — |

### How to Change Rate Limits

Edit `cmd/server/main.go` lines 46-49:

```go
searchRL := middleware.NewRateLimiter(middleware.RateLimitConfig{Rate: rate.Limit(0.5), Burst: 5})   // 30/min
materialRL := middleware.NewRateLimiter(middleware.RateLimitConfig{Rate: rate.Limit(2), Burst: 10})   // 120/min
indexRL := middleware.NewRateLimiter(middleware.RateLimitConfig{Rate: rate.Limit(1), Burst: 10})      // 60/min
statsRL := middleware.NewRateLimiter(middleware.RateLimitConfig{Rate: rate.Limit(0.167), Burst: 2})   // 10/min
```

- `Rate`: tokens per second. `rate.Limit(0.5)` = 1 token every 2 seconds = 30/min
- `Burst`: max concurrent tokens. Higher burst = more tolerance for spikes

Formula: effective requests/min ≈ `Rate × 60`, but burst allows short spikes above that.

## Singleflight (Thundering Herd Protection)

`golang.org/x/sync/singleflight` keyed by:
- **GET**: `method:path?query`
- **POST**: `method:path:SHA256(body)[:8]`

100 concurrent requests for the same material → ONE SQLite query. The response is captured in `httptest.ResponseRecorder` and replayed to all waiting goroutines.

## LRU Cache

`hashicorp/golang-lru/v2` with TTL wrapper:
- **10,000 entries**, ~20MB for metadata responses
- **1 hour TTL** (data is static, no invalidation needed)
- Cache key: request path + query (GET) or body hash (POST)
- Note: `hashicorp/golang-lru/v2` also supports ARC (Adaptive Replacement Cache) via `lru.NewARC()` if you need frequency-aware eviction

## API Endpoints

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/` | HTML search form |
| `GET` | `/api/material/{id}` | Material + tasks. `?include=structure` for lattice data |
| `POST` | `/api/search` | Search by formula, elements, chemical_system, bandgap range |
| `GET` | `/api/stats` | Row counts and property ranges |
| `GET` | `/health` | Health check (no rate limit) |

### Search Request Body

```json
{
  "formula": "LiCoO2",
  "bandgap_min": 1.0,
  "bandgap_max": 3.0,
  "elements": ["Li", "Co", "O"],
  "chemical_system": ["Li", "Fe", "O"],
  "limit": 20,
  "cursor": 0
}
```

All fields optional. `elements` = contains all listed. `chemical_system` = contains ONLY listed (subset).

**Cursor pagination**: `cursor` is an integer row ID. Response includes `next_cursor` if more results exist (limit+1 pattern, max 50). Pass `next_cursor` as `cursor` in next request.

## Development

### Prerequisites

- Go 1.24+
- Python 3.10+ with `duckdb`, `pymatgen` (for ingestion only)
- `sqlc` CLI (for regenerating query code)

### Run Locally

```bash
# With test DB (4 materials)
DB_PATH=test_materials.db go run ./cmd/server

# With real DB (145K materials, must run ingest first)
DB_PATH=materials.db go run ./cmd/server

# Open http://localhost:8080
```

### Run Tests

```bash
go test ./internal/middleware/... -v
```

### Regenerate sqlc

After editing `internal/db/query.sql` or `migrations/schema.sql`:

```bash
sqlc generate
```

This regenerates `internal/db/query.sql.go`, `models.go`, `db.go`. Never edit these files.

### Ingest Real Dataset

```bash
# Requires: pip install duckdb pymatgen
python migrations/ingest.py \
  --parquet /path/to/materials_base.parquet \
  --output materials.db
```

Produces a ~594MB SQLite file with 145,923 materials and 1,580,395 tasks.

## Deployment (Fly.io)

### Architecture

- **Region**: ord (Chicago)
- **VM**: shared-cpu-1x, 512MB RAM
- **Volume**: 2GB persistent at `/data` (holds the SQLite DB)
- **Image**: 14MB (alpine:3.20 + Go binary + seed DB + templates)
- **Cost**: ~$3-5/mo

### Deploy Code Changes

```bash
cd materials-db
fly deploy
```

This rebuilds the Go binary and deploys. The volume at `/data` persists — the real DB is NOT in the image.

### Upload a New Database

Don't rebuild the image — upload directly to the volume:

```bash
# 1. Remove old DB
fly ssh console -a materials-db -C "rm /data/materials.db /data/materials.db-shm /data/materials.db-wal"

# 2. Upload new DB via sftp
echo "put /path/to/materials.db /data/materials.db" | fly ssh sftp shell -a materials-db

# 3. Restart to pick up new DB
fly machines list -a materials-db  # get machine ID
fly machines restart <MACHINE_ID> -a materials-db
```

### First-Time Setup

```bash
fly apps create materials-db
fly volumes create materials_data --region ord --size 2 --yes
fly deploy
# Upload real DB via sftp (see above)
```

## Debugging

### Check if the server is running

```bash
fly ssh console -a materials-db -C "ps aux"
# Look for /server process
```

### Check logs

```bash
fly logs -a materials-db --no-tail
```

### Test from inside the container

```bash
# Stats
fly ssh console -a materials-db -C "wget -qO- http://localhost:8080/api/stats"

# Search (POST)
fly ssh console -a materials-db -C \
  "wget -qO- --post-data='{\"formula\":\"Si\"}' --header='Content-Type: application/json' http://localhost:8080/api/search"

# Material by ID
fly ssh console -a materials-db -C "wget -qO- http://localhost:8080/api/material/mp-149"
```

### Check memory

```bash
fly ssh console -a materials-db -C "cat /proc/meminfo"
# MemAvailable should be > 100MB for healthy operation
```

### Check file descriptors

```bash
fly ssh console -a materials-db -C "ls -la /proc/<SERVER_PID>/fd"
# Expect ~25-30 FDs. More than 100 suggests a leak.
```

### Check DB file on volume

```bash
fly ssh console -a materials-db -C "ls -lh /data/"
# materials.db should be ~594MB for the real dataset
```

### Verify DB integrity

```bash
fly ssh console -a materials-db -C "sqlite3 /data/materials.db 'PRAGMA integrity_check; SELECT count(1) FROM materials;'"
```

### Common Issues

| Symptom | Cause | Fix |
|---------|-------|-----|
| 502 on POST, GET works | `WriteTimeout` too low for cold mmap | Increase `WriteTimeout` in `main.go` (currently 30s) |
| "no such table: materials" | Empty/corrupt DB on volume | Remove and re-upload DB via sftp |
| Slow first query (~15-24s) | mmap page fault warmup on 594MB file | Expected on 512MB VM. Subsequent queries are <0.5s. Upgrade to 1GB VM for faster cold starts. |
| Volume unreachable | Fly host issue | Destroy old volume+machine, create fresh: `fly volumes create materials_data --region ord --size 2` then `fly deploy` |
| Rate limited (429) | Token bucket exhausted | Check `Retry-After` header. Adjust limits in `main.go` |
| Build context > 600MB | `materials.db` in build dir | Ensure `.dockerignore` excludes `materials.db` |

### Entrypoint Behavior (entrypoint.sh)

On boot, the entrypoint runs these steps in order:

1. **Swap**: Creates a 512MB swap file on `/data/.swapfile` (persists across restarts). Helps the 512MB VM handle mmap page pressure.
2. **DB seed/integrity**: If `/data/materials.db` is missing, empty, or corrupt (`SELECT count(1) FROM materials` fails), copies seed DB from `/seed/materials.db`.
3. **Migration**: Checks if `id` column exists via `pragma_table_info`. If missing, runs `migrate_add_id.sql` (adds integer PK for cursor pagination).
4. **Start server**: `exec /server`

The seed DB is the test DB (4 materials). Upload the real DB via sftp after first deploy.

### Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `DB_PATH` | `materials.db` | Path to SQLite database |
| `ADDR` | `:8080` | Listen address |
| `TEMPLATE_DIR` | `web/templates` | HTML template directory |
| `DISABLE_CACHE` | `false` | Set `true` to disable LRU cache (for debugging) |
| `ENABLE_GZIP` | `false` | Set `true` for server-side gzip (unnecessary on Fly — proxy compresses at edge) |

## Key Design Decisions

- **No nginx**: Go's `net/http` + Fly proxy handles SSL, HTTP/2, connection management. Nginx would add complexity for zero benefit.
- **No ORM**: sqlc generates type-safe Go from SQL. FTS5 queries use raw SQL (sqlc doesn't support virtual tables).
- **No framework**: stdlib `net/http` with `ServeMux` pattern matching (Go 1.22+).
- **Pure Go SQLite** (`modernc.org/sqlite`): No CGo, no C compiler in Docker, simpler cross-compilation, 14MB image.
- **Channel-based pool**: Simpler than `database/sql` pool for read-only workloads with pre-warmed connections.
- **`*float64` pointers**: `emit_pointers_for_null_types: true` in sqlc — nullable columns become `*float64` instead of `sql.NullFloat64`. Cleaner JSON marshaling.

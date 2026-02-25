# Materials DB

API for 145K Materials Project relaxation trajectories (1.58M tasks) from the [MPtrj dataset](https://figshare.com/articles/dataset/Materials_Project_Trjectory_MPtrj_Dataset/23713842?file=41619375) (CC-BY).

Live at **https://materials-db.fly.dev/**

## API

### Stats

```bash
curl -s https://materials-db.fly.dev/api/stats
```

### Get material by ID

```bash
# Metadata only
curl -s https://materials-db.fly.dev/api/material/mp-149

# With structure (lattice + sites)
curl -s "https://materials-db.fly.dev/api/material/mp-149?include=structure"
```

### Search by formula

```bash
# Exact match
curl -s -X POST https://materials-db.fly.dev/api/search \
  -H 'Content-Type: application/json' \
  -d '{"formula": "LiCoO2"}'

# Prefix match (finds LiCoO2, LiFePO4, ...)
curl -s -X POST https://materials-db.fly.dev/api/search \
  -H 'Content-Type: application/json' \
  -d '{"formula": "Li"}'
```

### Search by bandgap range

```bash
curl -s -X POST https://materials-db.fly.dev/api/search \
  -H 'Content-Type: application/json' \
  -d '{"bandgap_min": 1.0, "bandgap_max": 3.0}'

# Combined with formula
curl -s -X POST https://materials-db.fly.dev/api/search \
  -H 'Content-Type: application/json' \
  -d '{"formula": "Li", "bandgap_min": 1.0, "bandgap_max": 3.0}'
```

### Search by elements

```bash
# Materials containing all listed elements
curl -s -X POST https://materials-db.fly.dev/api/search \
  -H 'Content-Type: application/json' \
  -d '{"elements": ["Li", "Co", "O"]}'
```

### Search by chemical system

```bash
# Materials containing ONLY these elements (subset)
curl -s -X POST https://materials-db.fly.dev/api/search \
  -H 'Content-Type: application/json' \
  -d '{"chemical_system": ["Li", "Fe", "O"]}'
```

### Pagination

```bash
# First page (default limit: 20, max: 50)
curl -s -X POST https://materials-db.fly.dev/api/search \
  -H 'Content-Type: application/json' \
  -d '{"formula": "Li", "limit": 5}'

# Next page — use next_cursor from previous response
curl -s -X POST https://materials-db.fly.dev/api/search \
  -H 'Content-Type: application/json' \
  -d '{"formula": "Li", "limit": 5, "cursor": "12345"}'
```

### Health check

```bash
curl -s https://materials-db.fly.dev/health
```

## Run locally

```bash
DB_PATH=materials.db go run ./cmd/server
# http://localhost:8080
```

## Tech

SQLite (WAL, mmap) + Go + sqlc. Singleflight, LRU cache, token bucket rate limiting. Deployed on Fly.io.

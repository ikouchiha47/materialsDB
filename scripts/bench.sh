#!/usr/bin/env bash
set -euo pipefail

# Benchmark script for Materials DB query performance.
# Usage:
#   ./scripts/bench.sh                    # benchmark local server
#   ./scripts/bench.sh https://materials-db.fly.dev  # benchmark remote

BASE_URL="${1:-http://localhost:8080}"
RUNS="${2:-5}"

search() {
  local label="$1"
  local body="$2"
  curl -s -o /dev/null -w "%{time_total}" \
    -X POST "$BASE_URL/api/search" \
    -H 'Content-Type: application/json' \
    -d "$body"
}

header() {
  printf "\n%-30s %s\n" "Query" "Time (s)"
  printf "%-30s %s\n" "-----" "--------"
}

row() {
  printf "%-30s %s\n" "$1" "$2"
}

echo "Benchmarking $BASE_URL ($RUNS runs per query)"
echo "============================================="

# Warmup — discard
search "warmup" '{"formula":"Si"}' > /dev/null

QUERIES=(
  'exact:LiCoO2|{"formula":"LiCoO2"}'
  'exact:Fe2O3|{"formula":"Fe2O3"}'
  'prefix:Li|{"formula":"Li","limit":50}'
  'bandgap:1-3|{"bandgap_min":1.0,"bandgap_max":3.0,"limit":50}'
  'elements:Li,O|{"elements":["Li","O"],"limit":50}'
  'formula+bandgap|{"formula":"Li","bandgap_min":0.5,"bandgap_max":2.0,"limit":50}'
  'cursor:page2|{"formula":"Li","limit":5,"cursor":"100"}'
)

header
for entry in "${QUERIES[@]}"; do
  label="${entry%%|*}"
  body="${entry##*|}"

  total=0
  for ((i=1; i<=RUNS; i++)); do
    t=$(search "$label" "$body")
    total=$(echo "$total + $t" | bc)
  done
  avg=$(echo "scale=4; $total / $RUNS" | bc)
  row "$label" "${avg}s (avg of $RUNS)"
done

echo ""
echo "Stats endpoint:"
curl -s -o /dev/null -w "  Time: %{time_total}s\n" "$BASE_URL/api/stats"

#!/bin/bash
# GoWatch server API load test
#
# Usage:
#   ./loadtest-server.sh [http://localhost:9090]

set -euo pipefail

BASE_URL="${1:-http://localhost:9090}"

if ! command -v hey &>/dev/null; then
  echo "hey is not installed. Run: go install github.com/rakyll/hey@latest"
  exit 1
fi

echo "=== GoWatch server API load test: $BASE_URL ==="

echo ""
echo ">>> GET /api/targets"
hey -n 500 -c 20 "$BASE_URL/api/targets"

echo ""
echo ">>> GET /api/metrics/latest"
hey -n 500 -c 20 "$BASE_URL/api/metrics/latest?name=go_goroutines&instance=demo-app"

echo ""
echo ">>> GET /api/metrics/range (1h)"
hey -n 200 -c 10 "$BASE_URL/api/metrics/range?name=go_goroutines&instance=demo-app&from=$(date -d '1 hour ago' +%s)&to=$(date +%s)&step=1m"

echo ""
echo ">>> GET /api/alerts/active"
hey -n 500 -c 20 "$BASE_URL/api/alerts/active"

echo ""
echo ">>> GET /api/alerts/rules"
hey -n 500 -c 20 "$BASE_URL/api/alerts/rules"

echo ""
echo "=== Done ==="

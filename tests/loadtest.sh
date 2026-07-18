#!/bin/bash
# GoWatch load test — requires https://github.com/rakyll/hey
#
# Usage:
#   chmod +x loadtest.sh
#   ./loadtest.sh

set -euo pipefail

BASE_URL="${1:-http://localhost:8080}"

if ! command -v hey &>/dev/null; then
  echo "hey is not installed. Run: go install github.com/rakyll/hey@latest"
  exit 1
fi

echo "=== Load test: $BASE_URL ==="

echo ""
echo ">>> Health check (GET /healthz)"
hey -n 2000 -c 50 "$BASE_URL/healthz"

echo ""
echo ">>> Orders API (GET /api/orders)"
hey -n 1000 -c 20 "$BASE_URL/api/orders"

echo ""
echo ">>> Metrics endpoint (GET /metrics)"
hey -n 500 -c 10 "$BASE_URL/metrics"

echo ""
echo "=== Done ==="

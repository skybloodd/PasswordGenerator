#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p artifacts/lab10
case "${1:-}" in
 unit) go test -json -count=1 -timeout=90s ./internal/password ./internal/config | tee artifacts/lab10/unit.jsonl ;;
 integration) go test -json -count=1 -timeout=90s ./internal/settings ./internal/telegram | tee artifacts/lab10/integration.jsonl ;;
 e2e|load) timeout 120s go run ./scripts/process_checks.go "$1" --out "artifacts/lab10/$1.json" | tee "artifacts/lab10/$1.log" ;;
 all) go test -json -count=1 -shuffle=on -timeout=90s -coverprofile=artifacts/lab10/coverage.out ./... | tee artifacts/lab10/tests.jsonl; go tool cover -func=artifacts/lab10/coverage.out > artifacts/lab10/coverage.txt; go test -race -count=1 -timeout=120s ./... 2>&1 | tee artifacts/lab10/race.log; go vet ./...; "$0" e2e ;;
 *) echo 'Usage: scripts/lab10.sh unit|integration|e2e|load|all' >&2; exit 2 ;;
esac

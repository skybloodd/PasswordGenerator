#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p results
go test -count=1 -coverprofile=results/coverage.out ./... 2>&1 | tee results/coverage-tests.log
go tool cover -func=results/coverage.out 2>&1 | tee results/coverage.txt

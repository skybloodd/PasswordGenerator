#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p results
go list -m all > results/dependencies.txt
if ! command -v govulncheck >/dev/null 2>&1; then echo 'Missing govulncheck; install: go install golang.org/x/vuln/cmd/govulncheck@latest' >&2; exit 2; fi
govulncheck ./... 2>&1 | tee results/dependencies-scan.log

#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p results
if ! command -v gosec >/dev/null 2>&1; then echo 'Missing gosec; install: go install github.com/securego/gosec/v2/cmd/gosec@latest' >&2; exit 2; fi
gosec -nosec-require-justification -nosec-require-rules -fmt=text ./... 2>&1 | tee results/sast.log

#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p results
# Dynamic boundary check: integration tests exercise HTTP requests against a local mock Telegram API.
go test -count=1 -run 'TestTelegramAPIRequestAndCommandParsing|TestEvaluateDoesNotPersistOrReturnInput|TestWorkerPoolPreservesUserOrder' ./internal/telegram 2>&1 | tee results/dast-local.log

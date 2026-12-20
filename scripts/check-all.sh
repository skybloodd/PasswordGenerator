#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
./scripts/test.sh
./scripts/race.sh
./scripts/coverage.sh
go vet ./...
./scripts/sast.sh
./scripts/dependencies.sh
./scripts/secrets.sh
./scripts/dast.sh

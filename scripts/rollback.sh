#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
old=${1:?previous verified digest required}; commit=${2:?previous commit required}
bash scripts/deploy.sh "$old" "$commit"
cp artifacts/lab12/deployment.txt artifacts/lab12/rollback.txt

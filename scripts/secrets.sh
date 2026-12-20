#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p results
if ! command -v gitleaks >/dev/null 2>&1; then echo 'Missing gitleaks; install from https://github.com/gitleaks/gitleaks' >&2; exit 2; fi
gitleaks detect --no-git --source . --config .gitleaks.toml --redact --report-format json --report-path results/secrets.json

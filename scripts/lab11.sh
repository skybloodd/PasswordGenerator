#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
case "${1:-}" in
 dynamic) timeout 120s go run ./scripts/process_checks.go security --out artifacts/security/after/dynamic.json ;;
 ast) mkdir -p artifacts/security/{before,after}; tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; go build -o "$tmp/ast" ./tools/staticcheck; for phase in before after; do target=.; [[ "$phase" == before ]] && target=artifacts/security/baseline-source; rc=0; "$tmp/ast" "$target" > "artifacts/security/$phase/local-ast.json" || rc=$?; echo "$rc" > "artifacts/security/$phase/local-ast-exit.txt"; done ;;
 gosec) command -v gosec >/dev/null || { echo 'Install gosec first (see README)' >&2; exit 2; }; mkdir -p artifacts/security/{before,after}; gosec -version > artifacts/security/gosec-version.txt; root=$PWD; failed=0; for phase in before after; do target=$root; [[ "$phase" == before ]] && target=$root/artifacts/security/baseline-source; rc=0; (cd "$target" && timeout 120s gosec -fmt=json -out="$root/artifacts/security/$phase/gosec.json" ./cmd/... ./internal/...) > "$root/artifacts/security/$phase/gosec.log" 2>&1 || rc=$?; echo "$rc" > "artifacts/security/$phase/gosec-exit.txt"; if [[ "$rc" != 0 ]]; then failed=1; fi; done; exit "$failed" ;;
 *) echo 'Usage: scripts/lab11.sh dynamic|ast|gosec' >&2; exit 2 ;;
esac

#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p artifacts/lab12/security
out=artifacts/lab12/security
status=0
for tool in gosec govulncheck gitleaks; do
 command -v "$tool" >/dev/null || { echo "Missing $tool" | tee "$out/$tool.log"; status=1; }
done
(( status == 0 )) || exit 1
{ gosec -version; govulncheck -version; gitleaks version; } > "$out/versions.txt" 2>&1
rc=0
timeout 180s gosec -fmt=json -out="$out/gosec.json" ./cmd/... ./internal/... > "$out/gosec.log" 2>&1 || rc=$?
echo "$rc" > "$out/gosec.exit"; (( rc == 0 )) || status=1
# JSON report must exist and contain no unresolved findings or package errors.
if ! jq -e '(.Issues|type=="array" or .==null) and ((.Issues // [])|length==0) and ((.Golang_errors // {})|length==0) and (.Stats.files>0)' "$out/gosec.json" >/dev/null; then status=1; fi
rc=0
timeout 180s govulncheck ./... > "$out/govulncheck.log" 2>&1 || rc=$?
echo "$rc" > "$out/govulncheck.exit"; (( rc == 0 )) || status=1
rc=0
timeout 120s gitleaks git --redact --report-format json --report-path "$out/gitleaks.json" . > "$out/gitleaks.log" 2>&1 || rc=$?
echo "$rc" > "$out/gitleaks.exit"; (( rc == 0 )) || status=1
exit "$status"

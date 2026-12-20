#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
image=${1:?image required}; revision=${2:?revision required}
mkdir -p artifacts/lab12
[[ $(docker run --rm "$image" --version) == "$revision" ]]
export SMOKE_IMAGE="$image"
export SMOKE_PREFIX="passwordbot-smoke-$$"
wrapper=$(mktemp)
trap 'docker ps -aq --filter "name=^/${SMOKE_PREFIX}-" | xargs -r docker rm -f >/dev/null; rm -f "$wrapper"' EXIT
cat > "$wrapper" <<'WRAP'
#!/usr/bin/env bash
set -euo pipefail
while (( $# )); do
 case "$1" in
 -test-api) api=$2; shift 2;;
 -policy) shift 2;;
 -settings) settings=$2; shift 2;;
 *) exit 2;;
 esac
done
exec docker run --rm --name "${SMOKE_PREFIX}-$$" --network host --user "$(id -u):$(id -g)" --cap-drop ALL --security-opt no-new-privileges --mount "type=bind,src=$PWD,dst=$PWD" "$SMOKE_IMAGE" -test-api "$api" -settings "$settings" -policy /app/config/policy.json
WRAP
chmod +x "$wrapper"
timeout 120s go run ./scripts/process_checks.go e2e --binary "$wrapper" --revision "$revision" --out artifacts/lab12/container-smoke.json

#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
image=${1:?digest required}; revision=${2:?commit required}
[[ "$image" =~ ^ghcr\.io/[a-z0-9._/-]+@sha256:[a-f0-9]{64}$ && "$revision" =~ ^[a-f0-9]{40}$ ]]
base=${BOT_DEPLOY_DIR:-$HOME/passwordbot-deploy}
[[ $(id -u) != 0 ]] || { echo "Run as a dedicated non-root user" >&2; exit 1; }
name=passwordbot-lab12
mkdir -p "$base/data" artifacts/lab12
chmod 700 "$base" "$base/data"
[[ -f "$base/bot.env" && $(stat -c %a "$base/bot.env") == 600 ]]
exec 9>"$base/deploy.lock"; flock -n 9
docker pull "$image"
[[ $(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image") == "$revision" ]]
bash scripts/container-smoke.sh "$image" "$revision"
old=$(docker inspect --format '{{.Config.Image}}' "$name" 2>/dev/null || :)
printf '%s\n' "$old" > artifacts/lab12/previous-image.txt
if [[ -n "$old" ]]; then docker rm -f "$name" >/dev/null; fi
id=$(docker run -d --name "$name" --restart unless-stopped --user "$(id -u):$(id -g)" --cap-drop ALL --security-opt no-new-privileges --env-file "$base/bot.env" --mount "type=bind,src=$base/data,dst=/app/data" "$image")
printf '%s\n' "$id" > artifacts/lab12/deployment-id.txt
for ((i=0;i<45;i++)); do
 if docker logs "$name" 2>&1 | grep -F '"msg":"bot ready"' | grep -F "\"revision\":\"$revision\"" >/dev/null; then
  [[ $(docker exec "$name" /app/bot --version) == "$revision" ]]
  printf 'commit=%s\nimage=%s\ncontainer=%s\nready=true\n' "$revision" "$image" "$id" > artifacts/lab12/deployment.txt
  printf '%s\n' "$image" > "$base/current-image"
  exit 0
 fi
 sleep 2
done
docker logs "$name" > artifacts/lab12/deploy-failure.log 2>&1
exit 1

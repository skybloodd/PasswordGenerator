#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p artifacts/lab12
image=${1:?}; revision=${2:?}
[[ "$image" =~ ^ghcr\.io/[a-z0-9._/-]+@sha256:[a-f0-9]{64}$ && "$revision" =~ ^[a-f0-9]{40}$ ]]
[[ "$DEPLOY_HOST" =~ ^[a-zA-Z0-9][a-zA-Z0-9.-]+$ && "$DEPLOY_USER" =~ ^[a-z_][a-z0-9_-]*$ ]]
[[ -n "$DEPLOY_KEY" && -n "$DEPLOY_KNOWN_HOSTS" ]]
tmp=$(mktemp -d); chmod 700 "$tmp"; trap 'rm -rf "$tmp"' EXIT
printf '%s\n' "$DEPLOY_KEY" > "$tmp/key"; chmod 600 "$tmp/key"
printf '%s\n' "$DEPLOY_KNOWN_HOSTS" > "$tmp/known_hosts"
ssh_args=(-i "$tmp/key" -o BatchMode=yes -o StrictHostKeyChecking=yes -o "UserKnownHostsFile=$tmp/known_hosts" -o ConnectTimeout=10 -o IdentitiesOnly=yes)
target="$DEPLOY_USER@$DEPLOY_HOST"
remote=$(ssh "${ssh_args[@]}" "$target" 'mktemp -d /tmp/passwordbot-deploy.XXXXXXXX')
[[ "$remote" =~ ^/tmp/passwordbot-deploy\.[a-zA-Z0-9]+$ ]]
cleanup() { ssh "${ssh_args[@]}" "$target" "rm -rf -- '$remote'" >/dev/null 2>&1 || :; rm -rf "$tmp"; }
trap cleanup EXIT
tar -czf - scripts/deploy.sh scripts/container-smoke.sh scripts/process_checks.go | ssh "${ssh_args[@]}" "$target" "tar -xzf - -C '$remote'"
rc=0
ssh "${ssh_args[@]}" "$target" "cd '$remote' && bash scripts/deploy.sh '$image' '$revision'" > artifacts/lab12/deploy.log 2>&1 || rc=$?
# Fetch remote evidence even on failed deployment.
ssh "${ssh_args[@]}" "$target" "cd '$remote' && tar -czf - artifacts/lab12" > "$tmp/evidence.tgz"
tar -xzf "$tmp/evidence.tgz" -C .
exit "$rc"

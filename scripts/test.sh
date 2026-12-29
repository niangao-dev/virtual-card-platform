#!/usr/bin/env bash
# 全部检查：gofmt、go vet、Go 测试、前端类型检查与构建。都在容器里跑，不改仓库文件。
# 前后端互不依赖，同时跑；任何一边失败，脚本就失败。
set -euo pipefail
REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

ID="virtual-card-platform-test-$$"
cleanup() {
  docker rm -f "$ID-pg" >/dev/null 2>&1 || true
  docker network rm "$ID" >/dev/null 2>&1 || true
}
trap cleanup EXIT

check_server() {
  # 一次性的数据库，放在内存里
  docker network create "$ID" >/dev/null || return 1
  docker run -d --name "$ID-pg" --network "$ID" --tmpfs /var/lib/postgresql/data \
    -e POSTGRES_PASSWORD=test -e POSTGRES_DB=vcp_test postgres:15 -c fsync=off >/dev/null || return 1
  for _ in $(seq 60); do
    docker exec "$ID-pg" pg_isready -q -h 127.0.0.1 && break
    sleep 0.5
  done
  docker run --rm --network "$ID" -v "$REPO/server:/src:ro" -w /src -e CGO_ENABLED=0 \
    -e TEST_DATABASE_URL="postgresql://postgres:test@$ID-pg:5432/vcp_test?sslmode=disable" \
    -v virtual-card-platform-gocache:/go -v virtual-card-platform-buildcache:/root/.cache/go-build \
    golang:1.27-alpine sh -c 'test -z "$(gofmt -l . | tee /dev/stderr)" && go vet ./... && go test -count=1 ./...'
}

check_web() {
  docker run --rm -v "$REPO/web:/src:ro" -v virtual-card-platform-npmcache:/root/.npm node:22-alpine sh -c '
    mkdir /work && cd /src && tar --exclude=./node_modules --exclude=./dist -cf - . | tar -xf - -C /work &&
    cd /work && npm ci --prefer-offline --no-audit --no-fund && npm run build'
}

check_server & server_pid=$!
check_web & web_pid=$!
status=0
wait "$server_pid" || { echo '后端检查失败' >&2; status=1; }
wait "$web_pid" || { echo '前端检查失败' >&2; status=1; }
exit "$status"

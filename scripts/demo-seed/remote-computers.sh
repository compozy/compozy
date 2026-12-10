#!/usr/bin/env bash
# Start three isolated Linux daemons and expose the controller Web UI on this computer.
set -euo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
cd "$repo"
umask 077
lab=$(mktemp -d "${TMPDIR:-/tmp}/compozy-remote-demo.XXXXXX")
network=
database=
runtime=
cleanup() {
  set +e
  if [[ -n $runtime ]]; then docker rm --force "$runtime" >/dev/null; fi
  if [[ -n $database ]]; then docker rm --force "$database" >/dev/null; fi
  if [[ -n $network ]]; then docker network rm "$network" >/dev/null; fi
  rm -rf -- "$lab"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

arch=$(docker version --format '{{.Server.Arch}}')
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -tags integration -o "$lab/remotetest" \
  ./internal/testutil/remotetest/cmd/remotetest
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -o "$lab/acpmock-driver" \
  ./internal/testutil/acpmock/cmd/acpmock-driver
ln -s remotetest "$lab/compozy"
assets=github.com/compozy/compozy-web-assets
if [[ -z ${COMPOZY_WEB_DIST_DIR:-} ]]; then
  go mod download "$assets"
  COMPOZY_WEB_DIST_DIR="$(go list -m -f '{{.Dir}}' "$assets")/dist"
fi

network=$(docker network create "northstar-${lab##*.}")
pg_password=$(od -An -N24 -tx1 /dev/urandom | tr -d '[:space:]')
database=$(docker run --detach --rm --network "$network" --network-alias database \
  -e "POSTGRES_PASSWORD=$pg_password" postgres:17-alpine)
for ((i=0; i<60; i++)); do
  if docker exec "$database" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
  sleep 1
done
runtime=$(docker run --detach --rm --init --network "$network" -p 127.0.0.1::8070 \
  --mount "type=bind,src=$lab,dst=/demo/bin,readonly" \
  --mount "type=bind,src=$COMPOZY_WEB_DIST_DIR,dst=/demo/web,readonly" \
  --mount "type=bind,src=$repo/scripts/demo-seed/remote-computers.mjs,dst=/demo/start.mjs,readonly" \
  -e COMPOZY_TEST_DAEMON_BIN=/demo/bin/compozy -e COMPOZY_TEST_ACPMOCK_DRIVER_BIN=/demo/bin/acpmock-driver \
  -e COMPOZY_WEB_DIST_DIR=/demo/web \
  -e "COMPOZY_CLOUD_TEST_POSTGRES=postgres://postgres:$pg_password@database/postgres?sslmode=disable" \
  node:24.22.1-bookworm sleep infinity)
published=$(docker port "$runtime" 8070/tcp)
docker exec -e "DEMO_PUBLISHED_URL=http://$published" -e "DEMO_RUNTIME=$runtime" "$runtime" node /demo/start.mjs

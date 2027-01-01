#!/bin/sh
set -eu

# Run from the repo root. The artifact is a public release, verified before use.
: "${CODEX_ARM64_ARCHIVE:?Set the local path to codex-npm-linux-arm64-0.180.0.tgz}"
: "${GAO_VERIFIER_TEST_IMAGE:?Set the local ARM64 verifier image ID}"
case "${GAO_CODEX_PROBE_CASE:-all}" in
  all) probe_pattern='^TestNativeCodexARM64$/^(text|developer)$' ;;
  text) probe_pattern='^TestNativeCodexARM64$/^text$' ;;
  developer) probe_pattern='^TestNativeCodexARM64$/^developer$' ;;
  managed|appliance-image) probe_pattern= ;;
  *) echo "GAO_CODEX_PROBE_CASE must be all, text, developer, managed or appliance-image" >&2; exit 2 ;;
esac
case "$GAO_VERIFIER_TEST_IMAGE" in sha256:*) ;; *) exit 2 ;; esac
expected=c023b0091a4ecbd300f3dccdda38c65b325149569afd3b23878a151ee6372c12
actual=$(shasum -a 256 "$CODEX_ARM64_ARCHIVE")
[ "${actual%% *}" = "$expected" ] || { echo "Codex archive checksum mismatch" >&2; exit 2; }
[ "$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$GAO_VERIFIER_TEST_IMAGE")" = linux/arm64 ]
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
chmod 755 "$scratch"
tar -xzf "$CODEX_ARM64_ARCHIVE" -C "$scratch"
if [ -z "$probe_pattern" ]; then
  # Offline image: bridge, pinned Codex and the synthetic model. No test binary.
  mkdir "$scratch/image"
  CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o "$scratch/image/" ./cmd/agent-bridge ./cmd/codex-offline-fixture
  base_tag="gao-local-probe-base:$$"
  probe_tag="gao-local-app-server-probe:$$"
  trap 'docker image rm "$probe_tag" "$base_tag" >/dev/null 2>&1 || true; rm -rf "$scratch"' EXIT
  docker tag "$GAO_VERIFIER_TEST_IMAGE" "$base_tag"
  mv "$scratch/package/vendor/aarch64-unknown-linux-musl" "$scratch/image/codex"
  cat >"$scratch/image/Dockerfile" <<DOCKERFILE
FROM $base_tag
COPY codex /opt/gao/codex
COPY agent-bridge codex-offline-fixture /opt/gao/
DOCKERFILE
  docker build --pull=false --network none --platform linux/arm64 --tag "$probe_tag" "$scratch/image"
  if [ "$GAO_CODEX_PROBE_CASE" = appliance-image ]; then
    docker tag "$probe_tag" go-agent-codex-offline:0.180.0
    docker image inspect --format '{{.Id}}' go-agent-codex-offline:0.180.0
    exit
  fi
  GAO_CODEX_RUNTIME_IMAGE="$(docker image inspect --format '{{.Id}}' "$probe_tag")" \
    go test -race ./internal/provider/codex ./internal/acceptance -run '^TestCodexAppServer' -count=1 -v
  exit
fi
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go test -c -o "$scratch/native.test" ./internal/provider/codex
docker run --rm --pull=never --platform linux/arm64 --network none --read-only \
  --cap-drop ALL --security-opt no-new-privileges --user 10001:10001 --init \
  --cpus 2 --memory 1g --pids-limit 128 \
  --tmpfs /tmp:rw,nosuid,nodev,mode=1777,size=128m \
  --tmpfs /probe:rw,nosuid,nodev,uid=10001,gid=10001,mode=0700,size=64m \
  --mount "type=bind,src=$scratch,dst=/fixtures,readonly" \
  --env GAO_CODEX_NATIVE_PROBE=1 --entrypoint /fixtures/native.test \
  "$GAO_VERIFIER_TEST_IMAGE" -test.run "$probe_pattern" -test.v -test.timeout 60s

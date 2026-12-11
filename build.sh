#!/usr/bin/env bash
# Build rsk with the remote daemon embedded. Usage:
#   ./build.sh [platforms]
set -euo pipefail
cd "$(dirname "$0")"

platforms="${1:-linux/amd64,linux/arm64,linux/arm,linux/386,darwin/amd64,darwin/arm64,freebsd/amd64,windows/amd64,windows/arm64}"
version="$(sed -n 's/^var Version = "\(.*\)"/\1/p' internal/version/version.go | head -1)"
commit="${GITHUB_SHA:-$(git rev-parse HEAD 2>/dev/null || echo dev)}"
if [ -z "${GITHUB_SHA:-}" ] && [ -n "$(git status --porcelain 2>/dev/null)" ]; then
  commit="${commit}-dirty"
fi
build_time="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
ldflags="-X remote-skill/internal/version.Version=${version} -X remote-skill/internal/version.Commit=${commit} -X remote-skill/internal/version.BuildTime=${build_time}"

echo "version ${version}"
go run ./tools/pack -platforms "${platforms}" -commit "${commit}" -build-time "${build_time}"

mkdir -p dist
go build -trimpath -ldflags "${ldflags}" -o dist/rsk ./cmd/rsk
go build -trimpath -ldflags "${ldflags}" -o dist/rskilld ./cmd/rskilld
for target in \
  linux/amd64 linux/arm64 \
  darwin/amd64 darwin/arm64 \
  windows/amd64 windows/arm64
do
  goos="${target%/*}"
  goarch="${target#*/}"
  ext=""
  if [ "$goos" = "windows" ]; then
    ext=".exe"
  fi
  out="dist/rsk_${goos}_${goarch}${ext}"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
    go build -trimpath -ldflags "${ldflags}" -o "$out" ./cmd/rsk
done
(
  cd dist
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum rsk_* >SHA256SUMS.txt
  else
    shasum -a 256 rsk_* >SHA256SUMS.txt
  fi
)
if [ -n "${RSK_RELEASE_SIGNING_KEY_FILE:-}" ]; then
  go run ./tools/releasesign sign \
    -key "${RSK_RELEASE_SIGNING_KEY_FILE}" \
    -file dist/SHA256SUMS.txt \
    -out dist/SHA256SUMS.txt.sig
fi
ls -l dist
echo "done. try: dist/rsk version"

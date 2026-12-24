#!/bin/sh
set -eu

output="${1:-dist/releases}"
targets="${2:-$(go env GOOS)/$(go env GOARCH)}"
version="${MEERKIT_VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
git_commit=$(git rev-parse --verify HEAD 2>/dev/null || echo unknown)
mkdir -p "$output"
output=$(cd "$output" && pwd)

npm --prefix web run build

old_ifs=$IFS
IFS=','
for target in $targets; do
  IFS=$old_ifs
  goos=${target%/*}
  goarch=${target#*/}
  [ "$goos" != "$target" ] || { echo "Invalid target: $target" >&2; exit 1; }
  stage=$(mktemp -d "${TMPDIR:-/tmp}/meerkit-release.XXXXXX")
  release_name="meerkit-$goos-$goarch"
  release_dir="$stage/$release_name"
  mkdir -p "$release_dir/plugins"
  binary="meerkit"
  plugincheck_binary="meerkit-plugincheck"
  [ "$goos" = "windows" ] && binary="meerkit.exe"
  [ "$goos" = "windows" ] && plugincheck_binary="meerkit-plugincheck.exe"
  GOOS="$goos" GOARCH="$goarch" CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$release_dir/$binary" .
  GOOS="$goos" GOARCH="$goarch" CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$release_dir/$plugincheck_binary" ./cmd/plugincheck
  scripts/package-plugins.sh "$release_dir/plugins" "$goos/$goarch"
  cp README.md README.en.md LICENSE config.example.yaml "$release_dir/"
  printf 'version=%s\ngit_commit=%s\ntarget=%s/%s\n' "$version" "$git_commit" "$goos" "$goarch" > "$release_dir/BUILD_INFO.txt"
  if [ "$goos" = "windows" ]; then
    (cd "$stage" && zip -qr "$release_name.zip" "$release_name")
    mv -f "$stage/$release_name.zip" "$output/$release_name.zip"
  else
    COPYFILE_DISABLE=1 tar -C "$stage" -czf "$stage/$release_name.tar.gz" "$release_name"
    mv -f "$stage/$release_name.tar.gz" "$output/$release_name.tar.gz"
  fi
  rm -rf "$stage"
  IFS=','
done
IFS=$old_ifs

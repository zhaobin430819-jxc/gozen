#!/bin/sh
# 从每个历史标签构建旧程序，使用独立的运行目录和旧配置双向验证。
set -eu
. ./integration/version.sh
export GOWORK=off
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
make build-web build-app build-cli BIN_DIR="$work/new" VERSION="$VERSION" COMMIT="$COMMIT"
actual=$("$work/new/gozen" version)
check_build "$actual" "gozen version"

for base in v0.4.2 v1.0.0-rc.1 v1.0.0; do
  dir="$work/$base"
  mkdir -p "$dir/old"
  base_commit=$(git rev-parse "refs/tags/$base^{commit}")
  git archive --format=tar -o "$dir/base.tar" "$base_commit"
  tar -xf "$dir/base.tar" -C "$dir/old"
  make -C "$dir/old" build-web build-app build-cli BIN_DIR="$dir/old/bin" VERSION="$base" COMMIT="$base_commit"
  # 新命令在旧骨架上新增第三端，保留已有模块。
  "$dir/old/bin/gozen" init example.com/legacy --dir "$dir/shop"
  "$dir/old/bin/gozen" module order --dir "$dir/shop"
  "$work/new/gozen" middleware audit --shared --dir "$dir/shop"
  "$work/new/gozen" middleware audit --bff web --dir "$dir/shop"
  "$work/new/gozen" bff admin --module order --dir "$dir/shop"
  (
    cd "$dir/shop"
    go test ./internal/bff/middleware ./internal/bff/web_bff/middleware ./internal/bff/admin_bff/...
    go build -o bin/admin_bff ./cmd/admin_bff
    bin/admin_bff config validate --env prod
  )
  GOZEN_BASE_VERSION="$base" GOZEN_BASE_COMMIT="$base_commit" GOZEN_UPGRADE_DIR="$work" \
    go test -count=1 -tags=integration,upgrade -run '^TestUpgradeRollback$' -v ./integration
done

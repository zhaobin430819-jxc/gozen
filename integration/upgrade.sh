#!/bin/sh
# 只使用指定标签的已提交源码，旧版与当前工作区各自构建到临时目录。
set -eu
. ./integration/version.sh
export GOWORK=off
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/old"
git archive --format=tar -o "$work/base.tar" refs/tags/v0.4.2
tar -xf "$work/base.tar" -C "$work/old"
base_commit=$(git rev-parse 'v0.4.2^{}')
make -C "$work/old" build-web build-app build-cli BIN_DIR="$work/old/bin" VERSION=v0.4.2 COMMIT="$base_commit"
make build-web build-app build-cli BIN_DIR="$work/new" VERSION="$VERSION" COMMIT="$COMMIT"
actual=$("$work/new/gozen" version)
check_build "$actual" "gozen version"
# 新命令在旧骨架上新增第三端，保留已有模块。
"$work/old/bin/gozen" init example.com/legacy --dir "$work/shop"
"$work/old/bin/gozen" module order --dir "$work/shop"
"$work/new/gozen" bff admin --module order --dir "$work/shop"
(
  cd "$work/shop"
  go test ./internal/bff/admin_bff/...
  go build -o bin/admin_bff ./cmd/admin_bff
  bin/admin_bff config validate --env prod
)
GOZEN_BASE_COMMIT="$base_commit" GOZEN_UPGRADE_DIR="$work" go test -count=1 -tags=integration,upgrade -run '^TestUpgradeRollback$' -v ./integration

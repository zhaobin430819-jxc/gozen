#!/bin/sh
# 只对本次构建的可信目录打包。解压到空目录，校验通过后才保留归档。
set -eu
. ./integration/version.sh
cli=$1
dist=$2
output=$3
if [ -e "$output" ] || [ -L "$output" ]; then
  echo "发布包路径已存在 $output" >&2
  exit 1
fi
if [ "$(basename "$dist")" != "$VERSION" ]; then
  echo "发布目录名称必须与版本一致" >&2
  exit 1
fi
work=$(mktemp -d "$(dirname "$output")/.package.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
archive="$work/gozen.tar.gz"
tar -C "$(dirname "$dist")" -czf "$archive" "$VERSION"
mkdir "$work/unpacked"
tar -C "$work/unpacked" -xzf "$archive"
root="$work/unpacked/$VERSION"
"$cli" verify "$root"
# 通用 verify 允许按需构建子集，正式交付必须包含四个平台的全部命令。
for platform in darwin-amd64 darwin-arm64 linux-amd64 linux-arm64; do
  for program in app_bff web_bff worker gozen; do
    test -x "$root/$platform/$program" || { echo "缺少 $platform/$program" >&2; exit 1; }
  done
done
test "$(wc -l < "$root/SHA256SUMS")" -eq 16
host="$root/$(go env GOHOSTOS)-$(go env GOHOSTARCH)"
check_distribution "$host"
# 使用归档内的 CLI 验证嵌入骨架、第三端构建及真实 HTTP 请求。
sh examples/booking/create.sh "$host/gozen"
ln "$archive" "$output"
echo "发布包验收通过 $output"

# 从调用方继承构建标识，直接执行脚本时使用与 Makefile 相同的默认值。
: "${VERSION:=dev}"
: "${COMMIT:=$(git rev-parse --short HEAD 2>/dev/null || echo unknown)}"
export VERSION COMMIT

# 接受本机命令或容器中程序的版本输出，精确匹配程序名、版本及提交。
check_build() {
  case "$1" in
    "$2 $VERSION commit=$COMMIT built="*) printf '%s\n' "$1" ;;
    *) printf '构建标识不符，期望 %s %s commit=%s，实际 %s\n' "$2" "$VERSION" "$COMMIT" "$1" >&2; return 1 ;;
  esac
}

check_distribution() {
  for command_name in web_bff app_bff worker gozen; do
    label=$command_name
    if [ "$command_name" = gozen ]; then label="gozen version"; fi
    actual=$("$1/$command_name" version) || return 1
    check_build "$actual" "$label" || return 1
  done
}

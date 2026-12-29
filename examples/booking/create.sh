#!/bin/sh
# 传入空目录时保留项目，未指定时仅在临时目录验收。
set -eu
cli=${1:?请指定 gozen 路径}
project=${2:-}
if [ -z "$project" ]; then
  project=$(mktemp -d)
  trap 'rm -rf "$project"' EXIT
fi
export GOWORK=off
"$cli" init example.com/booking --dir "$project"
"$cli" bff booking --port 8182 --dir "$project"
routes="$project/internal/bff/booking_bff/router"
for file in booking.go booking_test.go; do
  sed 's|gozen.com/framework/|example.com/booking/|g' "examples/booking/$file" > "$routes/$file"
done
# 只修改本次新建的端，保留生成器提供的 Hello 和中间件。
sed '/RegisterHello(api,/a\
 RegisterBookings(api, deps.HTTP)
' "$routes/router.go" > "$routes/router.go.tmp"
grep -q 'RegisterBookings(api,' "$routes/router.go.tmp"
mv "$routes/router.go.tmp" "$routes/router.go"
gofmt -w "$routes"
(
cd "$project"
go test -race ./internal/bff/booking_bff/...
go build -o bin/booking_bff ./cmd/booking_bff
bin/booking_bff config validate --env dev
)
if [ -z "${2:-}" ]; then
  GOZEN_BOOKING_DIR="$project" go test -count=1 -tags=integration,booking -run '^TestGeneratedBooking$' -v ./integration
fi

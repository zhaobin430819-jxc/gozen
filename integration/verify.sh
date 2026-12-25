#!/bin/sh
# 仅在临时容器、临时生成目录中进行发布前联调。
set -eu
GOZEN_TEST_PASSWORD="$(openssl rand -hex 20)"
export GOZEN_TEST_PASSWORD
project="gozen-check-$(openssl rand -hex 6)"
compose() {
  docker compose -p "$project" -f integration/compose.yaml "$@"
}
work="$(mktemp -d)"
cleanup() {
  compose down -v
  rm -rf "$work"
}
trap cleanup EXIT
compose up -d --wait --wait-timeout 100
mysql_addr="$(compose port mysql 3306)"
export INTEGRATION_MYSQL_DSN="gozen_test:${GOZEN_TEST_PASSWORD}@tcp($mysql_addr)/gozen_test?parseTime=true"
INTEGRATION_REDIS_ADDR="$(compose port redis 6379)"
export INTEGRATION_REDIS_ADDR
export INTEGRATION_REDIS_PASSWORD="" INTEGRATION_REDIS_USERNAME=""
collector_addr="$(compose port collector 4318)"
export OTEL_EXPORTER_OTLP_TRACES_ENDPOINT="http://$collector_addr/v1/traces"
go test -race -tags=integration -count=1 -timeout 150s ./integration ./examples/hello/hellomysql
compose logs collector | grep -q 'gozen-otlp-check'
cp go.mod go.sum "$work/"
go build -o "$work/modelgen" ./tools/modelgen
cfg="$PWD/configs/web_bff/dev.yaml"
(
  cd "$work"
  WEB_BFF_MYSQL_DSN="$INTEGRATION_MYSQL_DSN" ./modelgen -config "$cfg" -tables hello_templates
  go test ./internal/generated/...
)

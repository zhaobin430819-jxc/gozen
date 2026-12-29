#!/bin/sh
# 仅在临时容器、临时生成目录中进行发布前联调。
set -eu
. ./integration/version.sh
GOZEN_TEST_PASSWORD="$(openssl rand -hex 20)"
GOZEN_ADMIN_PASSWORD="$(openssl rand -hex 20)"
export GOZEN_ADMIN_PASSWORD
project="gozen-check-$(openssl rand -hex 6)"
export GOZEN_TEST_PASSWORD GOZEN_WEB_PORT="" GOZEN_APP_PORT=""
compose() {
  docker compose --env-file /dev/null -p "$project" -f integration/compose.yaml "$@"
}
work="$(mktemp -d)"
cleanup() {
  status=$?
  trap - EXIT INT TERM HUP
  compose down -v --rmi local || status=1
  rm -rf "$work" || status=1
  # 防止故障注入的预期退出码掩盖清理失败。
  for kind in container network volume; do
    flags=-q
    if [ "$kind" = container ]; then flags=-aq; fi
    ids="$(docker "$kind" ls "$flags" --filter "label=com.docker.compose.project=$project")" || status=1
    if [ -n "$ids" ]; then
      echo "$project 仍有残留 $kind" >&2
      status=1
    fi
  done
  images="$(docker image ls -q --filter "reference=$project-*:*")" || status=1
  if [ -n "$images" ] || [ -e "$work" ]; then
    echo "$project 仍有残留镜像或生成目录" >&2
    status=1
  fi
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

compose up --build -d --wait --wait-timeout 100
if [ "${1:-}" = --fail-after-start ]; then
  echo "模拟联调失败，检查 $project 清理结果" >&2
  exit 42
fi

for program in web_bff app_bff worker; do
  service=$program
  if [ "$program" = worker ]; then service=web_bff; fi
  actual=$(compose exec -T "$service" "/app/bin/$program" version)
  check_build "$actual" "$program"
done

# Worker 共享构建镜像，独立校验配置，不在 BFF 进程中启动消费或定时任务。
compose exec -T web_bff /app/bin/worker config validate --env prod
probe() {
  code="$(curl --noproxy '*' -sS --max-time 3 -o /dev/null -w '%{http_code}' "http://$addr/$1")"
  echo "$service /$1 $code"
  test "$code" = "$2"
}
for service in web_bff app_bff; do
  case "$service" in
    web_bff) port=8380 ;;
    app_bff) port=8381 ;;
  esac
  addr="$(compose port "$service" "$port")"
  curl --noproxy '*' -fsS --max-time 3 --retry 10 --retry-connrefused --retry-delay 1 "http://$addr/readyz" >/dev/null
  probe healthz 200
  probe readyz 200
  probe docs 404
  probe openapi.json 404
  id="$(compose ps -q "$service")"
  compose stop "$service"
  test "$(docker inspect -f '{{.State.ExitCode}}' "$id")" = 0
  compose logs "$service" | grep -q 'server stopped'
done

mysql_addr="$(compose port mysql 3306)"
export INTEGRATION_MYSQL_DSN="gozen_test:${GOZEN_TEST_PASSWORD}@tcp($mysql_addr)/gozen_test?parseTime=true"
replica_addr="$(compose port replica 3306)"
export INTEGRATION_REPLICA_DSN="gozen_test:${GOZEN_TEST_PASSWORD}@tcp($replica_addr)/gozen_test?parseTime=true"
GOZEN_PRIMARY_CONTAINER="$(compose ps -q mysql)"
GOZEN_REPLICA_CONTAINER="$(compose ps -q replica)"
: "${GOZEN_PRIMARY_CONTAINER:?未找到隔离主库容器}"
: "${GOZEN_REPLICA_CONTAINER:?未找到隔离从库容器}"
export GOZEN_PRIMARY_CONTAINER GOZEN_REPLICA_CONTAINER GOZEN_TEST_PROJECT="$project"

# 两端独立初始化同名空库，仅从迁移前的主库位置开始复制。
root_sql() {
  compose exec -T "$1" sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot -Ns'
}
replication_password="$(openssl rand -hex 16)"
position="$(root_sql mysql <<SQL
CREATE USER 'gozen_replica'@'%' IDENTIFIED BY '$replication_password' REQUIRE SSL;
GRANT REPLICATION SLAVE ON *.* TO 'gozen_replica'@'%';
SELECT @@GLOBAL.gtid_executed;
SQL
)"
root_sql replica <<SQL
SET GLOBAL gtid_purged = '+$position';
CHANGE REPLICATION SOURCE TO SOURCE_HOST='mysql', SOURCE_USER='gozen_replica',
  SOURCE_PASSWORD='$replication_password', SOURCE_SSL=1, SOURCE_AUTO_POSITION=1;
SET GLOBAL super_read_only=ON;
START REPLICA;
SQL
INTEGRATION_REDIS_ADDR="$(compose port redis 6379)"
: "${INTEGRATION_REDIS_ADDR:?未找到隔离 Redis 端口}"
export INTEGRATION_REDIS_ADDR GOZEN_TEST_REDIS_ADDR="$INTEGRATION_REDIS_ADDR"
export INTEGRATION_REDIS_PASSWORD="" INTEGRATION_REDIS_USERNAME=""
collector_addr="$(compose port collector 4318)"
export OTEL_EXPORTER_OTLP_TRACES_ENDPOINT="http://$collector_addr/v1/traces"

# 使用独立的可逆迁移演练回退，保留示例表及其数据。
GOBIN="$work" go install -tags='no_clickhouse no_libsql no_mssql no_postgres no_sqlite3 no_vertica no_ydb no_duckdb' github.com/pressly/goose/v3/cmd/goose@v3.27.0
cp -R examples/hello/migrations "$work/migrations"
cat > "$work/migrations/00002_release_probe.sql" <<'SQL'
-- +goose Up
CREATE TABLE release_probe (id INT PRIMARY KEY);
-- +goose Down
DROP TABLE release_probe;
SQL
goose() {
  GOOSE_DRIVER=mysql GOOSE_DBSTRING="$INTEGRATION_MYSQL_DSN" "$work/goose" -env=none -dir "$work/migrations" "$@"
}
list_tables() {
  compose exec -T mysql sh -c 'MYSQL_PWD="$MYSQL_PASSWORD" mysql -u "$MYSQL_USER" -Nse "SHOW TABLES" "$MYSQL_DATABASE"'
}
goose up
list_tables | grep -Fxq release_probe
goose down
goose status
tables="$(list_tables)"
echo "$tables" | grep -Fxq hello_templates
if echo "$tables" | grep -Fxq release_probe; then
  echo "回退后临时表仍存在" >&2
  exit 1
fi

go test -race -tags=integration -count=1 -timeout 150s -v ./integration ./cmd/worker ./internal/worker ./examples/hello/hellomysql
compose logs collector | grep -q 'gozen-otlp-check'
cp go.mod go.sum "$work/"
go build -o "$work/modelgen" ./tools/modelgen
cfg="$PWD/configs/web_bff/dev.yaml"
(
  cd "$work"
  WEB_BFF_MYSQL_DSN="$INTEGRATION_MYSQL_DSN" ./modelgen -config "$cfg" -tables hello_templates
  go test ./internal/generated/...
)
make test-modelgen

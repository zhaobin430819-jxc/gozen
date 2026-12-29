# 从空目录创建座位预约服务

从 GoZen 仓库根目录执行下面的命令。目标目录必须为空或尚未创建。脚本使用 CLI 生成独立模块 `example.com/booking` 和第三端 `booking_bff`，仅向新端的业务组添加预约路由，并测试、编译、校验配置。生成后可移走原始仓库。

```sh
make build-cli VERSION=v1.0.0-rc.1
sh examples/booking/create.sh "$PWD/bin/gozen" ../booking-demo
cd ../booking-demo
bin/booking_bff serve --env dev
```

在另一个终端试用。下列命令需要 curl 和 Python 3。确保本机 8182 端口空闲。可在 [Swagger UI](http://127.0.0.1:8182/docs) 直接调试。

```sh
base=http://127.0.0.1:8182/api/booking/v1/bookings
reserve() {
  curl -sS -H 'Content-Type: application/json' -d '{"seat":3}' "$base"
}
id=$(reserve | python3 -c 'import json,sys; print(json.load(sys.stdin)["data"]["id"])')
curl -fsS "$base/$id"
reserve
curl -fsS -X DELETE "$base/$id"
curl -sS "$base/$id"
reserve
```

| 操作 | 预期 |
| --- | --- |
| 预约、查询 | HTTP 200，业务码 0，返回相同的预约 ID 和座位号 |
| 再次预约同一座位 | HTTP 409，业务码 40901 |
| 取消后查询旧 ID | 取消成功，随后查询返回 HTTP 404 和业务码 40403 |
| 重新预约 | 分配新 ID，之前的取消请求无法删除新记录 |
| 座位超出 1 至 8 或 ID 格式错误 | HTTP 400，业务码 40000 |

[业务逻辑](booking.go)在同一把锁内检查并占座。[回归测试](booking_test.go)覆盖 32 个并发请求争用一个座位、错误响应、取消后重订及 OpenAPI。从框架根目录执行 `make test-example` 可在临时目录生成并启动实际服务，退出后自动清理。[进程测试](../../integration/booking_test.go)在随机回环端口开启幂等，直接用 OpenAPI 的数字示例预约。重复使用同一幂等键返回 40900，更换键后争用已占座位返回 40901，两者的 HTTP 状态都是 409。手动体验时默认关闭幂等。

示例只监听本地回环地址，未做身份校验。知道 ID 的调用方可查询和取消，数据仅存于单个进程，重启清空。对外开放前应验证预约归属，使用数据库事务和唯一约束保证跨副本互斥。停止前台服务使用 Ctrl+C。

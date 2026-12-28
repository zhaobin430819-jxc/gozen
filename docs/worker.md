# Worker、Cron 与后台队列

v0.4.0 用一个独立的 `worker` 可执行文件提供两个前台进程。`serve` 领取并执行任务，`cron` 只按计划投递。两者不启动 Gin，不依赖 Web、App 的生命周期。业务进程也可以直接调用 [Queue.Enqueue](../internal/worker/queue.go)。

## 第一次运行

准备一个允许执行 Lua 脚本的独立 Redis 实例，推荐用隔离的开发库。以下命令使用本机 6379 端口。三个终端都在项目根目录运行，使用相同的配置和环境变量。默认环境为 dev。

先在第一个终端编译并投递两次。`config validate` 只读取配置。投递和查询需要连接 Redis。

```sh
make build-worker
bin/worker version
bin/worker config validate --env dev
bin/worker enqueue hello --id greeting-1 --payload '{"name":"Ada","lang":"en"}'
bin/worker enqueue hello --id greeting-1 --payload '{"name":"Ada","lang":"en"}'
bin/worker status greeting-1
```

新 ID 首次返回 `"created":true`，第二次为 false。未启动消费者时任务应为 queued。省略 `--id` 会生成 UUID。若投递时连接中断，Redis 可能已保存任务。使用错误信息中的 ID 查询状态，重投请保留类型和原始参数，并显式指定相同的 `--id`。自动化投递建议提前生成并保存业务 ID。

在第二个终端启动消费者。

```sh
bin/worker serve --env dev
```

回到第一个终端查询 `bin/worker status greeting-1`。处理器调用共享 Hello 服务，成功后记录状态，不保存问候结果。预期为 `{"id":"greeting-1","kind":"hello","state":"succeeded","attempt":1}`。若要验证重试，可以用新的 ID 投递 `--payload '{"lang":"unknown"}'`，内置仓储找不到模板，将按照配置重试至失败。

在第三个终端按需启动调度器。开发配置每个 UTC 整分钟投递一次 Hello，输出日志包含任务 ID 和是否新建。两个进程可分别使用 Ctrl+C、SIGTERM 或 SIGHUP 停止。

```sh
bin/worker cron --env dev
```

## 配置与隔离

配置路径依次取 `--config`、`WORKER_CONFIG`、`configs/worker/<环境>.yaml`。显式路径相对当前工作目录解析。环境参数只选择默认文件。首次使用 local 时复制 local.example.yaml 为 local.yaml。配置由框架的 `config.LoadFile` 加载，支持 includes、占位符和严格字段检查。

| 配置 | 默认值或示例 | 含义 |
| --- | --- | --- |
| `redis.addr`、`redis.db`、`redis.username` | `127.0.0.1:6379`、0、空 | 可用 `WORKER_REDIS_ADDR`、`WORKER_REDIS_DB`、`WORKER_REDIS_USERNAME` 覆盖。密码只从 `WORKER_REDIS_PASSWORD` 读取 |
| `namespace` | `gozen-dev` | 必填。项目、环境、不同任务集合分别设置。新生成的项目按模块路径与环境生成默认值，可用 `WORKER_NAMESPACE` 覆盖 |
| `concurrency` | 4 | 每个消费者进程最多同时执行的任务数，范围 1 到 256。多进程的并发能力相加 |
| `maxAttempts`、`retryDelay` | 3、1s | 总尝试次数包含首次，范围 1 到 100。确认开始执行时计数。普通失败采用固定延迟重试，等待期间不占用并发槽 |
| `taskTimeout`、`lease` | 30s、15s | 单次执行的协作式超时与领取租期。租期至少 3 秒，处理期间续租 |
| `pollInterval` | 200ms | 队列空闲或领取失败时的轮询间隔，至少 10 毫秒 |
| `retention` | 24h | 终态记录和去重信息的保留时间。等待和运行中的任务不设此过期时间 |
| `drainTimeout` | 30s | 停机等待在途任务的时间。外部进程管理器应额外预留取消与提交时间 |
| `schedules` | [dev 示例](../configs/worker/dev.yaml) | 每项包含唯一名称 name、计划 spec、处理器类型 kind、JSON 字符串 payload。非开发配置默认留空 |

标量环境变量使用 `WORKER_` 前缀和大写下划线命名，例如 `WORKER_MAX_ATTEMPTS`。投递端、消费者和定时调度器应使用一致的 Redis、命名空间及重试和保留策略。生产请使用专用 Redis，避免缓存淘汰策略误删队列键。按业务恢复需求配置 Redis 持久化和备份。当前实现面向单节点 Redis，未提供集群分片、队列容量上限或持久化保证。存储中包含任务参数，避免携带凭据和敏感信息。

## 任务状态与取消

| 状态 | 行为 |
| --- | --- |
| `queued` | 已入队，尚未领取。取消立即生效 |
| `reserved` | 已预留，尚未确认执行。取消立即生效。领取响应丢失时租约到期后可重新预留，不消耗尝试次数 |
| `running` | 已确认开始，尝试次数加一。正常完成转入 succeeded |
| `retrying` | 等待重试时间。取消立即生效 |
| `canceling` | 正在执行的任务收到取消请求。消费者在续租时取消处理器上下文 |
| `succeeded`、`failed`、`canceled` | 终态。重复取消返回原状态，结果到期后 ID 可复用 |

在消费者未启动时，可以验证取消积压任务。

```sh
bin/worker enqueue hello --id cancel-demo
bin/worker cancel cancel-demo
bin/worker status cancel-demo
```

取消与结果提交由 Redis 原子排序。先接受的取消请求可阻止成功确认和重试，已发生的外部操作无法撤销。消费者崩溃后，过期租约由后续消费者接管，已请求取消的任务转入 canceled，尝试耗尽的任务转入 failed。没有消费者时，过期租约要等到下次领取才处理。过期持有者无法确认开始、续租或提交结果。

Redis 脚本执行中途报错时，已完成的写入仍可能保留。投递先创建索引，写入任务失败时尝试撤销索引。重投相同任务可修复排队或重试时缺失的索引，保留原有重试时刻。消费者遇到终态记录会清理残留索引，不再执行。若 Redis 报权限错误，先修复权限，再查询原 ID 并按需重投。

任务按 ID 去重。同一命名空间内，类型和 JSON 字节内容均相同时重复投递不会创建新任务。相同 ID 配上不同内容会报冲突。ID 和类型最多 128 个字符，允许字母、数字、点、冒号、下划线和短横线，以字母或数字开头。参数须为不超过 64 KiB 的有效 JSON。

## 接入业务处理器

在 [cmd/worker/tasks.go](../cmd/worker/tasks.go) 手动注入模块服务并注册 `worker.Handler`。处理器签名为 `func(context.Context, worker.Task) error`，通过 `Task.Payload` 获取参数，通过 `Task.ID` 和 `Task.Attempt` 识别投递。业务投递端可按以下方式复用同一个连接池。应用在关闭时调用 `queue.Close()`。

```go
created, err := queue.Enqueue(ctx, worker.Task{
    ID:      "order-notify-42",
    Kind:    "notify",
    Payload: json.RawMessage(`{"orderId":42}`),
})
```

示例需要先注册 notify。消费者在调用处理器前核对持有者、状态和租约。确认响应丢失时使用相同凭据再确认一次，不重复计数。Redis 确认和业务执行之间仍有故障窗口。如果进程此时崩溃或持续失联，这次尝试可能已经计数，处理器却没能启动。执行成功但提交失败时，任务也可能再次执行。涉及扣款、通知等副作用时，在业务数据库内使用任务 ID 唯一约束、事务或下游幂等键。

传递处理器上下文至数据库和外部调用。超时、主动取消和失去租约均会取消上下文。Go 无法强制停止忽略上下文的处理器，旧操作可能与接管者重叠。普通错误、超时和 panic 受重试上限约束，未注册类型直接失败。状态中的 reason 记录失败类别，框架不输出任务正文或业务错误详情。业务日志需要自行脱敏。

停机时先停止领取，等待已经领取的任务完成。排空期间的领取、执行确认或状态提交失败会由 `Serve` 汇总返回，命令以非零状态退出。等待超过 `drainTimeout` 后取消执行上下文，最多再等 3 秒并返回非零退出码。被中断的任务仍受总尝试次数约束。未提交结果的任务通过租约恢复，未领取的积压任务继续留在 Redis。

## 定时投递

支持 UTC 五段 Cron 表达式（分、时、日、月、星期）及 `@every 10s` 这样的正整数秒间隔。间隔计划按 Unix 时间对齐。计划名最多 80 个字符。任务 ID 使用 `cron:<计划名>:<UTC Unix 秒>`，手动任务请避开此前缀。保持各节点时钟同步，并使保留窗口覆盖允许的调度偏差。

例如 `0,30 9-17 * * MON-FRI` 表示周一到周五 UTC 9 至 17 时每小时的第 0 和 30 分钟触发。步长可写为 `*/5`。日或星期允许单独的 `?`。空列表项、通配符拼接范围、无效名称和越界数值会在配置校验时被拒绝。

调度器从启动后的下一次触发开始，停机错过的时刻不补投。投递失败会记录错误并继续下一时刻，已进入队列的任务才适用执行重试。生产配置默认没有计划，需先配置 schedules。部署时分别运行消费者和调度器，停止时先停调度器再排空消费者。已有 Docker 镜像提供 `/app/bin/worker`，默认 Compose 仍然只启动两个 BFF。

## 验证

```sh
go test -race ./internal/worker
GOZEN_TEST_REDIS_ADDR=127.0.0.1:6379 make test-worker
make verify-release
```

第二条仅用于独立的无密码测试 Redis，随机命名空间隔离测试数据。第三条使用临时 Docker 环境，同时验证真实的定时调度与消费进程、双消费者抢占、重试、租约接管、取消和停机排空。

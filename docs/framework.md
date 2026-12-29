# 框架使用与部署

[扩展能力与使用示例](extensions.md) 包含命名实例、组件注册、缓存策略和文档开关。

## 本地验证

在项目根目录使用 Go 1.27.5 和 Make。以下命令无需 MySQL、Redis，测试需要监听回环端口。

```sh
make lint test-race test-standalone test-cli test-tools
make build build-cli VERSION=v1.0.0-rc.1
bin/gozen version
bin/web_bff version
bin/worker config validate --env dev
WEB_BFF_MYSQL_ENABLED=false WEB_BFF_REDIS_ENABLED=false WEB_BFF_TELEMETRY_METRICS_ADDR=127.0.0.1:9180 bin/web_bff serve --env dev
```

另一终端执行以下请求。应用端口的 `/metrics` 应为 404。

```sh
curl -i http://127.0.0.1:8180/readyz
curl -i http://127.0.0.1:8180/api/web/v1/hello
curl -i http://127.0.0.1:9180/metrics
```

[Worker 和 Cron](worker.md) 通过 `configs/worker` 与 `WORKER_` 环境变量独立配置。镜像内包含 `/app/bin/worker` 和生产配置。需要后台任务时分别运行 `worker serve --env prod` 和 `worker cron --env prod`，显式配置 Redis 地址、命名空间和计划。下文的 HTTP 停机预算、PID 管理和探针仅适用于 BFF。

## 配置约定

以 [Web 开发配置](../configs/web_bff/dev.yaml) 为例。环境变量前缀分别为 `WEB_BFF_` 和 `APP_BFF_`。兼容旧配置，未指定 enabled 时会启用两种依赖。

| 配置 | 默认 | 行为 |
| --- | --- | --- |
| mysql.enabled、redis.enabled | true | 仅初始化、探测和关闭已启用的组件。关闭时对应依赖为空，模块需显式校验前提 |
| server.requestTimeout | 10s | 对业务路由设置上下文截止时间，统一响应超时为 504 / 50400 |
| server.maxBodyBytes | 2097152 | 超限为 413 / 41300，无长度请求在读取到超限处报告 |
| mysql.dialTimeout、readTimeout、writeTimeout | 3s、5s、5s | DSN 中显式设置的非零驱动超时优先 |
| mysql.queryTimeout | 3s | 供仓储适配器派生查询超时上下文 |
| runtime.stopTimeout | 0s | 自动计算 server.shutdownTimeout + health.timeout + health.closeTimeout + 5 秒，非零值不得更短 |
| telemetry.metricsAddr | 空 | 启用时单独监听，两个进程应使用不同端口 |
| telemetry.tracing | false | 开启 OTLP/HTTP 请求追踪 |

请求超时采用协作取消。服务和仓储都要传递调用方上下文，避免自行派生后台任务。已经写出的响应不会重写。HTTP 读写超时仍独立生效，建议写超时大于业务超时。服务端主动停机时先排空请求，再关闭追踪和基础设施。管理后台进程时用相同的配置路径和运行目录，status、stop 无需 DSN。

默认按 HTTP 排空 12 秒、后台探测退出 2 秒、组件共享关闭 2 秒和日志及进程退出缓冲 5 秒计算，共 21 秒。把 `health.closeTimeout` 提高到 8 秒后，预算增至 27 秒。此时应同步调高 Compose 的 `stop_grace_period` 和 systemd 的 `TimeoutStopSec`，示例的 25 秒已不足。管理命令也要能读取上述时限引用的环境变量。忽略取消的回调仍可能超时。

## 资源生命周期

每个 BFF 进程各自调用一次 [bootstrap.OpenWithProviders](../internal/bootstrap/lifecycle.go)。启动时按配置调用各个 infra 包的构造函数，复用同一进程内的连接池。默认情况下，连接失败会阻止服务启动并回收已创建的资源。MySQL 和 Redis 可按实例设置 `required: false`，此时连接由后台探测，就绪探针只检查必需实例与必需扩展。停机时按创建顺序反向释放。

在组装仓储适配器的位置使用 `db, ok := deps.Resources.MySQL()` 或 `client, ok := deps.Resources.Redis()`。当 ok 为 false 时组件未启用。只把该组件交给需要它的适配器，再通过构造函数把仓储接口传给服务。不要把资源集合传入业务服务，也不要在请求中重复创建或关闭连接。可参考 [独立适配器示例](../examples/hello/hellomysql/mysql_test.go)。

升级旧项目时，移除自有 YAML 顶层的 `hello` 配置段，严格配置校验会拒绝旧字段。旧的 HELLO_SOURCE 环境变量不再生效。已启用 MySQL 时可提供完整 DSN 或[结构化配置](extensions.md#命名实例与缓存)，但两个 BFF 都不依赖示例表。

## 业务扩展

- [可选业务能力](api.md)包括会话、固定窗口限流、写请求幂等和本地文件存储。四项默认关闭，按端启用。请求状态使用内存或命名 Redis，文件目录由应用创建和关闭。
- 在 BFF 工厂返回应用前向 `Application.API` 追加 Gin 中间件。它们在请求限制之后执行，覆盖对应端业务组，探针和指标不受影响。只保护部分接口时，在对应模块内创建子组并绑定认证、权限和限流。涉及写入的幂等策略应结合业务唯一约束实现。框架默认不做身份或权限判断。
- 向 `Application.Validation` 追加 `validator.Option` 注册校验规则和中英文翻译，启动后不再改动校验器。[测试示例](../internal/pkg/validator/validator_test.go) 展示如何接收请求上下文。
- 模块返回领域错误，在 BFF 中用 `errcode.Business` 映射为 4xx、唯一业务码和中英文提示，参考 [Hello 错误映射](../internal/bff/helloerror/error.go)。按 Accept-Language 权重选择语言，默认中文。未知错误返回通用 500。
- 列表请求使用 `pagination.Query` 绑定参数，校验后调用 Normalize 和 Offset，默认第 1 页、每页 20 条，最多 100 条。响应使用 `pagination.New(q, rows, total)`，空列表输出 []。
- 业务服务可依赖只包含 `WithinTransaction(context.Context, func(context.Context) error) error` 的接口。回调把事务上下文交给同一数据库实例的所有仓储，仓储统一使用 `db.Session(ctx)`。回调返回错误时回滚。跨库和 Redis 操作均不在事务内。参考 [事务测试](../integration/transaction_test.go)。
- 日志调用 `log.InfoContext(ctx, ...)` 等方法自动关联请求和追踪标识。缓存键建议按项目、环境、模块、业务及标识分段。需要跨端共享时保持键和序列化规则一致。

## 迁移和集成测试

使用以下命令前，安装 Goose CLI v3.27.0。可参考[隔离验证脚本](../integration/verify.sh)中的 go install 命令，省略临时 GOBIN 设置。向环境注入独立测试数据库的 GOOSE_DBSTRING，指定已存在的 MySQL 库，建议启用 parseTime。执行前确认目标与备份。应用启动时不会迁移。

```sh
make migration-status
make migrate
make migration-status
```

默认 migrations 目录留给项目自己的迁移。示例迁移已移至 examples/hello/migrations，使用独立示例库执行。已有示例迁移记录的库请保留历史并避免重复使用版本号。完整集成测试需要 INTEGRATION_MYSQL_DSN 和 INTEGRATION_REDIS_ADDR，事务测试需要创建临时表权限。

## 可观测性

指标端口只应绑定回环或受管理的内部地址。Prometheus 抓取该端口的 /metrics，可查看请求总量、在途数、耗时直方图、Go 运行时和已开启的连接池。错误率使用 http_requests_total 的 status 标签计算。路由标签使用模板，未匹配请求归入 unmatched。

设置 WEB_BFF_TELEMETRY_TRACING=true 和 OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=http://127.0.0.1:4318/v1/traces 对接本地采集器。服务提取 W3C traceparent，创建 HTTP 服务端跨度。共享 HTTP 客户端自动传播追踪上下文，数据库和 Redis 使用请求上下文创建子跨度。日志包含服务名、环境和版本。前台交给容器或 journald 收集，裸机后台模式可按实际路径调整 [logrotate 示例](../deploy/logrotate/gin-bff)，copytruncate 轮转时可能丢失少量并发写入。

## 部署

- Docker Compose 示例以非特权用户运行两个内置模板服务，关闭 MySQL 和 Redis。运行 `docker compose -f deploy/docker/compose.yaml up --build`，访问本机 8380 和 8381 端口。正式部署请按需覆盖依赖开关、地址和凭据。单独使用镜像时需提供可写的运行目录。
- 两端的 prod.yaml 都通过 includes 引用 [runtime.prod.yaml](../configs/shared/runtime.prod.yaml)。[镜像构建清单](../.dockerignore)在配置目录下只放行 Web、App、Worker 的生产入口和 `configs/shared/*.prod.yaml`。其他独立配置需显式加入清单或按引用路径只读挂载。不要将密钥放在镜像内。可用 `GOZEN_WEB_PORT`、`GOZEN_APP_PORT` 覆盖宿主机端口。
- systemd 使用 [模板单元](../deploy/systemd/gin-bff@.service)。将 bin 和 configs 放在 /opt/gin-bff，准备 gin-bff 账户。每个实例读取 /etc/gin-bff/web_bff.env 或 app_bff.env，限制文件访问权限。分别设置 WEB_BFF_RUNTIME_RUN_DIR=/run/gin-bff-web_bff 和 APP_BFF_RUNTIME_RUN_DIR=/run/gin-bff-app_bff，按配置注入依赖。安装模板后使用 gin-bff@web_bff.service 和 gin-bff@app_bff.service 管理实例。
- GitHub Actions 在竞态测试中核对两端 OpenAPI 契约，执行 [CLI 空目录验收、热重载和四平台构建校验](cli.md)，调用 `make verify-release` 验证独立任务进程、主从故障及双进程缓存恢复，另行注入一次启动后故障检查清理结果。使用 `make verify-release VERSION=v1.0.0-rc.1 COMMIT="$(git rev-parse --short HEAD)"` 可在本地指定镜像版本和提交标识。

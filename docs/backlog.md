# GoZen 待完善清单

基线为本地 `v0.2.0`，提交 `58daa5e`。[版本路线图](roadmap.md) 使用下列编号排期。编号用于跟踪工作，不代表已建远程工单。清单区分已知限制、验证缺口和新增需求。建议优先级 P1 代表上线或扩展前优先处理，P2 代表后续开发效率与通用能力，P3 代表按场景选做。

## 基线与验证范围

| 已具备的能力 | 有哪些证据 | 证据边界 |
| --- | --- | --- |
| 双 BFF、配置拆分、命名实例、YAML 占位符、组件注册与恢复 | [配置测试](../internal/config/expand_test.go)、[生命周期测试](../internal/bootstrap/component_test.go)、[进程测试](../integration/lifecycle_test.go) | 强依赖、可选资源和扩展的恢复方式不同 |
| GORM 事务、读写分离、生成 Model 和 Query | [事务](../integration/transaction_test.go)、[路由](../integration/release_test.go)、[生成器](../tools/modelgen/main.go) | 本地验证了同一 MySQL 服务的独立连接池及生成结果编译。未验证真实复制拓扑 |
| 统一缓存、泛型、批量操作、命中指标和 Pub/Sub 失效 | [缓存单测](../internal/infra/cache/cache_test.go)、[联调](../integration/release_test.go) | 两个独立资源实例在同一测试进程运行。尚缺双操作系统进程和断线场景 |
| HTTP 多实例、表单、上传、下载、流式响应和拦截器 | [客户端测试](../internal/infra/httpclient/client_test.go)、[命名实例测试](../internal/bootstrap/resources_test.go) | 请求类型主要通过替代传输层验证，尚缺慢连接与大文件实测 |
| OpenAPI、Swagger UI、指标、错误堆栈与链路 | [文档注册](../internal/pkg/openapi/document.go)、[遥测](../internal/infra/telemetry/telemetry.go) | 本地 Alloy 确认接收测试请求。MySQL、Redis 子跨度另由内存导出器断言 |
| 自动检查与工程交付 | [CI](../.github/workflows/ci.yml)、[发布联调脚本](../integration/verify.sh)、[升级指南](../UPGRADE.md) | 已通过本地静态检查、竞态测试、双端构建和分步隔离联调。整套脚本未完成单命令验收，远端 CI 和线上部署未确认 |

## v0.2.x 优先处理

下列问题描述保留 v0.2.0 基线。B01–B03 见 [v0.2.1 验收](../CHANGELOG.md#v021-本地验收)。B04–B06 已通过 [v0.2.2 本地验收](../CHANGELOG.md#v022-本地验收)，覆盖[真实主从](../integration/replication_test.go)、[双进程缓存](../integration/cache_process_test.go)、[回环 HTTP](../internal/infra/httpclient/loopback_test.go) 和[双端契约](../internal/bff/openapi_test.go)。复制延迟由运维监测，通知丢失期间仍需依靠有限 TTL 控制旧值窗口。

### B01 · P1 · 停机等待时间可能短于资源清理时间

[运行配置](../internal/config/runtime.go) 默认使用 HTTP 排空超时加 5 秒。[组件关闭](../internal/bootstrap/lifecycle.go) 在停止探测任务之后才开始计算 closeTimeout。[进程管理器](../internal/pkg/process/lock.go) 独立等待 stopTimeout。例如排空 12 秒、组件关闭上限 8 秒，默认等待只有 17 秒。正常退出可能尚未结束，管理命令已经超时。

- **当前建议**　显式设置 stopTimeout，覆盖排空、探测退出、关闭和日志落盘。所有回调响应取消。
- **验收条件**　统一完整加载与 LoadRuntime 的预算算法。验证默认值、过短显式值、慢检查和慢关闭。status、stop 仍能在没有数据库凭据时执行。

### B02 · P1 · 可选扩展恢复后，既有消费者可能仍拿不到组件

[Lookup](../internal/bootstrap/resources.go) 仅返回已启动的组件。[后台任务](../internal/bootstrap/health.go) 会重试可选扩展的 Start。组装时如果只保存第一次 Lookup 失败的结果，后续启动成功也不会重建原有服务。内置 MySQL、Redis 可选连接池已提前创建，情况不同。

- **当前建议**　为可选扩展注入稳定的业务适配器，由适配器处理可用状态。真正不可缺少的依赖应声明为必需。
- **验收条件**　模拟首次启动失败，服务先返回约定的降级结果，扩展恢复后同一服务实例可以调用它。覆盖依赖方先启动、超时、重试与关闭并发，明确 DependsOn 在依赖离线时的行为。

### B03 · P1 · 部署包和自动验证尚未完整贯通

[Docker 构建过滤](../.dockerignore) 仅重新包含各目录 prod.yaml。使用 includes 或独立业务文件时需要显式处理额外文件。[CI](../.github/workflows/ci.yml) 校验 Compose 配置并运行服务测试，未覆盖完整镜像启动和外部采集器验收。

- **当前建议**　对照部署清单检查依赖文件，敏感配置通过运行环境或只读挂载提供。
- **验收条件**　干净检出后运行 `make verify-release`，成功和故障退出均清理临时资源。构建两个服务的部署镜像，测试多文件配置、文档关闭、健康探针和正常停止。保留 CI、Goose 迁移与回退演练记录。

### B04 · P1 · 真实主从复制与故障切换缺少验证

[路由实现](../internal/infra/database/replicas.go) 按最近一次健康结果选择从库。连接正常不代表复制已追平。所有从库不可用时在路由阶段回主库，已执行失败的语句不会重放。

- **当前建议**　写后立即读、强一致查询使用 Primary。核对从库权限、复制设置和 required 取值。
- **验收条件**　独立主从节点验证写入、普通读、主库强读、事务、延迟、断开和恢复。记录从库摘除与恢复时间。确定复制延迟由运维监测还是框架提供可选策略。

### B05 · P1 · 缓存通知的断线窗口和多进程验证

[多级缓存](../internal/infra/cache/multi.go) 将远端写入、本地更新和通知分开执行。[失效订阅](../internal/infra/redis/invalidation.go) 重连时会清空本地副本。写入成功后发布失败仍可能返回错误，订阅断开时旧值可能继续存在。

- **当前建议**　为每个环境分配频道，设置有限 TTL，对强一致数据绕开缓存，避免因发布错误盲目重做业务写入。
- **验收条件**　启动两个进程验证更新、删除、频道隔离、断线、重连及通知失败。确认过期后不会返回旧值，并验证订阅任务退出。补通知失败和重连指标。

### B06 · P2 · HTTP 边界与接口契约

[HTTP 客户端](../internal/infra/httpclient/client.go) 已有总超时和响应上限。[OpenAPI](../internal/pkg/openapi/document.go) 依赖手动注册及 DTO 标签，直接注册的 Gin 路由和自定义规则可能缺少描述。

- **验收条件**　使用真实回环 HTTP 服务测试慢响应、未知长度超限、上传中断、下载部分写入和连接复用。对照两端路由与 OpenAPI，检测参数、错误码和路径漂移。

## 后续新增能力

| 编号 | 优先级 | 当前缺口与下一步 |
| --- | --- | --- |
| B07 | P2 | v0.3.0 完成[项目、模块与 BFF 生成](cli.md)，见[生成器回归](../internal/scaffold/scaffold_test.go)、[独立项目验收](../integration/scaffold_test.go)和[环境记录](../CHANGELOG.md#v030-本地验收)。端口分配检查项目配置中的显式地址，运行环境另行确认 |
| B08 | P2 | v0.3.1 完成[开发热重载与跨平台构建](cli.md#开发热重载)。见[进程及构建回归](../integration/tooling_test.go)和[四平台本地验收](../CHANGELOG.md#v031-本地验收)。仅支持 Unix 进程管理，覆盖 Linux、macOS 的 amd64 和 arm64 |
| B09 | P2 | v0.4.0 完成[独立 Worker、Cron 和 Redis 队列](worker.md)。见[队列回归](../internal/worker/queue_integration_test.go)、[进程联调](../integration/worker_test.go)和[本地验收](../CHANGELOG.md#v040-本地验收)。任务按 ID 去重，外部副作用由业务保证幂等 |
| B10 | P2 | v0.4.1 完成[可选会话、限流、幂等与文件存储](api.md)。见[业务组回归](../internal/bff/api_test.go)、[Redis 联调](../integration/api_test.go)、[文件存储](../internal/infra/storage/local_test.go)和[本地验收](../CHANGELOG.md#v041-本地验收)。身份、权限与业务唯一性由业务决定，文件使用本地目录 |
| B11 | P2 | v0.4.2 完成[运行时配置更新](reload.md)。见[白名单与恢复测试](../internal/app/reload_test.go)和[双端进程测试](../integration/lifecycle_test.go)。多实例独立轮询 |
| B12 | P1 | v1.0.0-rc.1 明确[源码发行、支持平台、兼容范围和弃用规则](compatibility.md)。继续使用独立 CLI 和项目骨架。v1.0.0 将解包后的 CLI 洁净安装验证纳入 CI |
| B13 | P2 | v1.0.0-rc.1 增加[预约样例](../examples/booking/README.md)、[基准测量](benchmarks.md)、[双端升级回退](../integration/upgrade_test.go)和[持续检查](../.github/workflows/ci.yml)。v1.0.0 增加双基线升降级与[归档验收](../integration/package.sh)，远端工件按标签复验 |
| B14 | P3 | PostgreSQL、SQLite、服务发现、RPC、分布式组件管理和其他消息中间件按实际使用场景评估。暂无确定版本 |
| B15 | P2 | v1.1.0 发布分支已支持[按业务模块生成模型和仓储代码](#b15) |
| B16 | P2 | v1.1.0 发布分支已支持[公用与端内中间件生成](#b16) |

更新清单时保留编号。完成一项需要记录对应版本、测试位置、验证环境和仍适用的限制，再同步[版本路线图](roadmap.md)。

### B15

**按业务模块生成模型和仓储代码**　使用 `make gen-model MODULE=user TABLES=users,user_roles`。沿用现有服务、环境和数据库实例参数，`MODULE` 指定目标业务模块。

- **输出**　在 `internal/module/user/` 下分别生成 `model/`、`query/` 和 `repository/`。仓储按表提供新增、按主键查询、列表查询、按主键更新和删除方法，沿用项目的上下文与事务约定。
- **兼容**　省略 `MODULE` 时仍只在 `internal/generated/<实例名>/` 生成 Model 和 Query。重复生成仅更新生成文件，保留手写仓储代码。
- **验收**　在框架和脚手架生成的项目中验证多表生成、目录与导入路径、重复生成和旧命令兼容性。编译生成代码并用 MySQL 验证增删改查和事务回滚。覆盖复合主键与无主键表，禁止生成无条件更新或删除操作。

**本地证据**　macOS arm64、Go 1.27.5、隔离 MySQL 8.4.4 通过[双项目生成测试](../integration/modelgen_test.go)与[仓储验证](../integration/testdata/modelgen/repository_test.go.tmpl)。另有[同名手写文件和目录链接检查](../tools/modelgen/module_test.go)。无主键表只生成新增和列表。每次生成重建所选表的查询入口，不清理旧文件。

### B16

**公用与端内中间件生成**　为跨端复用和单端定制的业务中间件提供独立目录。保留 `internal/pkg/httpkit` 中已有的请求 ID、访问日志、异常恢复等框架中间件。

1. **独立创建命令**　使用 `gozen middleware audit --shared` 在 `internal/bff/middleware/` 生成公用中间件，用 `gozen middleware audit --bff admin` 在 `internal/bff/admin_bff/middleware/` 生成端内中间件。按需补齐目录，生成可编译的 Gin 中间件模板，由业务在路由中显式注册。
2. **创建 BFF 时初始化目录**　执行 `gozen bff admin` 或带 `--module` 的命令时，自动建立端内中间件目录，并在公用目录缺失时补齐。新项目的默认 BFF 采用相同布局，目录内提供包说明文件，便于 Git 跟踪。

**验收条件**　在新旧项目中验证两种生成范围。两个 BFF 可复用同一公用中间件，端内中间件只在指定端注册后生效。新增 BFF 保留已有公用代码，重复生成同名文件时提示冲突且不覆盖。生成项目通过编译和路由测试。

**本地证据**　macOS arm64、Go 1.27.5 通过[脚手架测试](../internal/scaffold/scaffold_test.go)、[独立项目 HTTP 验证](../integration/scaffold_test.go)与[旧项目升级回退](../integration/upgrade.sh)。模板默认放行，作用域取决于路由中的显式注册。

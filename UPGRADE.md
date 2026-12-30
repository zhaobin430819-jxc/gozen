# GoZen 升级指南

## 从 v1.0.0 升级至 v1.1.0

[v1.1.0 正式版](https://github.com/zhaobin430819-jxc/gozen/releases/tag/v1.1.0) 于 2026 年 12 月 30 日发布。本次升级无需数据库迁移。升级前请保留当前二进制、配置、环境变量、启动参数和独立项目的业务改动。

### 校验发布包

将发布页的 `gozen-v1.1.0.tar.gz`、`checksums.txt`、`SHA256SUMS` 和 `benchmark.txt` 下载到同一个空目录。对照[发布记录](CHANGELOG.md#v110-发布验收)中的归档摘要，在该目录执行以下命令，依次校验附件和解包后的 16 个程序。

```sh
shasum -a 256 -c checksums.txt &&
  tar -xzf gozen-v1.1.0.tar.gz &&
  (cd v1.1.0 && shasum -a 256 -c SHA256SUMS)
```

选择与部署平台匹配的子目录，分别运行 `gozen`、`web_bff`、`app_bff` 和 `worker` 的 `version` 命令。版本应为 `v1.1.0`，提交应为 `fa84456a5caf4364dcbdf4b7990600337a8d010b`。发布包不含运行配置，请使用部署环境的配置和环境变量对三个服务分别执行 `config validate --env prod`。

### 旧项目与配置

- 旧项目可以直接使用新版 CLI 创建[业务中间件](docs/cli.md#生成业务中间件)和新增端。创建文件后需要显式挂载，原有业务路由不会变化。
- 旧项目的模型工具随项目源码维护。需要 `MODULE` 时，用新版 CLI 在空目录按原 Go 模块路径生成对照项目，合并 `tools/modelgen`、`internal/pkg/codegen`、Makefile 的 `gen-model` 目标和 go.mod 中 `golang.org/x/mod` 的直接依赖。执行 `go mod tidy` 并审阅差异。原命令参数继续可用。按[模块仓储](docs/extensions.md#模块仓储)生成后编译测试，再把仓储接入业务。
- 框架仓库的 App 开发端口由 8181 改为 18081，test 和 prod 分别使用 8281 和 8381。更新本地调用地址，或通过 `APP_BFF_SERVER_ADDR=127.0.0.1:8181` 保持旧开发端口。若曾共用 PID 路径，先用原配置停止后台进程，再切换到按环境隔离的 PID 和日志目录。独立项目端口不变。

### 启动横幅

旧配置可直接使用，缺省时开启 [GoZen 启动横幅](README.md#启动横幅)。希望保持原有控制台输出时，在相应服务的 YAML 中设置 `banner.enabled: false`，或使用对应的环境变量。需要自定义时，把 `banner.txt` 放在服务的工作目录。回退到旧程序前移除新增的 `banner` 配置块，避免旧版严格校验拒绝未知字段。

### 升级与回退演练

正式包已通过从 v0.4.2、v1.0.0-rc.1 和 v1.0.0 升级及回退的验证。要从源码复现，请在包含这三个历史标签的 v1.1.0 源码根目录执行 `make test-upgrade VERSION=v1.1.0 COMMIT="$(git rev-parse HEAD)"`。演练使用独立临时目录和回环端口，关闭 MySQL 和 Redis。

实际升级时逐端替换 Web 和 App，核对 `status`、`/healthz`、`/readyz` 和业务请求。回退时恢复原二进制和配置，还原仓储调用、中间件注册、生成文件与工具改动，再复查探针和业务请求。

## 从 v1.0.0-rc.1 或 v0.4.2 升级至 v1.0.0

从 RC1 升级无需修改运行配置、接口、数据库或任务格式。已有独立项目不用重新生成。直接从 v0.4.2 升级时，留意 OpenAPI 数值、布尔示例的 JSON 类型及同一状态码下合并的错误描述。使用生成客户端时先对照文档重新验证。详见[兼容范围](docs/compatibility.md)。

1. 保留当前二进制、配置、环境变量、启动参数和独立项目的业务修改。确保本地有 v0.4.2 与 v1.0.0-rc.1 两个标签，运行 `make test-upgrade VERSION=v1.0.0 COMMIT="$(git rev-parse HEAD)"`。演练使用独立临时目录、旧版生产 YAML 和回环端口，关闭 MySQL 与 Redis。
2. 核对正式标签提交、归档校验清单和四个程序的版本。用部署环境变量执行各服务的 `config validate --env prod`。逐端替换 Web 和 App 副本，检查 status、双探针、Hello 和实际业务。Worker 暂停投递并排空后替换，验证消费和定时任务再恢复调度。
3. 回退时停止新进程，恢复保存的旧程序、配置和运行参数，再检查探针、业务及队列。无框架数据迁移需要撤销。独立项目引入的业务变更按自身版本控制回退。

历史版本说明中的验收命令以对应标签的脚本为准。

## 从 v0.4.2 升级至 v1.0.0-rc.1

本次保留双端 HTTP、配置、Worker、数据库结构和项目骨架。没有弃用项或新增数据迁移。预约端只在单独的[示例项目](examples/booking/README.md)中创建。参阅[兼容性约定](docs/compatibility.md)。

1. 保留 v0.4.2 的二进制、配置、环境变量和启动参数。在包含旧标签的仓库根目录运行 `make test-upgrade VERSION=v1.0.0-rc.1 COMMIT="$(git rev-parse HEAD)"`。浅克隆缺少旧标签时先执行 `git fetch origin tag v0.4.2`。脚本从旧标签和当前目录分别构建程序，在临时目录验证旧骨架新增第三端、Web 和 App 逐端升降级。演练使用旧版生产 YAML，覆盖回环端口、运行路径并关闭外部依赖。
2. 执行 `make build build-cli VERSION=v1.0.0-rc.1 BIN_DIR=bin/v1.0.0-rc.1`。逐个运行新版程序的 `version` 和服务的 `config validate --env prod`。校验需注入实际部署使用的环境变量。已有独立项目可直接试用新版 CLI，新生成文件先在干净分支审阅。无需重新初始化已有目录。
3. 先替换单个 Web 副本，检查 status、双探针、Hello、访问日志和外部资源。再分批替换 App。Worker 如需替换应先暂停定时投递，等待在途任务结束后替换消费者，验证任务成功再恢复调度。
4. 出现异常时停止新进程，恢复旧配置、启动参数与旧程序，再核对相同探针和业务请求。停止后 status 输出 `stopped pid=0` 且返回非零。旧骨架新增的端和模块按业务项目的版本控制回退。演练未覆盖真实生产队列混跑和线上流量切换。

## 从 v0.4.1 升级至 v0.4.2

1. 确认配置和 includes 使用普通文件。共享加载器也会拒绝自定义配置中的管道和设备文件。BFF 配置显式声明的 `log.level` 必须为字符串，要使用默认值时删除该键。备份程序和配置。执行 `make build build-cli VERSION=v0.4.2 BIN_DIR=bin/v0.4.2`。原配置默认不监听，HTTP 契约和数据库结构不变。独立项目对照新版骨架合并 internal/app、internal/config/log.go 和 internal/infra/logger 的修改与测试。
2. 逐端用新程序执行 `config validate`，替换程序后验证双探针和 Hello。需要[运行时配置更新](docs/reload.md)时设置 `log.reloadInterval` 并重启，先在单个副本验证日志级别切换。
3. 回退前恢复原配置（包括 includes），删除新增的轮询字段和对应环境变量。v0.4.1 严格校验会拒绝新字段。用原程序校验、重启并复查探针和访问日志。无需数据回滚。

## 从 v0.4.0 升级至 v0.4.1

本期增加[会话、限流、写请求幂等与文件存储](docs/api.md)。原有配置可以继续使用，四项默认关闭。未增加 Go 依赖、数据库迁移或默认业务路由，Worker、Cron 和队列配置保持不变。

1. 备份 v0.4.0 的程序、配置和运行参数。执行 `make lint test-race test-standalone test-cli test-tools`，用 `make build build-cli VERSION=v0.4.1 BIN_DIR=bin/v0.4.1-upgrade` 在新目录构建并核对版本。旧的独立项目可在空目录用新版 CLI 生成同模块路径的项目，对照合并配置、组装、基础设施、HTTP 工具和测试，保留已有业务修改。
2. 先保持旧配置，按端执行 `bin/v0.4.1-upgrade/web_bff config validate --env prod` 和对应的 App 命令。逐端替换程序，检查进程状态、`/healthz`、`/readyz` 和 Hello。使用 `make verify-release VERSION=v0.4.1` 可执行 Docker 隔离联调。
3. 按需启用中间件，逐项核对客户端行为。将认证入口放在会话检查之外，允许携带失效 Cookie 的客户端重新登录。401 不会删除新会话。默认 Cookie 名包含项目摘要，同域多项目设置不同的 `apiState.namespace` 或 `session.cookieName`。试用过 v0.4.1 初版的客户端默认需要重新登录。启用幂等时，写请求默认必传 `Idempotency-Key`。确认客户端处理 400、401、409、429 和 503。多副本配置支持 Lua 的命名 Redis 并分配独立的 `apiState.namespace`，核对各副本策略一致。单进程内存状态会随进程退出而丢失。
4. 启用本地存储前配置专属持久化目录和服务进程权限，确认环境名使用小写且与磁盘目录大小写一致。目录冲突时先备份、核对归属，再离线迁移。离线校验只验证配置值，启动时才打开目录。业务按需注入适配器，单独验证写入、读回和删除。现有容器部署需要配置可写卷。

**回退**　先停止依赖新能力的写入，核对未决操作和业务唯一约束。若受保护的接口依赖新增中间件，先恢复等效的业务访问控制。保留文件目录与 Redis 状态，恢复 v0.4.0 程序、原配置和环境变量。旧版严格校验 YAML，须移除 `apiState`、`session`、`rateLimit`、`idempotency` 和 `storage` 新配置块，即使关闭开关也应移除。逐端复查状态、双探针和业务访问权限。无需回滚数据库。

## 从 v0.3.1 升级至 v0.4.0

本期增加可独立部署的 [Worker、Cron 与 Redis 队列](docs/worker.md)，新增 Go 模块 `github.com/robfig/cron/v3 v3.0.1`。原有 Web、App 的 HTTP 契约、配置、环境变量、Provider 和数据库结构保持不变。仅运行 BFF 时无需配置队列。

1. 保存 v0.3.1 的程序、配置和运行参数。在项目根目录执行 `make lint test-race test-standalone test-cli test-tools`，再用 `make build build-cli VERSION=v0.4.0 BIN_DIR=bin/v0.4.0` 构建。核对 Web、App、worker 和 gozen 四个程序的版本。原有部署脚本如果遍历所有二进制，请显式选择要启动的命令。
2. `make build` 和新建项目包含 worker，`make build-worker` 可单独构建。旧项目可继续使用新版 CLI 构建已有命令。需要接入队列时，另用新 CLI 在空目录生成同模块路径的项目，对照合并 `cmd/worker`、`internal/worker`、`configs/worker`、依赖与构建脚本，保留已有业务修改。
3. 按端替换 BFF，检查 `status`、`/healthz` 和 `/readyz`。镜像增加了 Worker 程序与生产配置，默认 Compose 启动行为不变。可用 `make verify-release VERSION=v0.4.0` 运行隔离联调。
4. 按需启用后台任务。准备允许 Lua 且不淘汰任务键的单节点 Redis，按项目和环境设置独立的 `WORKER_NAMESPACE`，通过环境变量注入连接信息。先用 `bin/v0.4.0/worker config validate --env prod` 离线校验，再运行 `serve --env prod` 并验证业务任务。确认处理器幂等并配置计划后，单独启动 `cron --env prod`。生产计划默认留空，错过的触发时刻不会自动补投。

**回退**　先停止 Cron 和其他投递方，核对积压与重试任务。按业务需要等待处理完成或取消，再对消费者发送 SIGTERM，预留排空时间。v0.3.1 无法消费队列，未处理的任务需保留 Redis 数据和相应版本的消费者。恢复旧版 BFF、CLI 和配置，复查进程与双探针。无需数据库迁移。

## 从 v0.3.0 升级至 v0.3.1

本期增加本地开发与交付命令。原有 Web、App 的 HTTP 契约、配置、环境变量、Provider、数据库结构、Go 依赖和 `make build` 保持不变。支持 Linux、macOS 的 amd64 和 arm64。

1. 保留上一版程序和配置。在框架根目录执行 `make lint test-race test-standalone test-cli test-tools`，用 `make build build-cli VERSION=v0.3.1 BIN_DIR=bin/v0.3.1` 获取本机程序。用 `bin/v0.3.1/gozen version` 核对构建标识。
2. 替换开发机上的 CLI。v0.3.0 生成的业务项目可以直接执行 `gozen dev web`、`gozen build` 和 `gozen verify`。如需 Make 快捷入口，按[新版模板](internal/scaffold/templates/project/Makefile.tmpl)合并相关目标。请保留当前模块路径和业务修改。
3. 执行 `make -j2 dist verify-dist VERSION=v0.3.1` 生成[跨平台产物](docs/cli.md#跨平台构建与校验)。输出目录须为新目录，重复构建时可加 `DIST_DIR=bin/dist/v0.3.1-rebuild`。分发时保留执行权限，传输后再次运行 `gozen verify`。在目标平台检查 `version` 和生产配置。需要 cgo 的业务扩展继续使用适配该环境的构建流程。
4. 热重载仅用于本地开发。生产环境沿用现有启动方式，按端替换对应平台的程序，检查 `status`、`/healthz` 和 `/readyz`。容器交付沿用 `make verify-release VERSION=v0.3.1`。

**回退**　先用 Ctrl+C 退出开发监听，再恢复旧版 CLI 与原有开发命令。已切换的线上服务按端正常停止，恢复 v0.3.0 产物、配置和运行参数，检查进程状态与双探针。无需数据库迁移。

## 从 v0.2.2 升级至 v0.3.0

既有 Web、App 的接口、配置、环境变量、默认地址及数据库结构保持不变。Go 版本仍为 1.27.5。CLI 直接使用项目已有版本的 `golang.org/x/mod` 和 `go.yaml.in/yaml/v3`，go.sum 未变。

1. 保留 v0.2.2 的二进制、配置和运行参数。在源码根目录执行 `make lint test-race test-standalone test-cli`，再执行 `make build build-cli VERSION=v0.3.0 BIN_DIR=bin/v0.3.0`。核对三个可执行文件的 `version` 输出。原有 `make build-web` 和 `make build-app` 仍可单独使用。
2. `make build` 现在编译全部 `cmd/*_bff`。已有其他同名目录时，确认它们是可构建的命令入口。新端名使用小写字母开头的小写字母和数字，再加 `_bff`。新端需设置监听地址，生成器会写入各环境配置。
3. 需要创建新项目时，按 [CLI 指南](docs/cli.md) 在支持 `flock` 的 Unix 本地文件系统中选择空目录生成。新项目默认关闭 MySQL 和 Redis，dev 开启文档。现有业务项目按需合并配置加载、构建脚本及相关包的变更。使用早期预览版生成过项目时，检查 `gen-model` 目标是否传递 `BFF`、`CONFIG_ENV` 和 `DATABASE`。新增服务的部署清单与权限由业务项目维护。
4. 使用原有生产配置校验并逐端切换，确认 `status`、`/healthz`、`/readyz` 和生产环境文档关闭。涉及容器交付时执行 `make verify-release VERSION=v0.3.0`。

**回退**　正常停止升级后的进程，按原启动参数恢复 v0.2.2 的二进制和配置，复查状态及探针。无需数据库迁移。新增端应单独停止。生成命令会写入项目源码，撤销时按版本控制记录回退，保留后续手工修改。替换 CLI 不会修改已经生成的项目。

## 从 v0.2.1 升级至 v0.2.2

无需修改业务接口、配置、数据库结构或 Go 模块依赖。生产环境保持原有 MySQL 路由策略。写后强读使用 `Primary`，运维侧监测复制延迟。

1. 多级缓存重新订阅时直接清空本地副本。检查 `GetOrLoad` 调用方是否能处理 `cache.ErrMiss`。回源期间发生同键失效或重连时，框架会重新读取当前值，键已不存在时返回该错误。核对 Redis 超时、缓存 TTL 和[发布失败及重连计数](docs/extensions.md#缓存操作与失效通知)。
2. 执行 `make lint test-race test-standalone` 和 `make build VERSION=v0.2.2 BIN_DIR=bin/v0.2.2`。自定义业务路由的项目应按实际契约维护 [OpenAPI 测试基线](internal/bff/openapi_test.go)，包括字符串长度、数值范围和数组长度的上下限。
3. 执行 `make verify-release VERSION=v0.2.2`。脚本会额外启动一个 MySQL 节点和一个缓存进程，生成临时凭据并核对容器归属。提前退出演练会验证从库恢复连接与复制，无需为业务用户增加管理权限。

**回退**　正常停止两端进程，恢复 v0.2.1 的二进制和配置，检查 `/healthz`、`/readyz`。回退后新增的两项指标不再提供，需同步调整相关告警。无需执行数据库回退。

## 从 v0.2.0 升级至 v0.2.1

1. 备份两端原有二进制、配置目录及运行环境。旧单文件配置仍可用。使用本版生产模板时一并部署 `configs/shared/runtime.prod.yaml`，保持目录结构。
2. 检查 `runtime.stopTimeout` 和两端的 `*_RUNTIME_STOP_TIMEOUT`。建议保留 `0s` 自动计算。非零值至少为 `server.shutdownTimeout + health.timeout + health.closeTimeout + 5s`，默认共 21 秒。显式值过短会导致启动、status 和 stop 校验失败。管理命令需使用与服务一致的超时配置，无需数据库凭据。相应调整外部管理器的停止时限。
3. 已使用 `Lookup` 的必需组件可保持原样。可选扩展若要在原服务实例中恢复，请按[适配器示例](docs/extensions.md#生命周期与出站请求)改用 `Bind`，处理 `ErrUnavailable` 并向回调传递请求时限。
4. 执行 `make lint test-race test-standalone`、`make build VERSION=v0.2.1 BIN_DIR=bin/v0.2.1` 和 `make verify-release VERSION=v0.2.1`。两端分别运行 `config validate --env prod`。在隔离环境使用实际部署配置核对探针和关机日志。

**回退**　用当前版本的管理命令停机，恢复 v0.2.0 二进制、配置与环境变量后重新启动。两端的 `/healthz` 和 `/readyz` 均应返回 200。此次升级无需业务库迁移。隔离验证只回退临时测试迁移，不对已有的问候模板表执行删除操作。

## 升级至 GoZen v0.2.0

将自有代码的旧模块导入前缀改为 `gozen.com/framework`，并更新自定义构建脚本的链接参数。模块路径本身不会自动配置域名或远程托管。

1. 保留现有的扁平或命名实例配置和 DSN 环境变量。对照 [Web 模板](configs/web_bff/local.example.yaml) 和 [App 模板](configs/app_bff/local.example.yaml) 合并新增字段。无需迁移数据库。
2. 若改用结构化 MySQL 配置，填写用户名和库名，注入密码，并移除对应的完整 DSN 环境变量。检查旧 YAML 中形如 `${VAR}` 的文本，加载器现在会展开这些引用。
3. 关键依赖保留 required 默认值。仅在调用方能处理离线错误时设为 false。可选依赖的故障不会使就绪探针失败。
4. 已有 Components 工厂保留原注册顺序。确认名称与内置组件没有冲突，关闭时所有扩展默认共享两秒上下文，可通过 `health.closeTimeout` 调整。依赖关系较多时可改用 [Providers](docs/extensions.md#生命周期与出站请求)。
5. 读写分离、缓存命名空间、随机过期偏移和失效通知均默认关闭。增加 HTTP 命名实例时请将原配置整体移入 `httpClient.default`。详见[扩展指南](docs/extensions.md)。
6. 执行以下检查。配置校验只核对配置格式。上线前在隔离环境注入集成测试凭据并执行 `make test-integration`。

```sh
make lint test-race test-standalone
make build VERSION=v0.2.0
bin/web_bff version
bin/app_bff version
bin/web_bff config validate --env dev
bin/app_bff config validate --env dev
```

普通构建保留 dev 标识。发布构建通过 VERSION 指定版本，无 Git 元数据时可用 COMMIT 指定源代码版本。

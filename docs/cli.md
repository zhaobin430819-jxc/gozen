# GoZen CLI 使用指南

v0.3.0 采用独立项目骨架。CLI 内嵌框架源码、测试和模板，生成时按指定 Go Module 路径重写导入及构建参数。业务项目拥有自己的源码、go.mod 和 go.sum，可独立测试和发布。当前不提供供外部项目导入的框架 SDK。

## 创建项目并启动第三个 BFF

在框架仓库根目录执行以下命令。准备 Go 1.27.5、Make 和 Unix 运行环境。目标目录可不存在，已存在时必须为空。示例使用仓库的同级目录，避免将两个项目混在一起。

```sh
make build-cli VERSION=v1.1.0
gozen="$PWD/bin/gozen"
"$gozen" version
"$gozen" init example.com/shop --dir ../shop
cd ../shop
"$gozen" module order
"$gozen" bff admin --module order
make lint build test
bin/admin_bff serve --env dev
```

生成命令本身无需网络或 Git。首次构建 CLI 或业务项目时，Go 需要从模块缓存或网络获得依赖。也可以把编译好的 gozen 文件放进 PATH，在空目录执行 `gozen init example.com/shop`。

打开 [Admin 接口文档](http://127.0.0.1:8182/docs)，或在另一个终端验证示例接口。监听地址以生成的 dev.yaml 为准。

```sh
curl -fsS http://127.0.0.1:8182/readyz
curl -fsS http://127.0.0.1:8182/api/admin/v1/order/1
curl -fsS http://127.0.0.1:8182/openapi.json
```

第一条记录的名称为“示例记录”。请求 ID 为 0 时返回 HTTP 400 和业务码 40000，ID 为 2 时返回 HTTP 404 和业务码 40402。Ctrl+C 停止前台进程。后台管理可使用 `bin/admin_bff start --env dev`、`status` 和 `stop`，各次使用相同环境参数。

## 开发热重载

v0.3.1 新增 `gozen dev [端名]`，默认运行 web_bff 的 dev 环境。先停止同一端的旧实例，在上面的 shop 目录执行以下命令。

```sh
"$gozen" dev admin --env dev
```

修改 `internal/module/order/repository` 中的示例记录并保存，再请求 `/api/admin/v1/order/1`。故意写入语法错误时，终端会显示编译错误，原进程继续服务。修复并保存后会再次尝试。用 Ctrl+C 退出。

在原框架仓库可用下列命令启动 Web 示例。此处仅为本次运行关闭外部依赖。

```sh
WEB_BFF_MYSQL_ENABLED=false WEB_BFF_REDIS_ENABLED=false make dev BFF=web_bff
```

- `--dir` 指定项目根目录，`--config` 相对于该目录解析。配置依次取显式参数、端级环境变量（如 `WEB_BFF_CONFIG`）、`configs/<端名>/<环境>.yaml`。Make 对应变量为 `BFF`、`CONFIG_ENV` 和 `CONFIG_FILE`。
- 每 200 毫秒比较文件路径和内容。监听 `cmd/<端名>` 与 `internal` 下的非测试 Go 文件、go.mod、go.sum、选中的配置文件和 `configs/shared` 下的 YAML。源码链接指向普通文件时会跟踪目标内容、改指、断开和恢复，不递归访问目录链接。忽略隐藏目录、下划线开头的目录、vendor、测试文件以及构建和运行目录。其他路径的 includes 或嵌入资源变化需手动重启。用 `--debounce 500ms` 调整连续保存的静默时间，默认 350 毫秒。
- 使用本机 Go 工具链编译临时程序，关闭外层 Go 工作区。编译和 `config validate` 成功后，确认监听文件未变，再向当前服务的独立进程组发送 SIGTERM，完成清理后启动新进程。
- Ctrl+C、SIGTERM 或终端挂断（SIGHUP）会停止监听并清理本次启动的服务进程组。主进程提前退出时，同组辅助进程也会收到 SIGTERM。等待超过 `--stop-timeout`（默认 30 秒）会向该组发送 SIGKILL。自行脱离该组的进程和独立启动的实例需另行管理。
- 配置校验不会连接外部依赖。替换进程时请求可能短暂中断。如新进程因端口占用或外部依赖离线退出，终端会显示错误，修复后修改监听文件或重启命令。此功能仅用于本地开发，未提供运行时配置切换或启动失败自动回退。

## 跨平台构建与校验

在原框架仓库中执行以下命令。新项目可将新版 gozen 放入 PATH，或给 Make 传入 `GOZEN=/绝对路径/gozen`。已有 v0.3.0 项目可直接调用新版 CLI，无需重新生成源码。

```sh
make -j2 dist verify-dist VERSION=v1.1.0
bin/gozen verify bin/dist/v1.1.0
```

同时指定 `dist` 和 `verify-dist` 时，即使 Make 并行执行，校验也会等待构建成功。单独运行 `make verify-dist VERSION=v1.1.0` 只检查已有目录，使用自定义路径时传入相同的 `DIST_DIR`。

框架默认构建 Web、App、worker 和 gozen 四个命令。生成项目构建已有的 `cmd/*_bff` 和 `cmd/worker`。旧项目缺少后者时仍可正常构建。每个命令各有四个目标。Linux 对应 `linux/amd64` 和 `linux/arm64`，macOS 对应 `darwin/amd64` 和 `darwin/arm64`。如需缩小范围，可在框架仓库中执行以下命令。

```sh
bin/gozen build web app --targets linux/amd64,linux/arm64 --out bin/linux-only \
  --version v1.1.0 --commit "$(git rev-parse --short HEAD)"
bin/gozen verify bin/linux-only
```

单独构建后台程序可使用 `gozen build worker --out bin/worker-only`。若项目同时包含 `cmd/worker` 和 `cmd/worker_bff`，请选择完整的 `worker_bff` 构建业务端。开发热重载仅用于 BFF。

| 参数 | 行为 |
| --- | --- |
| `--targets` | 以逗号分隔，Make 对应 `TARGETS`。不支持空列表、重复或未知平台 |
| `--out` | 相对于项目根目录或使用绝对路径。默认 `bin/dist/<版本>`，Make 对应 `DIST_DIR`。仅写入新目录，同版本重建请另选目录 |
| `--version`、`--commit`、`--built-at` | 直接执行 CLI 时默认取 dev、unknown 和当前 UTC 时间。Make 读取 `VERSION`、`COMMIT` 和 `BUILT_AT`，默认尝试读取 Git 短提交号。构建时间使用 RFC3339，每批共用一个时间戳 |

每个目标使用 `CGO_ENABLED=0`、`GOWORK=off` 和 `-trimpath`，依赖 cgo 的业务扩展需自行处理。全部目标通过构建信息校验后一起写入最终目录。每个文件按 `<系统>-<架构>/<命令>` 命名，例如 `linux-arm64/web_bff`。

`gozen verify` 无需项目源码或目标平台运行环境。它从目录重建清单，核对 Unix 可执行权限位、命令入口、平台、CGO 设置、各平台命令集合以及文件的 SHA-256。校验失败返回非零状态。传输时应保留文件权限。若文件没有任何执行位，即使内容未变也会被拒绝。也可以在产物目录运行 Linux 的 `sha256sum -c SHA256SUMS` 或 macOS 的 `shasum -a 256 -c SHA256SUMS`。校验和用于发现内容变化，分发时仍需通过可信渠道提供清单。

## 命令与文件

四个生成命令都支持 `--dir` 或 `-d` 指定项目根目录，默认值为当前目录。已有文件和同名模块或端会保留，冲突时命令返回非零状态。请在支持 `flock` 的 Unix 本地文件系统上运行。多个命令同时操作同一个项目时会依次执行，锁覆盖目录检查、分配端口、写入和失败回滚。进程结束会释放锁，无需清理锁文件。

| 命令 | 生成结果与约束 |
| --- | --- |
| `gozen init example.com/shop` | 使用 Go 模块路径规则校验名称，支持 `example.com/shop/v2`。路径不能含独立的 `vendor` 段。生成 Web、App、Worker、Hello 示例、框架内部包、模型生成工具、测试、配置和 Makefile |
| `gozen module order` | 生成 `internal/module/order` 下的模型、内存仓储、详情服务、构造函数和单测。名称使用小写字母和数字，以字母开头，并符合 Go 导入路径规则。关键字、保留目录名及 `aux`、`con`、`nul`、`com1` 等名称会被拒绝 |
| `gozen bff admin --module order` | 接入上一步生成的模块，创建 `cmd/admin_bff`、应用工厂、端内 DTO、Handler、视图、路由、测试及配置。支持 `admin` 或 `admin_bff`，去掉后缀的名称须匹配 `^[a-z][a-z0-9]*$` |
| `gozen middleware audit --shared` | 在 `internal/bff/middleware/audit.go` 创建公用中间件 |
| `gozen middleware audit --bff admin` | 在已有的 `internal/bff/admin_bff/middleware/audit.go` 创建端内中间件。也可用 `--bff admin_bff` |
| `gozen bff ops --port 9182` | 省略模块时接入内置 Hello 的 GET 和表单接口。新端复用现有进程管理、健康探针、校验、响应和 OpenAPI 实现 |

`module` 命令只增加共享代码。已有端需要显式接入新模块，参考[新增共享业务模块](development.md#实战二--新增共享业务模块)。`bff --module` 使用生成的 `New`、`Detail` 和 `ErrNotFound` 契约，手工修改这些接口后需同步调整接入代码。新增模块使用示例业务码，扩展到更多业务时按[开发规范](standards.md)分配业务码并维护契约测试。

## 生成业务中间件

在上面的 shop 项目中执行以下命令。中间件名沿用模块的命名规则，`doc` 留作包说明。每次只能选一个作用域，同一作用域重复创建会报错并保留原文件。

```sh
"$gozen" middleware audit --shared
"$gozen" middleware audit --bff admin
```

两个模板各提供一个放行请求的 `Audit() gin.HandlerFunc`。按业务需要修改，在 `internal/bff/admin_bff/router/router.go` 的导入块加入以下两行。

```go
local "example.com/shop/internal/bff/admin_bff/middleware"
shared "example.com/shop/internal/bff/middleware"
```

在 `api.Use(deps.API...)` 之后、注册业务路由之前挂载。Web 端如需同一公用逻辑，只导入公用包并调用 `api.Use(shared.Audit())`。

```go
api.Use(shared.Audit(), local.Audit())
```

生成命令不会修改已有路由，框架的请求 ID、访问日志和异常恢复仍由 `httpkit` 提供。新项目和新增端会创建公用及端内的 `middleware/doc.go`，已有包说明和业务代码保持原样。旧项目可直接使用新版 CLI 补齐所选目录。

## 配置与端口

新项目的 BFF 默认关闭 MySQL 和 Redis，仅 dev 启用文档。独立的 [Worker 和 Cron](worker.md) 使用自己的配置及 Redis 连接，按需启动。下表为独立项目的端口。框架仓库的 App 开发端口为 18081。每个新端有自己的环境变量前缀，例如 `ADMIN_BFF_SERVER_ADDR`，PID 和日志按端名、环境分别放在 run 目录。

| 环境 | Web | App | 首个新增端 | 配置 |
| --- | ---: | ---: | ---: | --- |
| local | 8080 | 8081 | 8082 | 复制 local.example.yaml 为 local.yaml |
| dev | 8180 | 8181 | 8182 | dev.yaml |
| test | 8280 | 8281 | 8282 | test.yaml |
| prod | 8380 | 8381 | 8382 | prod.yaml |

默认从 8182 开始选择开发端口。local、test、prod 分别减 100、加 100、加 200，故指定的 `--port` 范围为 101 至 65335。生成器检查 `configs/*_bff/*.yaml` 直接声明的数字端口。通过 includes 或环境变量覆盖的地址，以及系统中其他进程使用的端口，需在启动时另行确认。

## 按端生成数据库模型

生成项目保留框架的 `make gen-model` 参数。默认值为 `BFF=web_bff`、`CONFIG_ENV=dev` 和 `DATABASE=default`。下面的示例从 Admin 测试环境的 orders 数据源读取指定表。先在 `configs/admin_bff/test.yaml` 启用该命名实例，通过 `ADMIN_BFF_MYSQL_ORDERS_DSN` 注入连接信息。

```sh
make -n gen-model BFF=admin_bff CONFIG_ENV=test DATABASE=orders TABLES=orders
make gen-model BFF=admin_bff CONFIG_ENV=test DATABASE=orders TABLES=orders
go test ./internal/generated/orders/...
```

第一条命令仅打印参数。可用 `CONFIG_FILE` 显式指定配置文件，`TABLES` 支持逗号分隔，留空时会读取该库的所有表。

## 按模块生成仓储

v1.1.0 发布分支增加可选的 `MODULE`，框架和新生成的项目都可使用。假设已经启用 Web 的默认 MySQL 实例并提供了连接信息。

```sh
make gen-model MODULE=user TABLES=users,user_roles
go test ./internal/module/user/...
```

生成器在 `internal/module/user` 下创建或更新 `model`、`query`、`repository`。若还需要 `gozen module user` 的示例服务，先创建模块，再生成仓储。新仓储不会自动替换内存示例。省略 `MODULE` 仍按数据库实例生成。见[仓储方法和事务示例](extensions.md#模块仓储)。

## 验证与维护

- 在框架仓库执行 `make test-cli`。测试会在临时源码副本加入忽略文件，检查二进制和生成结果是否干净，验证跨进程端口分配与模型参数，再检查独立项目的依赖、编译、四个进程、路由隔离和文档开关。
- 在框架仓库为 `INTEGRATION_MYSQL_DSN` 指定独立空测试库，执行 `make test-modelgen`。该测试创建并清理 `users`、`user_roles`、`events` 三张表，分别验证原模块路径和独立项目中的旧命令、多表生成、编译、CRUD 与事务回滚。也可通过 `make verify-release` 使用隔离容器。
- 在框架仓库执行 `make test-tools`，实测源码链接变化和配置失败后的恢复、HTTP 响应更新、进程组退出、宿主环境隔离、并行构建与产物篡改。执行 `make -j2 dist verify-dist` 可检查完整构建矩阵。
- 分发 CLI 前从干净的源码检出构建。[骨架文件清单](../skeleton.go)和[模板清单](../internal/scaffold/files.go)逐项列出允许嵌入的文件。新增框架文件时同步审核清单。已列入的文件使用构建时的内容，避免在这些文件中写入私有配置。
- 在生成的项目执行 `make build` 编译全部 `cmd/*_bff` 和 `cmd/worker`，使用 `make test-race` 执行竞态检查。模型生成继续使用 `tools/modelgen`，按项目实际配置提供数据库和表名。
- CLI 不复制本地配置、运行文件、部署清单或 CI 工作流。生产部署前按实际需求配置认证、监听地址、外部服务和密钥。服务模板默认没有业务认证。
- 替换 CLI 仅影响后续生成。升级已有项目时，在另一个空目录用原模块路径生成基线并审阅差异，按需合并。回退前保留源码与二进制，详见[升级指南](../UPGRADE.md)。

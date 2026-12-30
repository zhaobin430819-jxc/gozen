# GoZen · Gin 双 BFF 框架

[v1.1.0 更新记录](CHANGELOG.md#v110) · [升级指南](UPGRADE.md) · [GoZen CLI](docs/cli.md) · [运行时配置更新](docs/reload.md)

Go module 为 `gozen.com/framework`。Web、App 分别编译成独立的 Unix 可执行文件，各自管理配置、连接池、HTTP 服务、PID 和日志。两个进程各自注册健康探针和 Hello 接口，通过进程内调用复用同一套问候服务。

[GoZen 扩展指南](docs/extensions.md) 包含多文件配置、命名数据源、缓存、生命周期、HTTP 客户端、OpenAPI、代码生成和追踪示例。使用 dev 配置启动后，可访问 [Web 接口文档](http://127.0.0.1:8180/docs) 或 [App 接口文档](http://127.0.0.1:18081/docs)。

## [v1.1.0 正式版](https://github.com/zhaobin430819-jxc/gozen/releases/tag/v1.1.0)

GoZen v1.1.0 于 2026 年 12 月 30 日发布。[四平台发布包](https://github.com/zhaobin430819-jxc/gozen/releases/download/v1.1.0/gozen-v1.1.0.tar.gz)包含 Linux 和 macOS 的 amd64、arm64 版本，每个平台提供 `gozen`、`web_bff`、`app_bff` 和 `worker`。使用前请先[校验发布包](UPGRADE.md#校验发布包)。

`make gen-model MODULE=user TABLES=users,user_roles` 可生成[模块仓储](docs/extensions.md#模块仓储)。`gozen middleware audit --shared` 和 `gozen middleware audit --bff web` 可创建[公用及端内中间件](docs/cli.md#生成业务中间件)。

在仓库根目录执行 `make test-example` 验证[独立预约示例](examples/booking/README.md)，执行 `make bench` 测量[双端性能](docs/benchmarks.md)。参阅[支持范围及弃用规则](docs/compatibility.md)和[升级与回退演练](UPGRADE.md#升级与回退演练)。

## 开发文档导航

| 任务 | 文档 |
| --- | --- |
| 从空目录创建独立项目、业务模块和新 BFF | [GoZen CLI](docs/cli.md) |
| 配置 Session、限流、幂等和私有文件存储 | [可选业务能力](docs/api.md) |
| 用 `ip2region.Lookup(ip)` 离线查询归属地，执行 `make update-ip2region` 更新双栈数据库 | [IP 归属地查询与数据更新](internal/pkg/ip2region/README.md) |
| 投递、消费、定时执行与取消后台任务 | [Worker 与 Cron](docs/worker.md) |
| 启动双端、理解架构、按示例新增接口或业务模块 | [开发手册](docs/development.md) |
| 统一目录、接口、配置、组件与测试约定 | [开发规范与评审清单](docs/standards.md) |
| 核对 v0.2.0 的实现范围、验证缺口和处理优先级 | [待完善清单](docs/backlog.md) |
| 查看 v0.2.1 至 v1.1.0 的分期目标与验收条件 | [版本迭代路线](docs/roadmap.md) |
| 查询配置样例、组件使用和上线操作 | [扩展指南](docs/extensions.md) · [使用与部署](docs/framework.md) |

## 生成独立项目

在框架仓库根目录构建 CLI，使用空的同级目录创建业务项目。新项目的 BFF 默认关闭 MySQL 和 Redis。

```sh
make build-cli VERSION=v1.1.0
gozen="$PWD/bin/gozen"
"$gozen" init example.com/shop --dir ../shop
cd ../shop
"$gozen" module order
"$gozen" bff admin --module order
make build test
bin/admin_bff serve --env dev
```

访问 [Admin 文档](http://127.0.0.1:8182/docs) 或[示例详情](http://127.0.0.1:8182/api/admin/v1/order/1)。端口选择、命名及维护方式见 [CLI 指南](docs/cli.md)。下文的命令均在原框架仓库执行。

## 开发热重载与跨平台构建

在框架仓库执行以下命令。保存 Go 源码后，编译及配置校验通过才会替换 Web 进程。按 Ctrl+C 停止监听并清理服务进程组，再执行下一条命令。

```sh
WEB_BFF_MYSQL_ENABLED=false WEB_BFF_REDIS_ENABLED=false make dev
make -j2 dist verify-dist VERSION=v1.1.0
```

默认在新目录 `bin/dist/v1.1.0` 生成 Linux、macOS 各自的 amd64、arm64 产物和 SHA256SUMS。再次构建请指定新的 `DIST_DIR`。详见[热重载](docs/cli.md#开发热重载)与[构建参数](docs/cli.md#跨平台构建与校验)。

## 后台任务与定时调度

独立进程使用单节点 Redis 队列。以下示例需要本机开发 Redis，默认地址为 `127.0.0.1:6379`。无需启动 Web 或 App。

```sh
make build-worker
bin/worker config validate --env dev
bin/worker enqueue hello --id greeting-1 --payload '{"name":"Ada","lang":"en"}'
bin/worker serve --env dev
```

另开终端用 `bin/worker status greeting-1` 查询任务，按需运行 `bin/worker cron --env dev` 每分钟投递一次。任务按 ID 去重，失败或租约过期后可能再次执行。处理外部副作用时需保证业务幂等。详见[队列配置、取消与停机排空](docs/worker.md)。

## Hello 全链路示例

[逐层查看代码和运行步骤](examples/hello/README.md) · [HTTP 请求样例](examples/hello/hello.http) · [可选的 MySQL 8 初始化脚本](examples/hello/mysql.sql)

| 入口 | 开发环境请求 | 返回的 data |
| --- | --- | --- |
| Web | `GET http://127.0.0.1:8180/api/web/v1/hello?name=Ada&lang=en` | `{"name":"Ada","lang":"en","message":"Hello, Ada!"}` |
| Web 表单 | `POST http://127.0.0.1:8180/api/web/v1/hello/en`，表单 `name=Ada` | `{"name":"Ada","lang":"en","message":"Hello, Ada!"}` |
| App | `POST http://127.0.0.1:18081/api/app/v1/hello`，JSON 请求体 `{"name":"小明"}` | `{"message":"你好，小明！"}` |

[自定义中英文校验提示](examples/hello/README.md#自定义中英文校验提示) 使用 `Accept-Language` 切换校验错误语言。DTO 只写字段来源和 `validate` 规则，中英文文案在同目录的 `hello_messages.go` 中维护。

从路由进入 Handler 后，参数依次经过 BFF 视图服务、共享 Hello 模块服务和模板仓储。Hello 始终使用内置模板。MySQL 和 Redis 的开关只影响基础设施的初始化和就绪检查。只想看请求响应时可以直接运行以下测试，无需连接外部服务。

```sh
GIN_MODE=release go test -v -count=1 ./internal/bff -run '^TestHello'
```

## 无外部依赖启动

在项目根目录运行下列命令，访问 `http://127.0.0.1:8180/api/web/v1/hello`。另一终端可用 `APP_BFF_MYSQL_ENABLED=false APP_BFF_REDIS_ENABLED=false bin/app_bff serve --env dev` 启动移动端。

```sh
make build
WEB_BFF_MYSQL_ENABLED=false WEB_BFF_REDIS_ENABLED=false bin/web_bff serve --env dev
```

[框架使用与部署指南](docs/framework.md) 包含超时、事务、分页、扩展点、监控、迁移、容器和 systemd 示例。

## 快速开始

在项目根目录执行以下命令。需要 Go 1.27.5。下文沿用默认配置，启用 MySQL 8 和 Redis。进程管理使用 Unix 的 Setsid、信号和 POSIX 文件锁，运行目录应放在当前服务账户独占的本地文件系统。

```sh
go mod download
go build -o bin/ ./cmd/...
bin/web_bff version
bin/app_bff version
cp -n configs/web_bff/local.example.yaml configs/web_bff/local.yaml
cp -n configs/app_bff/local.example.yaml configs/app_bff/local.yaml
```

可在 local.yaml 中填写 `mysql.default` 下的 host、port、username、database，通过 `WEB_BFF_MYSQL_PASSWORD` 或 `APP_BFF_MYSQL_PASSWORD` 注入密码。[结构化配置示例](docs/extensions.md#命名实例与缓存)。

也可以用密钥管理系统设置 `WEB_BFF_MYSQL_DSN` 和 `APP_BFF_MYSQL_DSN`。本地也可在 Bash 或 zsh 中隐藏输入。DSN 使用 go-sql-driver/mysql 格式，包含已有数据库名，建议启用 `parseTime=true`。下方命令会分别读取两个完整 DSN。

```sh
printf 'Web MySQL DSN > '
read -rs WEB_BFF_MYSQL_DSN
printf '\nApp MySQL DSN > '
read -rs APP_BFF_MYSQL_DSN
printf '\n'
export WEB_BFF_MYSQL_DSN APP_BFF_MYSQL_DSN
export GIN_MODE=release
bin/web_bff config validate
bin/app_bff config validate
```

Redis 默认使用 `127.0.0.1:6379` 的 DB 0。启用密码时，分别注入 `WEB_BFF_REDIS_PASSWORD` 和 `APP_BFF_REDIS_PASSWORD`，启用 ACL 时再设置相应的 `REDIS_USERNAME`。YAML 中的密码和 DSN 仅支持单个环境变量引用。配置校验只读取文件、环境变量并检查格式，不连接服务。

## 按环境启动

在项目根目录执行 `bin/<bff> serve --env <环境名>`。开发、测试、生产的 YAML 已随项目提供，可直接选择，无需从本地模板复制。省略 `--env` 且未设置环境变量时，使用上文准备的 `local.yaml`。

| 环境 | 参数 | 各 BFF 配置目录下的文件 | Web 端口 | App 端口 | 日志 |
| --- | --- | --- | --- | --- | --- |
| 本地 | `--env local` | `local.yaml` | 8080 | 8081 | info 文本 |
| 开发 | `--env dev` | `dev.yaml` | 8180 | 18081 | Web 为 debug 文本，App 为 info JSON |
| 测试 | `--env test` | `test.yaml` | 8280 | 8281 | info JSON |
| 生产 | `--env prod` | `prod.yaml` | 8380 | 8381 | info JSON |

以下各行是独立示例。先为对应进程注入该环境的 MySQL DSN 和 Redis 配置。切换 `--env` 会选择 YAML，已导出的环境变量仍会覆盖文件中的值。不要在不同环境间复用生产凭据。

```sh
bin/web_bff config validate --env dev    # 打印 configs/web_bff/dev.yaml 的绝对路径
bin/web_bff serve --env dev
bin/app_bff serve --env test
WEB_BFF_ENV=test bin/web_bff serve
```

各环境默认只监听 `127.0.0.1`，可用 `WEB_BFF_SERVER_ADDR` 或 `APP_BFF_SERVER_ADDR` 覆盖。启动日志会列出实际环境、配置文件路径和监听地址。若已指定 `--config`、`WEB_BFF_CONFIG` 或 `APP_BFF_CONFIG`，请先移除对应的文件路径覆盖，再通过 `--env` 切换文件。

开发、测试和生产各自使用 `run/<bff>/<环境名>/` 下的 PID、锁和后台日志。管理后台实例时使用与启动时一致的环境。

```sh
bin/web_bff start --env dev
bin/web_bff status --env dev
bin/web_bff restart --env dev
bin/web_bff stop --env dev
```

## 运行和关机

**生产环境使用前台模式**。在 systemd 或容器中每个进程只运行一个 `serve`，由外部进程管理器负责重启，设置 `GIN_MODE=release` 避免 Gin 的调试输出。两个命令应分别在独立终端或服务单元执行。

```sh
GIN_MODE=release bin/web_bff serve --env prod
GIN_MODE=release bin/app_bff serve --env prod
```

按 Ctrl+C 或让管理器发 SIGTERM。程序先把就绪状态改为 false，再调用 HTTP Shutdown，默认最多等待 12 秒。超过期限会关闭剩余 HTTP 连接，第二次信号可中断等待。随后停止探测，等待在途组件调用结束，逆序关闭组件，最后同步普通文件日志并释放 PID 锁。`stop` 默认等待 21 秒，调整排空或组件时限时请同步核对[外部管理器的停止期限](docs/framework.md#配置约定)。

**本地或裸机可选择后台模式**。同一实例不要与前台托管混用。请使用编译好的二进制。以下启动、探针和关机示例使用本地环境。

```sh
bin/app_bff start
bin/web_bff start
bin/web_bff status
bin/web_bff restart
bin/app_bff status
```

`start` 以独立会话重新执行本二进制的 `serve`，标准输入连接 /dev/null，标准输出和错误追加到对应的日志文件。子进程成功监听后通过管道通知父进程，父进程检查 /healthz 和锁持有者，默认启动期限为 15 秒。失败时回收子进程。两个 BFF 各自以文件锁防止重复启动。

| BFF | 默认配置 | 默认地址 | 业务路由组 | 示例配置的运行目录 |
| --- | --- | --- | --- | --- |
| web_bff | configs/web_bff/local.yaml | 127.0.0.1:8080 | /api/web/v1 | run/web_bff/ |
| app_bff | configs/app_bff/local.yaml | 127.0.0.1:8081 | /api/app/v1 | run/app_bff/ |

```sh
curl -i http://127.0.0.1:8080/healthz
curl -i http://127.0.0.1:8080/readyz
curl -i http://127.0.0.1:8081/readyz
curl -i -H 'X-Request-ID: local-42' http://127.0.0.1:8080/api/web/v1/missing
curl -i -X POST http://127.0.0.1:8080/healthz
```

存活检查不查外部依赖。就绪检查在同一个 `server.probeTimeout` 内检查已启用且 `required: true` 的 MySQL 和 Redis，失败或正在关机时返回 503。两个探针都在业务前缀之外。上面最后两个请求分别得到 404 和 405。404 响应示例如下，时间戳为 Unix 毫秒。

```json
{"code":40400,"msg":"接口不存在","data":null,"timestamp":1798167640797}
```

演示 Web 关机及 App 隔离。

```sh
bin/web_bff stop
bin/web_bff status         # stopped pid=0，退出码非零
bin/web_bff stop           # not running，退出码 0
bin/app_bff status         # 仍为 running
bin/app_bff stop
```

- `stop` 先核对锁文件中的 BFF 名、PID 文件和内核报告的锁持有者，再发 SIGTERM。超时默认报错，显式使用 `stop --force` 才会重新核对并发 SIGKILL。正常退出后保留空闲的 .lock 文件，不能在服务运行时删除它。
- `status` 检查进程锁。应用是否可接流量由 /readyz 判断。`restart` 在未运行时直接启动。检查和停止只读取进程管理配置，无需数据库凭据。重启会先校验完整配置。
- 实例由 BFF 名及解析后的 PID 路径识别。示例中 Web 使用 `run/web_bff/web_bff.pid` 和 `run/web_bff/web_bff.log`，App 使用 `run/app_bff/app_bff.pid` 和 `run/app_bff/app_bff.log`。如将同一目录下的配置复制到 `alternate.yaml`，保持 PID 路径不变，`bin/web_bff status --config configs/web_bff/alternate.yaml` 可管理同一实例。

## 启动横幅

从项目根目录运行服务，直接编辑 [banner.txt](banner.txt) 即可自定义多行横幅。保留图案中的缩进，按需使用 `{service}`（服务名）、`{env}`（环境）和 `{version}`（构建版本）。修改后重启生效，无需重新编译。

各服务在自己的 YAML 中只配置开关。例如在 [App 开发配置](configs/app_bff/dev.yaml) 中关闭横幅：

```yaml
banner:
  enabled: false
```

未配置时默认开启。随项目提供的开发、本地示例开启，测试、生产配置关闭。临时关闭可用 `APP_BFF_BANNER_ENABLED=false`、`WEB_BFF_BANNER_ENABLED=false` 或 `WORKER_BANNER_ENABLED=false`。文件从进程工作目录读取，缺失、空白、不可读或超过 64 KiB 时显示内置简版横幅。

BFF 前台 `serve` 将横幅写到标准错误，Worker 的 `serve` 和 `cron` 写到标准输出，各自与结构化日志分开。BFF 的 `start`、`restart` 只在交互终端显示一次。后台日志、状态查询和配置校验不会输出横幅。

## 配置优先级

- 文件选择依次为 `--config`、`<BFF>_CONFIG`、`configs/<bff>/<env>.yaml`。默认路径和命令行传入的相对配置文件名从工作目录解析。
- 选择文件时，环境依次取 `--env`、`<BFF>_ENV`、`local`。加载后同一字段的优先级从高到低是显式参数、环境变量、YAML、内置默认值。根命令的两个参数在所有子命令上均可使用。`version` 无需配置。
- 每个配置文件内的相对路径都以该文件所在目录为基准，包括显式的 `runtime.pidFile` 和 `runtime.logFile`。省略这两个字段时由 `runtime.runDir` 与二进制名称推导。
- 普通字段使用 BFF 前缀，按点和驼峰单词拆分并转为大写，例如 `WEB_BFF_SERVER_ADDR`、`APP_BFF_SERVER_SHUTDOWN_TIMEOUT`、`WEB_BFF_RUNTIME_PID_FILE`。示例只对单条命令生效。

```sh
bin/web_bff --env local config validate
bin/app_bff config validate --config configs/app_bff/local.example.yaml
WEB_BFF_SERVER_ADDR=127.0.0.1:9080 bin/web_bff --env local serve
```

- `log.format: auto` 在 local 使用 text，其余环境使用 JSON。默认级别 info。GORM 记录错误及超过 `mysql.slowThreshold` 的查询耗时，不输出插值 SQL。访问日志包含请求 ID、路径、方法、状态、延迟和客户端 IP，不记录查询字符串、请求体或 Authorization。默认不信任代理转发头。
- CORS 默认为关闭。启用时需填写 `cors.origins`，携带凭据时需逐项填写明确来源，禁止通配符。跨域预检成功返回 204。

## 代码结构

按 [项目约定](AGENTS.md)，源码、测试和配置文件中的手写注释必须使用中文。

以下为主要目录。构建产物、运行文件和本地配置由 .gitignore 排除。

```text
framework-for-gin/
├── cmd/                     # 业务进程和独立 gozen 命令
├── configs/                 # 按进程和环境区分配置
├── deploy/                  # Docker、systemd 和日志轮转
├── docs/                    # 使用与部署指南
├── examples/hello/          # 示例及接口说明
├── integration/             # 进程生命周期和事务测试
├── internal/
│   ├── app/                 # 启动与停止
│   ├── bff/                 # 两端路由、处理器、视图及业务错误映射
│   ├── bootstrap/           # 组装时使用的依赖
│   ├── config/              # 配置加载和校验
│   ├── infra/               # 数据库、缓存、日志、时钟、指标和追踪
│   ├── module/              # 业务模块
│   ├── pkg/                 # 公共组件
│   ├── scaffold/            # 项目、模块和 BFF 生成器及模板
│   ├── tooling/             # 开发热重载、跨平台构建与校验
│   └── worker/              # Redis 队列、消费者和定时调度
├── migrations/              # Goose 迁移
└── Makefile
```

`internal/app` 负责组合依赖和管理资源。每个 BFF 只注册自己的业务路由组。共享探针、请求 ID、访问日志、Recovery 和可选 CORS 由 `internal/pkg/httpkit` 集中注册。AccessLog 位于 Recovery 外层，已写出的响应在 panic 后不会被重复写入。GORM 连接封装在 infra/database，BFF 不依赖数据库实现。eko/gocache 使用相同的 Redis 客户端，关闭客户端即可释放资源，本轮没有业务缓存读写。

Gin 绑定请求参数，绑定成功后由 `github.com/go-playground/validator/v10` 的 `StructCtx` 校验 DTO。Handler 调用注入的 `Validator.Query`、`Validator.Form`、`Validator.Path` 或 `Validator.JSON`，校验失败后调用 `Writer.InvalidParams`。所有入口都支持自定义中英文提示，默认中文。校验响应为 HTTP 400、业务码 40000，`data.fields` 以对外字段名为键，无法解析的输入使用键 `_`。

## 测试

```sh
gofmt -l .
go mod verify
go build ./...
go vet ./...
go test ./...
go test -race ./...
```

执行 `make test-race` 可检查两端 OpenAPI 契约和回环 HTTP 故障。`make test-cli` 在空目录生成并运行独立项目。`make test-tools` 验证热重载及产物校验。使用独立的无密码 Redis 执行 `GOZEN_TEST_REDIS_ADDR=127.0.0.1:6379 make test-worker` 验证后台任务。执行 `make verify-release` 可在隔离环境验证双端镜像、Worker 和 Cron、Goose 迁移与回退、MySQL 主从复制与回主、双进程 Redis 缓存恢复、示例仓储、OTLP 采集和模型生成。详见[扩展指南](docs/extensions.md#验证)。

默认测试不依赖 MySQL 或 Redis。使用 `make test-standalone` 可运行无外部依赖的双进程测试。集成测试使用临时目录、随机回环端口和实际编译的两个二进制。选用隔离的 MySQL 8 测试库和 Redis，测试会调用探针和 Hello 接口，事务测试会创建连接级临时表，需要 CREATE TEMPORARY TABLES 权限。两个 BFF 无需创建示例表。也可直接注入独立的 INTEGRATION 环境变量。

```sh
export INTEGRATION_MYSQL_DSN="$WEB_BFF_MYSQL_DSN"
export INTEGRATION_REDIS_ADDR="${WEB_BFF_REDIS_ADDR:-127.0.0.1:6379}"
export INTEGRATION_REDIS_USERNAME="${WEB_BFF_REDIS_USERNAME:-}"
export INTEGRATION_REDIS_PASSWORD="${WEB_BFF_REDIS_PASSWORD:-}"
go test -tags=integration -count=1 -v ./integration
```

测试覆盖跨配置管理、PID 不匹配、重复启动、Web 重启与 App 隔离、端口占用、Redis 启动失败和进程清理。

## 版本快照

2026-12-25。Go 1.27.5，日志使用标准库 log/slog。以下版本与本次 Go 代理查询结果一致，完整模块版本和校验和见 go.mod、go.sum。

| 模块 | 版本 |
| --- | --- |
| github.com/gin-gonic/gin | v1.12.0 |
| gorm.io/gorm | v1.31.2 |
| gorm.io/driver/mysql | v1.6.0 |
| github.com/spf13/viper | v1.21.0 |
| github.com/spf13/cobra | v1.10.2 |
| github.com/dromara/carbon/v2 | v2.7.3 |
| github.com/redis/go-redis/v9 | v9.24.1 |
| github.com/eko/gocache/lib/v4 | v4.4.0 |
| github.com/eko/gocache/store/redis/v4 | v4.2.13 |
| github.com/go-playground/validator/v10 | v10.30.6 |

## 下一步

新增模块时，可参考 Hello 示例，在 `internal/module/<模块>/module.go` 中组装仓储和服务。在需要该模块的 BFF 下新增 `router/<模块>.go`，组装本端服务、Handler 并注册接口，再从 `router/router.go` 显式调用注册函数。已有模块新增接口时，在对应的路由文件中注册即可。组装时从 `deps.Resources` 获取已启用的组件，具体仓储适配器实现业务接口。模块服务仅接收其所需的接口。[资源生命周期与升级说明](docs/framework.md#资源生命周期)

模块接口首参使用 context.Context，只传基本类型和模块 DTO。每个模块拥有自己的表和事务，跨模块通过 service 接口调用。BFF 负责绑定、映射和视图编排，禁止直接访问持久化层。

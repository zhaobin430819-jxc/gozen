# GoZen 更新记录

## 未发布

- 新增 [ip2region 公共包](internal/pkg/ip2region/README.md)，可离线查询 IPv4 和 IPv6 的归属地。框架和 CLI 创建的新项目均可运行 `make update-ip2region` 下载并校验两份官方 xdb 数据，现有端无需修改配置。

## v1.1.0

2026 年 12 月 30 日[正式发布](https://github.com/zhaobin430819-jxc/gozen/releases/tag/v1.1.0)。[PR #2](https://github.com/zhaobin430819-jxc/gozen/pull/2) 合并到 `main` 后，在合并提交 [`fa84456`](https://github.com/zhaobin430819-jxc/gozen/commit/fa84456a5caf4364dcbdf4b7990600337a8d010b) 上创建附注标签 `v1.1.0`。本次升级无需数据库迁移，详见[升级指南](UPGRADE.md)。

### 主要变更

- B15　框架和独立项目的 `make gen-model` 增加可选参数 `MODULE`，支持[模块仓储](docs/extensions.md#模块仓储)、完整复合主键和上下文事务。无主键表只生成新增和列表。省略 `MODULE` 保持按实例生成。
- B16　新增 [`gozen middleware`](docs/cli.md#生成业务中间件)，通过 `--shared` 或 `--bff` 指定作用域。新项目及新增端初始化中间件包，路由显式注册。
- 框架仓库 App 端的 dev、test、prod 分别监听 18081、8281、8381，PID 和后台日志按环境隔离。独立项目的 App 开发端口仍为 8181。
- BFF、Worker 和 Cron 支持[启动横幅](README.md#启动横幅)。在项目根目录编辑 `banner.txt`，按服务和环境设置 `banner.enabled`。新项目包含横幅示例。
- `make package` 固定打包框架的四个入口，避免把开发机额外生成的 BFF 带入归档。普通 `make dist` 仍构建项目中的全部命令。

### v1.1.0 发布验收

[发布分支](https://github.com/zhaobin430819-jxc/gozen/actions/runs/52650361957)、[PR](https://github.com/zhaobin430819-jxc/gozen/actions/runs/52652459519)、[主分支](https://github.com/zhaobin430819-jxc/gozen/actions/runs/52653988502)和[标签](https://github.com/zhaobin430819-jxc/gozen/actions/runs/52655445728)的 CI 均通过。从 GitHub Release 重新下载的四个附件与验收文件逐字节一致。此次发布未执行生产部署。

正式归档 `gozen-v1.1.0.tar.gz` 的 SHA-256 为 `8477e3122061005954e4e61a0cda5eeab7a41fcdeb22557c4deb0910fee04131`。参阅[附件校验文件](https://github.com/zhaobin430819-jxc/gozen/releases/download/v1.1.0/checksums.txt)和[程序清单](https://github.com/zhaobin430819-jxc/gozen/releases/download/v1.1.0/SHA256SUMS)。

| 项目 | 验收结果 |
| --- | --- |
| 源码与命令 | `go mod tidy -diff`、`make lint test-race build build-cli test-standalone test-cli test-tools` 通过。覆盖独立构建、业务路由隔离、热重载、进程组清理和篡改检测 |
| 性能 | 发布分支与 v1.0.0 [同机交替复测](docs/benchmarks.md#v110-发布分支复测)，三个场景的分配次数和字节数一致，未观察到耗时回退。另附[标签 CI 基准记录](https://github.com/zhaobin430819-jxc/gozen/releases/download/v1.1.0/benchmark.txt) |
| 升级与回退 | `make test-upgrade` 通过。以 v0.4.2、v1.0.0-rc.1、v1.0.0 为基线，分别验证旧项目创建中间件和第三端、双端使用原生产配置升级与回退。演练关闭外部依赖 |
| 容器联调 | 部署 Compose 配置校验和 `make verify-release` 通过。验证双端探针、生产文档关闭、优雅停止、Goose 迁移与回退、MySQL 8.4.4 主从故障恢复、Redis 7.4.2、Worker、Cron、OTLP 和两种模型生成方式 |
| 故障清理 | 单独执行 `sh integration/verify.sh --fail-after-start`，返回预期退出码 42，临时容器、网络、卷、镜像和工作目录清理检查通过 |
| 四平台归档 | Linux、macOS 的 amd64 和 arm64 共 16 个程序均通过清单、版本和提交校验。用 Go 1.27.5、标签源码与原构建时间重建，16 个程序逐字节一致 |
| 运行验证 | 四平台的 8 个 BFF 均通过双探针和 Hello 请求，12 项生产配置离线校验通过。验证主机为 macOS arm64，Linux 使用 Docker，amd64 使用兼容环境 |
| 洁净安装 | 从包内 CLI 创建独立预约项目并验证真实 HTTP 请求。另建独立项目生成两种中间件、第三端与三张表的仓储，验证重复创建保护、CRUD、复合主键与事务回滚 |

## v1.0.0

首个稳定版沿用 v1.0.0-rc.1 的运行时、配置和项目骨架。没有新增弃用项或数据库迁移。参阅[兼容性与发行约定](docs/compatibility.md)、[升级指南](UPGRADE.md)及[预约示例](examples/booking/README.md)。

- 从 v0.4.2 与 v1.0.0-rc.1 分别构建基线，验证旧项目新增第三端、双端替换和回退。
- 新增 `make package`。在空目录解包并核对完整平台矩阵，使用包内 CLI 初始化独立项目并验证真实 HTTP 请求。发布分支及 PR 使用目标版本预演，仅标签工作流上传归档。
- RC1 的[标签运行](https://github.com/zhaobin430819-jxc/gozen/actions/runs/52467118947)已通过，下载工件的 ZIP 摘要、16 个程序、三份生产配置及独立项目均已复验。正式版工件须在合并并打标签后独立核对。

## v1.0.0-rc.1

- B12　明确[兼容范围、平台与弃用规则](docs/compatibility.md)。继续通过仓库标签提供源码，CLI 内嵌独立项目骨架。本期没有新增弃用项，不涉及业务数据迁移。见[升级与回退](UPGRADE.md)。
- B13　新增[座位预约示例](examples/booking/README.md)、[双端基准](docs/benchmarks.md)和[升级演练](integration/upgrade.sh)。CI 增加示例、基准和旧版本回归，版本标签工作流在验收通过后归档跨平台程序、校验清单及基准记录。
- 审查修复　统一分发、升级和容器联调的版本及提交校验。OpenAPI 对数值、布尔示例保留 JSON 类型，合并同一 HTTP 状态下的业务和中间件错误。独立预约示例通过真实服务验证文档和接口。

### v1.0.0-rc.1 本地验收

基于 v0.4.2 提交 `628b327` 的工作区，构建标识 `v1.0.0-rc.1 / 628b327-dirty`。环境为 macOS arm64、Apple M5、Go 1.27.5 和 Docker Compose。未打标签，未验证远端 CI 和工件下载，未部署。

| 范围 | 结果与边界 |
| --- | --- |
| 框架及工具 | `make lint test-race test-standalone test-cli test-tools`、`go mod tidy -diff` 通过。双端基准各运行三次 |
| 业务示例 | `make test-example` 通过。自动启动生成的 booking_bff，验证 OpenAPI 数字示例、创建、查询、幂等重复 40900、座位冲突 40901、取消及重新预约。仅使用单进程内存 |
| 升级与回退 | `make test-upgrade` 通过。旧骨架新增 admin_bff 后测试、构建和配置校验成功。关闭外部依赖，使用旧生产配置完成 Web、App 的 v0.4.2 → RC1 → v0.4.2，验证状态、探针、Hello 和停止 |
| 构建矩阵 | 修复后的 `bin/rc1-accepted/dist/v1.0.0-rc.1` 共 16 个程序，压缩后解包复验通过。Linux 容器及 macOS 上运行版本和三份生产配置离线校验，使用测试凭据，amd64 通过兼容环境运行 |
| 隔离联调 | 部署 Compose 配置校验、`make verify-release` 通过，覆盖迁移回退、主从故障、Redis、任务、采集及模型生成。独立故障注入返回预期退出码 42，临时资源清理检查通过 |

## v0.4.2

- 完成 B11 [运行时配置更新](docs/reload.md)。Web、App 和新生成的 BFF 独立轮询，默认关闭。仅允许更新 `log.level`，其他有效字段同时变化时整批拒绝。
- 配置读取或校验失败保留最后生效值，修复后自动恢复。变更记录独立于业务阈值，同类连续失败只记录一次。配置和 includes 只接受普通文件，BFF 显式声明的日志级别必须是字符串。读取超时后丢弃迟到结果，停机无需等待阻塞的读取。见[升级与回退](UPGRADE.md)。

### v0.4.2 本地验收

基于 v0.4.1 提交 `902bebe` 的工作区，macOS arm64、Go 1.27.5。已完成本地 Docker 隔离联调，未执行远端 CI、打标签或部署。

- `make lint test-race test-standalone test-cli test-tools` 通过。[真实进程测试](integration/lifecycle_test.go)验证 Web 调高阈值、拒绝错误配置、恢复 INFO 期间 PID 不变，App 访问日志正常。[竞态测试](internal/app/reload_test.go)覆盖 includes、混合变更拒绝、非法类型、命名管道、读取超时、阻塞时停机和重复错误抑制。访问日志按请求 ID 等待并核对。
- `go mod tidy -diff` 和部署 Compose 配置检查通过。`make verify-release` 覆盖迁移回退、主从故障、Redis 多进程、Worker、追踪与代码生成。独立故障注入按预期返回 42，临时资源清理检查通过。
- `bin/dist/v0.4.2` 下 Linux 和 macOS 的 amd64、arm64 共 16 个产物通过 `verify-dist`。两种 macOS 架构均在本机运行版本及配置检查，amd64 使用兼容环境。
- 修复前的试构建保留在 `bin/v0.4.2`。修复后的 `bin/v0.4.2-accepted` 下四个程序的版本均为 `v0.4.2 / 902bebe-dirty`。三份生产配置离线校验通过，双端使用测试 DSN 和 Redis 密码，未连接生产服务。

## v0.4.1

- B10　增加[可选业务能力](docs/api.md)。会话由业务验证身份后签发，支持更换凭据、注销和要求登录。固定窗口限流按客户端 IP、方法和路由模板计数，超额时返回 429 和 `Retry-After`。
- B10　写请求按 `Idempotency-Key` 原子占用，重复提交返回 409。仅在确认写出 4xx 后按持有者释放，其他结果保留至到期。支持有界内存和命名 Redis，后端故障不会切换驱动。
- B10　增加按环境和端隔离的私有小文件存储，支持大小上限、原子替换、读回和删除。拒绝目录别名与非法对象键。目录句柄由应用统一关闭。
- B10　同步双端配置样例、CLI 骨架、OpenAPI 参数与错误、CORS 请求头和中英文提示。中间件仅装配到业务路由组，默认全部关闭。
- B10　修复审查发现的五个问题。幂等键释放等待错误映射完成，文件存储拒绝环境目录的大小写别名，迟到的 401 不再清除新会话，默认 Cookie 名增加项目摘要，OpenAPI 按路由组实际挂载的中间件声明约束。

旧配置、Hello 默认契约、Worker、Go 依赖和数据库结构不变。框架不提供登录接口或权限模型，幂等不重放响应。内存状态重启后丢失，业务持久化唯一性、文件备份及访问控制由接入方负责。详见[升级与回退](UPGRADE.md)。

### v0.4.1 本地验收

基于 v0.4.0 提交 `7fdf679` 的工作区，构建标识为 `v0.4.1 / 7fdf679-dirty`。环境为 macOS arm64、Go 1.27.5、Redis 7.2.6 和 Docker Compose。amd64 使用兼容环境，未覆盖原生 amd64 主机。此记录不含远端 CI、打标签、发布或线上部署。

| 项目 | 结果 |
| --- | --- |
| 审查回归 | 五个场景均在修复前复现，修复后相关包启用竞态检测连续三轮通过。同前缀公开登录与受保护子组的请求行为和文档一致，迟到的 401 保留新会话，同主机不同项目登录互不覆盖 |
| 业务路由 | [路由与文档](internal/bff/api_test.go)、[会话与异常](internal/pkg/httpkit/guards_test.go)通过。关闭外部依赖时两端 Hello 正常。仅 Web 开启登录要求和限流时依次返回 401、429，双探针正常，App 继续可用 |
| 并发与失败 | 同键 32 次并发仅一次成功。内存和跨实例 Redis 均验证预设 400 后实际写出 500 时同键重试返回 409，实际写出 422 时修正重试返回 200。验证异常保留、过期后旧持有者不能释放新键、容量耗尽时保留有效状态。App 实际进程连续提交返回 200、409、429 |
| Redis | [多实例竞态联调](integration/api_test.go)独立运行三轮通过，覆盖会话签发和跨实例注销、限额共享、原子占用、端与环境隔离。另用实际 App 进程验证可选 Redis 离线返回 503，恢复后无需重启即可成功并拦截重复请求 |
| 本地文件 | [隔离与并发](internal/infra/storage/local_test.go)、[生命周期](internal/bootstrap/storage_test.go)通过。双向验证 `Prod` 与 `prod` 不会共用目录，覆盖目录链接拒绝、超限与取消、并发替换、失败清理、关闭与重启读回 |
| 框架与骨架 | `make lint test-race test-standalone test-cli test-tools`、`go mod tidy -diff` 通过。新版 CLI 为 v0.4.0 和 v0.4.1 生成的项目新增第三端，构建与配置校验通过。两个不同模块路径的新项目未配置命名空间时也生成不同的默认 Cookie 名 |
| 构建矩阵 | 修复后本机产物位于 `bin/v0.4.1-accepted`。Linux、macOS 的 amd64 和 arm64 共 16 个产物位于 `bin/dist/v0.4.1-accepted`，清单、四个程序的版本和三份生产配置校验通过。原目录 `bin/v0.4.1` 和 `bin/dist/v0.4.1` 保留修复前的试构建 |
| 隔离交付 | `make verify-release` 通过，覆盖镜像启动、双探针、迁移回退、MySQL 主从、缓存、后台任务和模型生成。另行注入故障，退出码为 42，临时资源清理通过 |
| 升级与回退 | 关闭外部依赖，使用生产配置，Web 和 App 分别完成 v0.4.0 → v0.4.1 → v0.4.0，状态、双探针、Hello 和正常停止检查通过 |

## v0.4.0

- B09　增加独立的 [Worker 和 Cron](docs/worker.md)。`worker serve` 消费任务，`worker cron` 按 UTC 定时投递，无需启动任一 BFF。支持手动投递、状态查询、取消和离线配置校验。
- B09　增加单节点 Redis 队列。按任务 ID 去重，支持并发上限、失败重试、执行超时、租约续期、崩溃接管和停机排空。终态默认保留 24 小时。
- B09　接入 Hello 处理器、独立项目骨架、Make、跨平台构建和 Docker 镜像。生产计划默认留空，Web 和 App 不会自动启动后台进程。
- B09　修复审查发现的七个问题。清理终态残留索引，修复投递时的部分写入。领取先预留，执行前复核租约并计数。排空期间的提交错误传给调用方。CLI 投递失败时保留生成的任务 ID，Cron 拒绝空列表项和非法通配符范围。

原有 BFF 的接口、配置和数据库结构保持不变。新增 Go 依赖 `github.com/robfig/cron/v3 v3.0.1`。任务可能重复执行，业务处理器应保证幂等。调度器停机期间错过的触发时刻不会自动补投。详见[升级与回退](UPGRADE.md)。

### v0.4.0 本地验收

基于 v0.3.1 工作区，构建标识为 `v0.4.0 / 49194a3-dirty`。在 macOS arm64、Go 1.27.5 和 Docker Compose 环境执行。amd64 使用兼容环境，未覆盖原生 amd64 主机。远端 CI、打标签和线上部署不在本次本地验证范围内。

| 项目 | 结果 |
| --- | --- |
| 独立进程 | 两个 Cron 进程同时运行时同一计划时刻只创建一个任务。停止调度器后启动消费者，积压任务执行一次并成功。全程无需 Web 或 App |
| 队列与停机 | 14 项 Worker 相关竞态测试连续 3 轮通过。覆盖并发重复投递、两个消费者争抢、到期接管、旧租约提交、取消边界、失败重试、并发上限、正常排空及超时退出 |
| 部分写入 | 隔离 Redis 分别撤销临时用户的 ZADD、HSET、ZREM 权限。投递失败未留下孤立任务，恢复权限后重投成功。取消时索引清理失败，恢复后任务仍为 canceled，执行次数为 0 |
| 租约与故障 | 实际等待 3 秒租约过期，阻塞的旧消费者恢复后未再次调用处理器。丢失领取回执且 maxAttempts 为 1 时仍执行成功一次。丢失开始确认响应未重复计数。停机期间注入提交失败，Serve 返回含任务 ID 的错误 |
| CLI 与计划 | 模拟 Redis 已写入但投递响应丢失，从错误提示取回 UUID，重投后队列仅有一条记录。4 个非法 Cron 表达式均未通过离线校验，合法列表、步长、命名范围与固定间隔通过 |
| 命令行 | 复核 Hello 命令、命名空间隔离及空计划拒绝启动。无效语言在第 3 次尝试后失败。缩短保留时间后，终态过期的 ID 可复用，待领取的任务仍保留 |
| 框架与生成项目 | `make lint test-race test-standalone build build-cli test-cli test-tools`、`make test-worker` 和 `go mod tidy -diff` 通过。新项目可构建并校验 Worker。用新版 CLI 为 v0.3.1 生成的旧项目构建及校验 Linux amd64 双端程序通过 |
| 构建矩阵 | 修复后本机程序位于 `bin/v0.4.0-accepted`。Web、App、worker 和 gozen 共 16 个跨平台产物位于 `bin/dist/v0.4.0-accepted`。Linux 和 macOS 的 amd64、arm64 版本命令、清单校验、文件格式和三份生产配置校验通过 |
| 隔离交付 | 临时副本执行 `make verify-release`，29 项顶层测试全部通过，覆盖镜像内 Worker 配置、独立进程、双端探针、迁移回退、MySQL 主从、缓存故障恢复及模型生成。故障注入返回预期退出码 42，临时资源回收通过 |
| 升级与回退 | 关闭外部依赖，沿用生产配置，Web、App 分别完成 v0.3.1 → v0.4.0 → v0.3.1，状态、双探针与正常停止检查通过 |

Docker 在线构建在 `go mod download` 长时间无进展，已中止。上述隔离交付使用首次构建解析出的相同基础镜像摘要，并在临时副本中通过本地 Go 模块代理和 `go.sum` 完成依赖校验。仓库的 Dockerfile 保持原样，未验证全新环境的在线下载。

## v0.3.1

- B08　新增 [`gozen dev`](docs/cli.md#开发热重载)。保存源码或配置后自动重编译，编译及配置校验失败时保留原服务。通过校验后先回收旧进程，再启动新程序。
- B08　新增 [`gozen build` 和 `gozen verify`](docs/cli.md#跨平台构建与校验)。支持 Linux、macOS 的 amd64 和 arm64，批量注入版本信息，生成并复核 SHA256SUMS。构建先写临时目录，保留已有输出。
- B08　框架和新项目增加 `make dev`、`make dist`、`make verify-dist`。CI 增加 `make test-tools` 与完整构建矩阵校验。v0.3.0 生成的业务项目可直接使用新版 CLI。
- B08　审查后补齐终端挂断与服务进程组清理、文件链接监听、并行构建顺序、集成测试环境隔离及产物执行权限检查。

原有业务接口、配置、数据库及 Go 依赖保持不变。开发热重载切换时可能短暂中断，启动失败不会自动恢复上一进程。跨平台构建关闭 cgo。详见[升级与回退](UPGRADE.md)。

### v0.3.1 本地验收

基于 v0.3.0 的工作区，构建标识为 `v0.3.1 / 37fc411-dirty`。在 macOS arm64、Go 1.27.5 和 Docker Compose 环境执行。amd64 程序通过本机与容器的兼容环境运行，未覆盖原生 amd64 主机。远端 CI、打标签、发布和线上部署不在本次本地验证范围内。

| 项目 | 结果 |
| --- | --- |
| 热重载 | 新项目 Admin 的编译和配置错误均可见，旧 PID 与 HTTP 响应保持不变。修复后响应更新，确认旧进程组消失。Ctrl+C 和 SIGHUP 退出后，主进程、同组辅助进程、端口、PID 文件和临时程序清理通过 |
| 进程与监听 | macOS 和 Linux 容器验证了主进程提前退出、派生进程忽略 SIGTERM、超时强制回收、编译中连续保存、同时间戳写入、链接目标修改与改指、断开与恢复。测试覆盖两种 Linux 架构，容器使用 `--init` |
| 测试隔离 | 模拟外部 PID 路径、配置文件、MySQL 开关和启动管道覆盖。测试服务正常启动，外部 PID 文件内容未变 |
| 构建顺序 | 框架和生成项目执行 `make -j2 dist verify-dist` 通过，单独执行 `make verify-dist` 保留已有目录 |
| 构建矩阵 | Web、App、gozen 共 12 个产物，`gozen verify`、`shasum -a 256 -c SHA256SUMS` 与文件格式检查通过。在 macOS 本机及 Linux 隔离容器运行两种架构的版本命令、清单校验和双端生产配置校验，关闭外部依赖 |
| 产物保护 | 已有目录拒绝覆盖，编译失败未保留半成品。权限改为 0644 时明确报告缺少执行权限，恢复为 0755 后通过。同时更改平台目录与清单、篡改清单路径、追加二进制内容、删除产物及替换为符号链接均校验失败 |
| 兼容与回归 | `make lint test-race test-standalone build build-cli test-cli test-tools`、`go test -race -tags=tooling ./integration` 和 `go mod tidy -diff` 通过。v0.3.0 生成的独立项目使用新 CLI 单独构建 Web 的两个目标并校验通过 |
| 隔离交付 | 临时源码副本运行 `make verify-release`，12 项顶层测试全部通过，覆盖双端镜像、迁移回退、MySQL 主从、双进程 Redis 和模型生成。模拟故障返回预期退出码 42，临时资源回收通过 |
| 升级与回退 | 使用修复后构建的双端程序，关闭外部依赖并沿用原生产配置，完成 Web、App 的 v0.3.0 → v0.3.1 → v0.3.0 演练，各次状态、双探针和停止检查通过 |

## v0.3.0

- B07　新增独立 [GoZen CLI](docs/cli.md)。`init` 在空目录生成完整的 Go 项目，`module` 生成带内存仓储和测试的共享模块，`bff` 创建可独立启动的业务端并接入指定模块。
- B07　新增端名校验、按端分配的配置和监听地址，`make build` 自动构建全部 `cmd/*_bff`。新增 `make build-cli` 和 `make test-cli`，CI 包含空目录项目验收。
- B07　审查后改用显式骨架与模板清单，生成操作按项目目录加锁，补齐模型生成参数和 Go 导入路径校验。配置生成测试隔离本机的端级环境变量。
- B12　采用独立项目骨架。CLI 内嵌源码并重写模块路径，生成结果不需要安装 GoZen 框架模块。已有项目由维护者审阅并合并后续变更。公共 SDK、发行渠道和长期兼容策略继续跟踪。

原有 Web、App 的接口、配置、生产默认值及数据库结构保持不变。生成的新项目默认关闭 MySQL 和 Redis，仅开发环境开启文档。详见[升级与回退](UPGRADE.md)。

### v0.3.0 本地验收

打标签前基于 v0.2.2 工作区，在 macOS arm64、Go 1.27.5 和 Docker Compose 环境验证，构建标识为 `v0.3.0 / b7539b6-dirty`。CLI 另通过 Linux amd64 交叉编译，进程并发测试在 macOS 本地文件系统执行。本地记录不包含远端 CI 或线上部署。

| 项目 | 结果 |
| --- | --- |
| 项目生成 | 在空目录创建 `example.com/shop/v2`，生成 order 模块、Admin 与 Ops。关闭 Go 工作区后，依赖清单检查、静态检查、构建和项目测试通过 |
| 独立构建 | 使用最终版 CLI 和本机依赖缓存，设置 `GOPROXY=off GOWORK=off`，另行生成 `example.org/checkout/v2`。四端构建、项目测试、版本注入及开发配置校验通过 |
| 运行验证 | 四端同时运行，核对状态、双探针、路由隔离和正常停止。Admin 详情返回 200、400 和 404，Swagger 页面、静态资源和 OpenAPI 路径通过检查，Ops 生产文档关闭 |
| 文件隔离 | 在临时源码副本加入忽略的 Go 文件与额外模板，编译生成器后核对二进制和新项目，均未带入标记内容。写入冲突保留原文件并清理本次新增内容 |
| 并发分配 | 20 轮跨进程演练全部通过。每轮并发新增 6 个自动分配端，另 2 个争用同一端口时恰有 1 个成功。含原有双端共 9 个端、36 个环境地址，无重复 |
| 模型生成 | 默认及显式 Make 参数检查通过。仅在 Admin 的 test 配置启用 orders 命名数据源，连接隔离 MySQL 生成 orders 表模型，模型与查询包编译通过 |
| 异常输入与环境 | 拒绝独立的 `vendor` 路径段及 `aux`、`con`、`nul` 等名称，保留合法的 `vendor-tools` 和 `auxiliary`。模拟端口、环境、MySQL 和文档开关覆盖，命令、配置、生成器竞态回归连续 3 轮通过 |
| 原仓库回归 | `make lint test-race test-standalone build build-cli test-cli`、`go mod tidy -diff`、三个产物版本检查及两端生产配置校验通过 |
| 隔离交付 | 干净源码副本执行 `make verify-release` 通过，12 项顶层测试全部通过，覆盖双端镜像、迁移回退、MySQL 主从、双进程 Redis 和模型生成。故障退出检查返回预期退出码 42，资源清理通过 |
| 升级与回退 | 关闭外部依赖，使用原生产配置执行 Web、App 的 v0.2.2 → v0.3.0 → v0.2.2 演练，各次状态、双探针和停止检查通过 |

## v0.2.2

- B04　隔离联调新增独立的只读 MySQL 从库。故障注入前核对容器归属、角色和连接端口，并预先登记独立的恢复操作。路由策略保持不变，复制延迟由运维监测。
- B05　Redis 重新订阅时清空本地副本，无需等待其他分片的网络请求。多级缓存丢弃失效或重连前的慢回源结果。内存和 Redis 使用原子条件写入，避免覆盖并发写入的新值。新增失效通知发布错误和成功重连计数。
- B06　新增真实回环 HTTP 边界测试，覆盖慢响应、未知长度超限、上传中断、部分下载和连接复用。CI 使用独立基线核对 Web、App 的 Gin 路由与 OpenAPI 契约，覆盖嵌套字段的字符串长度、数值范围和数组长度上下限。

本版不变更业务接口、生产配置、数据库结构或 Go 模块依赖。详见[升级指南](UPGRADE.md)。

### v0.2.2 本地验收

打标签前在 macOS arm64、Go 1.27.5、Docker Compose v5.0.2 环境验证，构建标识为 `v0.2.2 / 2fadfb3-dirty`，基于 v0.2.1 工作区。验证范围不含远端 GitHub Actions 和线上部署。

| 项目 | 结果 |
| --- | --- |
| 本地回归 | `make lint test-race test-standalone build` 和两端生产配置校验通过。回环 HTTP 测试连续通过 5 次 |
| 主从路由 | MySQL 8.4.4 两个节点使用 GTID 复制。暂停应用日志时普通读返回旧值，强读与事务读命中主库。最后一轮摘除回主约 50 毫秒，恢复从库读约 203 毫秒。目标校验通过，子测试提前退出后从库读到新写入的版本 5 |
| 缓存与指标 | 缓存、Redis 和指标测试连续通过 10 轮竞态检查。Redis 7.4.2 双进程验证更新、删除、频道隔离、断线重连、未发通知的并发写入及慢回源。发布失败时另一进程的旧值到期后回源，进程退出后订阅数归零 |
| 接口契约 | 两端契约及显式零边界、嵌套数组和小数范围测试通过。用临时 Go overlay 单独增加姓名最小长度 `min=2`，契约检查按预期失败。再同时修改路径参数、最小长度及 404 业务码，三处偏差均被检测 |
| 隔离交付 | 干净源码副本执行 `make verify-release` 通过，覆盖双端镜像、Goose 迁移与回退、真实依赖、Alloy 和模型生成。故障注入清理检查通过，退出码 42 |
| 升级与回退 | 关闭外部依赖，使用 v0.2.1 生产配置分别启动两端旧版、新版及回退后的旧版。各次 status、双探针和正常停止均通过 |

主从测试使用 200 毫秒探测间隔、1 秒探测超时和 25 毫秒轮询。测量包含容器控制命令耗时，仅反映本机演练。测试通过离线模式断开普通连接，未覆盖主库宕机或主从角色切换。

## v0.2.1

- B01　统一完整配置与进程管理命令的停机预算。默认等待由 17 秒增至 21 秒，显式时限过短时提示所需最小值。
- B02　新增 `bootstrap.Bind[T]`。可选扩展离线时返回 `ErrUnavailable`，恢复后同一调用方可继续使用。关闭前等待已进入的调用结束，原有 `Lookup` 行为不变。
- B03　两端生产配置共用 `configs/shared/runtime.prod.yaml`。隔离验证覆盖镜像启动与停止、探针、文档关闭、Goose 迁移与回退。CI 增加故障退出清理检查。

升级和回退见 [UPGRADE](UPGRADE.md)。本版不变更业务接口、数据库结构或 Go 模块依赖。

### v0.2.1 本地验收

打标签前在 macOS arm64、Go 1.27.5、Docker Compose v5.0.2 环境验证，构建标识为 `v0.2.1 / 58daa5e-dirty`，基于 v0.2.0 工作区。验证范围不含远端 GitHub Actions 和线上部署。

| 项目 | 结果 |
| --- | --- |
| 静态检查与进程测试 | `make lint test-race test-standalone` 通过。覆盖停机预算、慢探测及慢关闭、同一消费者恢复、关闭与重试并发，以及无凭据 status 和 stop |
| 升级与回退 | 关闭外部依赖，Web、App 分别用旧版生产配置启动 v0.2.0 和 v0.2.1，切换到新版配置，再恢复旧版二进制和配置。每一步均验证 status、两个健康探针和正常停止 |
| 镜像与依赖联调 | 用干净源码副本执行 `make verify-release` 通过。两端探针返回 200，文档端点返回 404，容器退出码为 0。MySQL 8.4.4、Redis 7.4.2、Alloy v1.22.0 联调和模型编译通过 |
| 数据回退 | Goose v3.27.0 应用示例迁移和临时迁移后由版本 2 回退至 1。核对临时表已删除，示例表与仓储测试正常 |
| 清理 | 正常结束和 `--fail-after-start` 故障退出均通过清理检查。故障演练保留预期退出码 42 |

## v0.2.0

- Go Module 使用 `gozen.com/framework`。组件按 Provider 分文件管理，支持状态查询、自定义可选组件、启动重试和健康检查间隔配置。
- MySQL 支持按实例引用从库、健康轮询、主库回退和强制主库读取。
- HTTP 客户端支持命名实例、BaseURL、查询参数、表单、多文件上传、流式读取、下载及拦截器。
- 缓存支持命名空间、批量操作、剩余有效期、对象序列化、过期时间偏移、命中率和 Redis 失效通知。
- 新增 `make verify-release` 隔离联调。

- 内置组件与扩展统一启动、健康检查、逆序回收和失败回滚。新增 Provider 依赖声明。
- 主配置和自定义文件支持环境变量占位符。MySQL 支持结构化连接参数，兼容完整 DSN。
- MySQL 和 Redis 可按实例配置 required。可选实例离线时仍能启动，恢复后继续使用原连接池。
- 新增配置优先级、组件依赖、离线启动和恢复测试。

详见[升级指南](UPGRADE.md)。

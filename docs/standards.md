# GoZen 开发规范

[开发手册](development.md) · [待完善清单](backlog.md) · [版本路线图](roadmap.md)

适用于 `v0.2.0` 之后的业务模块、BFF 和框架扩展。以下把项目约定、现有接口行为和建议的评审流程分开列出。新增能力的方案以路线图为准。

## 项目约定与目录边界

按 [AGENTS.md](../AGENTS.md)，所有手写注释使用中文，包括 Go 源码、测试、配置和脚本。标识符、专有名词及 `//go:build`、`// indirect` 等工具标记保留原样。提交前使用 gofmt。

| 位置 | 放在这里 | 应移到其他层的内容 |
| --- | --- | --- |
| `cmd/<端>`、`internal/app` | 命令入口、端工厂、应用生命周期 | 每个接口的构造代码放入对应模块路由 |
| `internal/bff/<端>/router` | 显式组装、业务组、接口元数据 | 业务决策放模块服务 |
| `internal/bff/<端>/handler` | 绑定、校验、上下文传递、写响应 | SQL、缓存操作放适配器 |
| `internal/bff/<端>/service` | 多模块调用、端视图和错误映射 | 跨端业务规则放共享模块 |
| `internal/module/<模块>` | 领域模型、用例、仓储契约、实现及构造函数 | Gin、HTTP 状态码留在 BFF。数据库驱动仅用于具体适配器 |
| `internal/bootstrap`、`internal/infra` | 前者负责组装和管理，后者实现连接池、协议与通用能力 | 业务开关和业务数据模型留在模块 |
| `internal/config`、`internal/pkg` | 配置块、可复用的通用包 | 端专有 DTO 和只供单个业务使用的工具留在原目录 |

**依赖规则**　手动构造并注入。由调用方定义小接口。模块服务只接收完成用例所需的依赖，避免传入整个 Config、Resources、Gin Context 或全局连接池。应用实例持有可变资源。跨端复用模块服务，两套 BFF 允许独立演进请求和返回字段。

**命名规则**　沿用仓库的 `web_bff`、`app_bff`。新模块使用简短小写包名，同一模块在端内对应 `router/order.go`、`handler/order.go` 等文件。组装入口沿用 `New`、`NewOrder`、`RegisterOrder`。新增功能优先按职责拆分，避免建立新的公共杂项文件。

## HTTP 接口契约

1. 在业务前缀下注册路由。Query、Form 使用 `form`，Path 使用 `uri`，JSON 请求及响应使用 `json`。通过 `validate` 表达校验规则，`example` 提供不含真实用户信息的样例。
2. 使用注入的 Validator 对应方法绑定。失败时调用 `Writer.InvalidParams` 并立即返回。通过 `c.Request.Context()` 传递取消、时限、请求 ID 和追踪信息。
3. 使用 `h.Docs.Handle` 登记方法、路径、参数来源、响应 DTO、分组和可能的错误。自定义校验需补文档说明。测试 docs 开关两种状态。
4. 成功调用 `Writer.Success`，错误调用 `Writer.Fail`。统一响应为 `code/msg/data/timestamp`，时间戳是 Unix 毫秒。列表使用 `pagination.Query` 校验后 Normalize、Offset，默认第 1 页、每页 20 条，最大 100 条，`pagination.New` 将空列表写成 `[]`。
5. 共享业务错误由模块定义，使用 `errors.Is/As` 识别。BFF 负责映射为唯一的正数业务码和 4xx 状态，并提供中英文提示。参考 [Hello 40401](../internal/bff/helloerror/error.go)。客户端按 `Accept-Language` 获取错误提示，业务中的 lang 字段独立生效。

| 状态 | 业务码 | 含义 |
| --- | --- | --- |
| 200 | 0 | 成功 |
| 400 | 40000 | 参数错误，按对外字段名称查看 data.fields，解析错误使用下划线 |
| 404 / 405 | 40400 / 40500 | 路由缺失或方法不支持 |
| 413 | 41300 | 请求体超过限制 |
| 500 | 50000 | 内部错误，对外使用通用提示 |
| 503 / 504 | 50300 / 50400 | 暂不可用或处理超时 |

以 [errcode](../internal/pkg/errcode/error.go) 与 [Writer](../internal/pkg/response/response.go) 为准。保留原始错误链，在错误发生处使用 `%w` 或 `errcode.Wrap`。堆栈用于内部定位。禁止向客户端返回驱动错误、SQL、令牌和堆栈。

## 配置与组件

- 每个框架配置块独立维护结构体、默认值及校验。在 [Config](../internal/config/config.go) 汇总，更新两个 local.example.yaml、环境变量示例和验证测试。新增业务配置优先使用独立文件及 `LoadFile`，在组装阶段读取一次。
- YAML 字段沿用 lowerCamelCase。实例名匹配 `^[a-z][a-z0-9_]*$`。同类实例统一采用扁平或命名写法。非默认实例使用独立默认值。避免给主库和从库使用相同连接信息。
- MySQL DSN 和 MySQL、Redis 密码通过环境变量注入。模板只放单个变量引用，禁止默认明文密码。自定义配置的敏感字段由扩展自行校验和脱敏。日志、测试快照及故障信息也要排除敏感值。
- 内置资源在 [providers](../internal/bootstrap/providers/) 分文件实现，生命周期核心不写业务类型分支。自定义组件实现 Name、Start、Health、Close。Provider 声明名称、依赖和可选性，工厂返回名称须一致。
- 必需组件启动失败触发回滚，未完成的 Start 自行清理。可选扩展应能重复启动，永久错误可由 RejectStartError 标记。Health 应轻量、可取消，允许并发探测。Close 停止后台任务并遵守共享时限。组件不自行关闭借用的连接池。
- `enabled` 决定是否创建，`required` 决定连接故障是否影响就绪。`DependsOn` 表示顺序。使用可选组件的模块要明确离线时返回错误、回源或停用哪些功能。不要将可选资源作为唯一的数据持久化路径。

## 数据、缓存与外部调用

| 场景 | 实现与评审要点 |
| --- | --- |
| 事务 | 在用例边界注入事务接口。回调内传递 txCtx，各仓储使用同一实例的 Session(txCtx)，错误向上返回。跨库、Redis 和 HTTP 操作不受单库事务回滚保护 |
| 查询 | 使用参数化查询。按调用上下文和 QueryTimeout 派生时限并调用 cancel。写后立即读或其他要求主库的操作用 Primary。原生 SQL 需单独检查路由 |
| 迁移与生成 | 新迁移放 migrations，保留已应用的版本。先核对目标库和回滚方案。生成模型限定实例和表，检查差异并编译，手写逻辑放在生成目录外 |
| 缓存 | 约定项目、环境、业务、标识及序列化版本。区分 ErrMiss 与连接故障。为数据设置 TTL，避免将缓存作为权限或余额的唯一判断依据 |
| 出站 HTTP | 按服务选择命名客户端。在并发请求开始前配置拦截器。设置总时限与响应上限。GET、HEAD 才使用现有自动重试。下载失败需由调用方处置部分文件 |
| 后台任务 | 明确启动者、取消来源、错误上报和退出等待机制。请求处理使用请求上下文，长期任务使用独立生命周期。避免在每个 BFF 重复启动全局任务 |

## 暴露范围与可观测性

- 默认没有业务认证。所有受保护接口显式接入 `Application.API` 或模块路由组，并在用例层检查资源访问权限。CORS 仅处理跨域行为。
- `/healthz`、`/readyz` 和文档路由位于业务组外。生产环境关闭文档或另行控制访问。指标使用独立的内部监听地址。
- 使用上下文日志方法。排查时关联 service、env、version、request_id 和 trace_id。不要记录完整请求体、密码、凭据、原始连接串。避免在路径中携带机密。指标标签使用路由模板，避免使用用户 ID 或订单号。

## 建议的变更验收清单

- [ ] 已说明影响哪些 BFF、模块、接口、配置项和依赖开关。
- [ ] 服务单测可使用替身，覆盖业务成功、未命中、依赖错误和上下文取消。
- [ ] 接口测试核对 HTTP 状态、业务码、字段、语言、两端隔离以及 OpenAPI 元数据。参见 [hello_test.go](../internal/bff/hello_test.go)。
- [ ] 组件测试覆盖禁用、必需、可选、离线、恢复、重复注册、失败回滚和关闭顺序中受影响的路径。
- [ ] 运行 `make lint test-race test-standalone`。改动外部集成时补充隔离联调，记录验证环境与未覆盖的场景。
- [ ] 变更配置、数据结构或兼容性时同步模板、[变更记录](../CHANGELOG.md)与[升级指南](../UPGRADE.md)，给出回退步骤。检查 Git 差异，排除个人配置、运行文件、临时生成物和凭据。

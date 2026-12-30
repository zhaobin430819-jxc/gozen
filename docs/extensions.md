# GoZen 扩展能力

## 开发环境快速体验

项目根目录执行以下命令。开发配置启用了 OpenAPI，未指定 `docs.enabled` 时默认关闭。查看 [Swagger UI](http://127.0.0.1:8180/docs)，或将 [OpenAPI 3.0.3 文档](http://127.0.0.1:8180/openapi.json) 导入 Apifox。App 使用端口 18081。文档和静态资源由本地服务提供，无需 CDN。

```sh
WEB_BFF_MYSQL_ENABLED=false WEB_BFF_REDIS_ENABLED=false go run ./cmd/web_bff serve --env dev
```

业务路由通过 [Document.Handle](../internal/pkg/openapi/document.go) 同时注册处理器与接口元数据。参考 [Web 路由](../internal/bff/web_bff/router/hello.go) 和 [App 路由](../internal/bff/app_bff/router/hello.go)。支持 Path、Query、JSON、Form、响应 DTO、分组及显式错误列表。按 uri、form、json 标签取字段名，读取 example、required、min、max、oneof。整数、浮点数和布尔字段的 example 输出为对应 JSON 类型，无法解析或越界的数值示例会被省略。业务错误与中间件共用 HTTP 状态时，文档合并两者的说明。自定义规则及错误描述需要手动补充。直接调用 Gin 注册的路由不进入文档。文档路由在业务中间件之外，生产环境默认关闭。

## 自定义文件与配置优先级

主配置和自定义文件均支持顶层 includes。每个相对路径以声明它的 YAML 文件为基准，同级文件从左到右覆盖，当前文件优先。合并对象时保留未覆盖的字段，列表整体替换。禁止循环包含，嵌套上限 32 层。主配置的运行目录始终相对入口文件解析。部署时记得打包被引用的文件。

```yaml
includes:
  - ../common/server.yaml
  - ../common/cache.yaml
server:
  requestTimeout: 8s
```

独立业务配置由模块在组装时显式加载，路径相对进程工作目录或使用绝对路径。目标需为结构体指针。可选的 Validate() error 在解码后执行，未知字段会报错。配置优先级为已绑定的环境变量、当前文件、包含文件、默认值。需要环境变量覆盖的键要在 Defaults 声明。

```go
var sms struct {
    Endpoint string
    Timeout time.Duration
}
err := config.LoadFile("configs/custom/sms.yaml", &sms, config.FileOptions{
    Defaults: map[string]any{"timeout": "3s", "endpoint": ""},
    EnvPrefix: "SMS",
})
if err != nil {
    return err
}
```

## 配置占位符

主配置和 LoadFile 都在合并 includes 后展开字符串值，支持列表。直接绑定的非空环境变量优先。展开只执行一次，变量值中的 YAML 符号按普通文本处理。includes 路径使用静态文件名。

| 写法 | 变量未设置或为空时 |
| --- | --- |
| `${VAR}` | 空字符串 |
| `${VAR:-default}` | 使用 default |
| `${VAR:?message}` | 加载失败并显示变量名和 message |

密码与 DSN 字段只接受单个变量引用，禁止明文、拼接和默认值。提示信息应避免包含敏感内容。stop 和 status 只展开运行时配置及 server.shutdownTimeout。

## 命名实例与缓存

原有扁平配置保持有效。一个组件使用命名格式后，所有实例都需放在名字下，省略 default 表示不启动默认实例。不要与同一组件的扁平字段混用。实例名使用小写字母开头，后续可用数字和下划线。各实例使用自己的默认值。

```yaml
mysql:
  default:
    enabled: false
  orders:
    enabled: true
    required: true
    host: "127.0.0.1"
    port: "${ORDERS_PORT:-3306}"
    username: orders
    password: "${ORDERS_PASSWORD:?请设置订单库密码}"
    database: orders
    charset: utf8mb4
    parseTime: true
    loc: Local
    maxOpen: 20
redis:
  default:
    enabled: false
  session:
    enabled: true
    addr: 127.0.0.1:6379
    db: 1
cache:
  driver: multi
  instance: session
  ttl: 5m
  maxEntries: 10000
```

默认实例继续使用 WEB_BFF_MYSQL_DSN、WEB_BFF_REDIS_PASSWORD。上例对应 WEB_BFF_MYSQL_ORDERS_DSN、WEB_BFF_MYSQL_ORDERS_MAX_OPEN、WEB_BFF_REDIS_SESSION_PASSWORD 和 WEB_BFF_REDIS_SESSION_ADDR。App 将前缀换为 APP_BFF。凭据只从环境读取。非空完整 DSN 优先于结构化连接参数。没有 DSN 时必须填写 username 和 database。上例中 WEB_BFF_MYSQL_ORDERS_PASSWORD 优先于 ORDERS_PASSWORD。

| 实例配置 | 启动与就绪检查 |
| --- | --- |
| enabled 为 false | 不创建连接池 |
| enabled 为 true，required 为 true（默认） | 建连失败终止启动，运行时探测失败返回 503，恢复后重新就绪 |
| enabled 为 true，required 为 false | 创建连接池后立即在后台探测，默认每 5 秒重试，单次探测超时 2 秒，不参与就绪检查 |

配置错误仍会阻止启动。可选连接池保持同一实例，后台探测仅在状态变化时记录日志。获取连接池成功只表示已注册，调用方仍需处理读写失败。auto 只在未配置或未启用目标 Redis 时选择内存。已选定 Redis 后，连接失败会传回调用方，避免故障期间切换缓存造成数据不一致。

组装时调用 `deps.Resources.MySQL("orders")` 或 `deps.Resources.Redis("session")`，省略名称等同 default，检查返回的 bool。业务只接收所需接口。事务上下文限同一数据库实例使用。

缓存由 `deps.Resources.Cache` 提供。Get、Set、Delete 使用字节切片，未命中返回 cache.ErrMiss。Set 的 ttl 小于或等于零时采用默认 TTL。GetOrLoad 只在未命中时回源，进程内同键并发共享第一位调用者的加载结果和上下文，加载失败不缓存。

| driver | 行为 |
| --- | --- |
| auto | 默认值。启动时选定的 Redis 实例存在则使用它，否则使用内存 |
| memory | 有容量限制的进程内 LRU，独立于 Redis |
| redis | 要求指定实例已启用，后端错误直接返回 |
| multi | 本地内存加 Redis，回填不超过 Redis 剩余有效期 |

### 缓存操作与失效通知

```yaml
cache:
  driver: multi
  instance: session
  namespace: gozen:dev
  invalidationChannel: gozen:dev:invalidate
  ttl: 5m
  jitter: 15s
```

`namespace` 非空时给键添加前缀和冒号。jitter 默认关闭，启用后从有效期中随机减去小于设定值的时长，结果保持为正。Set 与 Get 通过 JSON 处理泛型对象。

```go
store := deps.Resources.Cache
if err := cache.Set(ctx, store, "user:42", user, time.Minute); err != nil {
    return err
}
value, err := cache.Get[User](ctx, store, "user:42")
```

- Remaining 返回剩余时长，Redis 永久键返回 -1，缺失返回 cache.ErrMiss。Exists 返回存在标记及后端错误。
- GetMany 只返回命中项。DeleteMany 可删除多个键。Redis 单层使用 MGET 和 DEL，内存及多级缓存逐键处理。
- Stats 提供 Hits、Misses 和 HitRate()，指标端点提供 cache_hits_total、cache_misses_total 和 cache_hit_ratio。后端错误不计入命中率。
- multi 配置相同频道与命名空间后，Set、Delete 通过 Redis Pub/Sub 通知其他进程删除本地副本。订阅重连时清空本地副本。频道留空时仅在本进程更新。直接修改 Redis 不会发通知。通知可能丢失，发布失败时远端写入可能已经成功。强一致读取请绕开本地缓存。

断线期间其他进程可能读到旧值，最长可持续到该副本的 TTL 到期。重新订阅成功时，框架清空本地副本并更新订阅代次，无需等待在途的 Redis 请求。重连前发起的读写即使稍后返回，也无法用旧代次的数据回填本地。给缓存设置有限 TTL 和合理的 Redis 超时。不要根据发布错误直接重做业务写入。

多级缓存执行 `GetOrLoad` 时，业务回源期间允许同键写入和删除。如果期间同键被修改、收到失效通知或发生重连，框架会丢弃旧的加载结果并重新读取，键不存在时返回 `cache.ErrMiss`。内存和 Redis 后端使用原子条件写入 `SetIfAbsent`，避免覆盖其他调用方已写入的值。未实现该方法的自定义多级缓存远端只能在写前复查，无法保证跨进程并发写入的原子性。

启用多级缓存失效频道及指标端点后，可观察以下进程级计数。

| 指标 | 含义 |
| --- | --- |
| `cache_invalidation_publish_errors_total` | 写入、删除或回源填充成功后，向 Redis 发布失效消息报错的次数。发布成功但没有订阅者不计入 |
| `cache_invalidation_reconnects_total` | 首次成功订阅后再次收到订阅确认并完成清空的次数。首次订阅和失败尝试不计入 |

## MySQL 读写分离

每个命名实例都可用 replicas 引用已启用的从库。留空时继续使用单库。以下三条连接分别由 WEB_BFF_MYSQL_DSN、WEB_BFF_MYSQL_EAST_DSN、WEB_BFF_MYSQL_WEST_DSN 提供。

```yaml
mysql:
  default:
    replicas: [east, west]
  east:
    enabled: true
    required: false
  west:
    enabled: true
    required: false
```

框架复用各实例的连接池，通过 GORM dbresolver 路由。普通查询在最近一次探测健康的从库之间轮询，无可用从库时回主库。执行中失败的 SQL 不自动重放。required 为 true 的从库故障仍影响就绪检查。写操作和 WithinTransaction 事务绑定主库。写后立即读取、复杂原生 SQL 和需要强制主库的读取使用 `db.Primary(ctx)`。原生 SQL 的分类遵循 dbresolver 规则。数据库复制需要在 MySQL 侧配置，框架只负责路由。

**复制延迟由运维监测。** 健康检查只判断连接是否可用。从库暂停应用日志时仍可通过 Ping，普通查询可能返回旧版本。监控应覆盖复制线程状态、延迟和应用错误。复制异常时按业务要求切换到强制主库读取。框架不会自动提升从库为主库。

## 生成模型与查询代码

在项目根目录先提供目标环境已启用实例的凭据。生成器只连接指定实例，读取数据库结构，生成 GORM 模型和类型化查询。默认使用 web_bff 的 dev 配置。可传 CONFIG_FILE 指定入口 YAML。TABLES 留空时读取全部表。

```sh
make gen-model BFF=web_bff CONFIG_ENV=dev DATABASE=orders TABLES=orders,order_items
go test ./internal/generated/orders/...
```

未指定 `MODULE` 时，输出目录为 internal/generated/实例名/model 和 query。重复运行会覆盖同名生成文件，并按本次表列表重建查询入口，旧表文件不会自动删除。请固定生成范围，手写代码保留在其他目录。生成物只由数据访问适配器使用，业务 DTO 和领域模型独立维护。

### 模块仓储

`make gen-model MODULE=user TABLES=users,user_roles` 从现有 MySQL 表生成模块内的代码。可继续使用 `BFF`、`CONFIG_ENV`、`CONFIG_FILE` 和 `DATABASE`。示例中 `users.id` 为自增主键，`user_roles` 以 `user_id`、`role_id` 为复合主键。

| 位置 | 用途 |
| --- | --- |
| `internal/module/user/model` | 持久化类型 `UserRow`、`UserRoleRow`，与领域模型 `User` 共存 |
| `internal/module/user/query` | GORM Gen 类型化查询。按调用上下文使用 `query.Use(db.Session(ctx))` |
| `internal/module/user/repository` | `NewUserRepository(db)`、`NewUserRoleRepository(db)`，注入同一 `*database.Database` |

```go
users := repository.NewUserRepository(db)
roles := repository.NewUserRoleRepository(db)
err := db.WithinTransaction(ctx, func(txCtx context.Context) error {
    row := model.UserRow{Name: "小林"}
    if err := users.Create(txCtx, &row); err != nil {
        return err
    }
    return roles.Create(txCtx, &model.UserRoleRow{UserID: row.ID, RoleID: 1})
})
```

- 每次调用从传入上下文和 `QueryTimeout` 派生时限，复用该实例的事务。列表 `List(ctx, pagination.Query{})` 返回含总数的分页结果，有主键时按全部主键列升序排列。
- `FindByKey(ctx, repository.UserKey{ID: id})` 返回记录、是否命中和错误。`UpdateByKey(ctx, key, map[string]any{"name": ""})` 和 `DeleteByKey(ctx, key)` 返回受影响行数和错误。更新只接受非空的非主键列名映射。业务层应明确选择允许修改的字段。
- 复合键使用 `repository.UserRoleKey{UserID: uid, RoleID: rid}`。所有分量都参与匹配，未赋值的分量用对应零值。无显式主键的表只提供 `Create` 和 `List`，分页顺序没有保证。
- 模块名沿用 `gozen module` 规则。每个模块固定一个数据源和一组表，重跑会按本次表清单重建 `query/gen.go`。未选中表的旧文件不会自动删除。扩展逻辑放在单独的手写文件中，保留生成标记的文件会被替换。遇到同路径手写文件时整批拒绝写入。

## 生命周期与出站请求

在应用工厂返回前向 Application.Components 追加 bootstrap.Factory。工厂接收 Resources 并返回实现 Name、Start、Health、Close 的组件。按注册顺序启动，依赖项放前面。只注册配置启用的组件。Start 失败时该组件自行清理部分资源，框架按相反顺序关闭先前成功的组件。所有组件的 Close 默认共享两秒上下文，扩展应响应取消。示例见 [生命周期测试](../internal/bootstrap/component_test.go)。

```go
a.Components = append(a.Components, func(r *bootstrap.Resources) bootstrap.Component {
    return sms.New(cfg, r.HTTPClient)
})
```

需要声明依赖时可使用 Application.Providers。框架会先检查重名、缺失依赖和循环依赖，再按依赖顺序启动，最后执行原有 Components 工厂。内置名称包括 mysql.default、redis.session 等实际开启的实例，以及 cache、httpclient 和启用时的 telemetry。工厂返回的组件名称必须与声明一致。DependsOn 保证启动顺序，可选连接池的可用性仍由调用方处理。

```go
a.Providers = append(a.Providers, bootstrap.Provider{
    Name: "sms",
    DependsOn: []string{"httpclient"},
    Factory: func(r *bootstrap.Resources) bootstrap.Component {
        return sms.New(cfg, r.HTTPClient)
    },
})
```

自定义 Provider 默认必需。填写 `Required: new(false)` 可允许降级，启动失败后在原组件上重试 Start，成功后改为检查 Health。Start 应负责清理失败尝试，必须支持重复调用。通过 RejectStartError 标记无法重试的错误。DependsOn 不保证可选依赖已经恢复。所有回调都应遵守上下文取消。

```yaml
health:
  interval: 5s
  timeout: 2s
  closeTimeout: 2s
```

interval 和 timeout 控制可选组件的后台检查，closeTimeout 是共享关闭预算。启动和就绪探针分别使用 server.startupTimeout、server.probeTimeout。调整关闭预算时请同步预留 runtime.stopTimeout。调用 `deps.Resources.Status("mysql.default")` 获取状态和是否存在，状态包括 starting、running、healthy、unavailable、stopped。

路由组装时可用 `bootstrap.Lookup[Sender](deps.Resources, "sms")` 取得已启动组件的快照。可选扩展应在组装时使用 `Bind`，把返回的调用函数注入适配器。即使第一次 Start 超时，调用方仍能绑定已经注册的组件。缺少组件或接口不匹配时返回 false。

```go
type Sender interface {
    Send(context.Context, string) error
}

func bindSMS(r *bootstrap.Resources) (func(context.Context, string) error, error) {
    use, ok := bootstrap.Bind[Sender](r, "sms")
    if !ok {
        return nil, errors.New("短信组件未注册或接口不匹配")
    }
    return func(ctx context.Context, text string) error {
        return use(func(s Sender) error { return s.Send(ctx, text) })
    }, nil
}
```

若调用方也是 Provider，声明 `DependsOn: []string{"sms"}` 即可在其工厂中绑定。可选依赖首次通过 Health 之前、探测失败期间或应用开始关闭后，调用会返回 `bootstrap.ErrUnavailable`。调用方可用 `errors.Is` 判断并按业务约定降级。后续探测成功，同一个调用函数即可继续工作。必需组件启动成功后可直接调用。健康状态只代表最近一次检查，实际发送错误会原样返回。

关闭时框架拒绝新调用，并等待已经进入的回调返回。回调必须传递有时限的上下文，不要把借用的组件带出回调，也不要在回调内关闭资源集合。详见[恢复和关闭并发测试](../internal/bootstrap/bind_test.go)。

### 命名 HTTP 客户端

```yaml
httpClient:
  default:
    timeout: 5s
  payment:
    baseURL: "https://example.org/api/"
    timeout: 3s
    maxResponseBytes: 4194304
```

`client, ok := deps.Resources.HTTP("payment")` 获取独立连接池。其组件名为 httpclient.payment。默认客户端保留 HTTPClient 字段和 httpclient 组件名。配置 baseURL 后使用相对路径，开头的斜线将从站点根目录解析。命名实例环境变量示例为 WEB_BFF_HTTP_CLIENT_PAYMENT_BASE_URL。

| 方法 | 用途 |
| --- | --- |
| Query | 将 url.Values 合并到 GET 查询参数 |
| Form | POST 表单，按 JSON 解析返回内容 |
| Multipart | 上传表单和多个 httpclient.File，文件从 Reader 读取 |
| Stream | 在回调中读取 io.Reader，返回后自动关闭 |
| Download | 将响应复制到调用方的 io.Writer，失败时可能已写入部分数据 |

在开始处理并发请求前向 Before、After 分别追加请求和响应拦截器，每次尝试按顺序调用。回调错误会中止请求。流式请求也受 maxResponseBytes 和总超时约束。旧版扁平配置继续有效。

未知长度的响应在读取超过上限时返回 `httpclient.ErrTooLarge`。下载中断后，已写入的字节仍留在目标中。建议先写临时文件，确认成功后再替换目标。读取响应体失败不会重新执行下载，上传中断也不会自动重发。见[回环 HTTP 测试](../internal/infra/httpclient/loopback_test.go)。

出站调用共享 HTTPClient 的连接池。JSON 接收上下文、方法、URL、请求头、请求体和响应目标。默认不跟随重定向。非 2xx 返回 httpclient.StatusError，可用 errors.As 读取 Code。所有尝试共享超时，默认不重试。显式配置重试后仅 GET、HEAD 遇到传输错误或 502、503、504 才会重试，最多五次。

```yaml
httpClient:
  timeout: 5s
  retries: 0
  maxIdleConns: 100
  maxIdlePerHost: 10
  maxResponseBytes: 4194304
```

```go
err := deps.Resources.HTTPClient.JSON(ctx, http.MethodGet, endpoint, nil, nil, &result)
if err != nil {
    return errcode.Wrap(err, "读取远程数据失败")
}
```

## 错误堆栈与追踪

errcode.Wrap 在首次包装时捕获位置，保留 errors.Is 和 errors.As。尽量在错误发生处包装。未知错误到达统一响应层时会补充堆栈，日志记录堆栈，客户端只收到通用错误。

开启 telemetry.tracing 后，继续向下传递请求上下文。GORM 的 Session(ctx)、Redis 命令及流水线、共享 HTTP 客户端产生请求子跨度。出站 HTTP 自动传播请求 ID 与 W3C 追踪头，按请求记录主机、方法、状态和耗时。追踪不附带 SQL、Redis 键、HTTP 正文或查询字符串。开启指标后可查看 http_client_request_duration_seconds。业务函数需要额外跨度时可自行使用当前上下文的追踪提供器。

## 验证

`make lint test-race test-standalone` 需要监听回环端口，无需外部服务。[双端契约测试](../internal/bff/openapi_test.go)使用生产配置的路由前缀，比较 Gin 路由、OpenAPI 文档和独立基线。变更业务接口时同步核对请求参数位置、枚举、必填项、媒体类型、响应字段、HTTP 状态和业务码。请求与响应的嵌套字段也会检查字符串长度、数值范围和数组长度的上下限，区分显式零值与未声明。单独检查可执行 `go test ./internal/bff -run TestOpenAPI`。

提供独立测试库的 INTEGRATION_MYSQL_DSN 与 INTEGRATION_REDIS_ADDR 后可运行 `make test-integration`。该命令默认跳过需要控制节点和用户权限的故障演练。请用 `make verify-release` 创建一次性环境，勿将演练变量指向共享服务。见 [CI 工作流](../.github/workflows/ci.yml)。

准备支持 `include` 的 Docker Compose、OpenSSL 和 curl，执行 `make verify-release`。首次运行需下载基础镜像、Go 依赖及临时 Goose CLI。脚本使用随机项目名和回环端口，构建两端镜像，验证生产配置、探针、文档关闭及正常停止。在隔离 MySQL 中应用示例迁移和临时测试迁移，仅回退测试迁移并核对表。随后验证连接池路由、Redis 缓存失效、事务、Grafana Alloy 采集及示例仓储，在临时目录生成并编译模型。

- [主从演练](../integration/replication_test.go)核对两个 MySQL 节点的容器 ID、Compose 项目、服务角色及 DSN 对应的回环端口。测试暂停从库 SQL 线程制造延迟，GTID 复制追平后再用离线模式断开普通连接。每次注入前登记独立超时的恢复操作。子测试同时触发两项故障后提前退出，父测试检查从库能否读到后续写入。回主及恢复计时包含容器控制命令和轮询。
- [缓存演练](../integration/cache_process_test.go)在两个进程中独立创建缓存，用临时 Redis 用户模拟断线和发布被拒绝，核对失效通知、过期回源、重新订阅及退出后的订阅数。额外检查未发通知的并发写入和跨越断线窗口的慢回源，确保 Redis 中的新值保留。
- [后台任务演练](worker.md#验证)在镜像内校验生产配置，用两个独立的 Cron 进程验证同一时刻去重，再启动 Worker 消费积压任务。队列测试覆盖取消、重试、租约接管、并发上限和停机排空。仅测试这部分时，指定独立的无密码 Redis 运行 `GOZEN_TEST_REDIS_ADDR=127.0.0.1:6379 make test-worker`。

脚本退出时清理本次项目的容器、卷、网络、本地构建的镜像和临时目录。共享基础镜像和构建缓存会保留。运行 `sh integration/verify.sh --fail-after-start` 可在服务启动后模拟失败，清理成功时保留预期退出码 42，清理失败时返回 1。

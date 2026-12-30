# 可选业务能力

v0.4.1 增加服务端会话、固定窗口限流、写请求幂等和私有小文件存储。四项默认关闭，Web、App 和生成的新端各自配置。原有 Hello 无需修改。开启 Session 前，先决定谁验证身份、哪些路由要求登录。模块仍负责权限、事务和持久化唯一约束。

## 本地试用

在仓库根目录执行以下命令。关闭开发配置中默认启用的 MySQL 和 Redis，使用单进程内存状态。

```sh
make build-app VERSION=v0.4.1 BIN_DIR=bin/v0.4.1-demo
APP_BFF_MYSQL_ENABLED=false APP_BFF_REDIS_ENABLED=false \
APP_BFF_RATE_LIMIT_ENABLED=true APP_BFF_RATE_LIMIT_LIMIT=2 \
APP_BFF_IDEMPOTENCY_ENABLED=true bin/v0.4.1-demo/app_bff serve --env dev
```

在一分钟内连续执行三次相同的写请求。第一次成功，第二次命中幂等键，第三次超过窗口上限。探针仍可访问。

```sh
for i in 1 2 3; do
  curl -i -H 'Content-Type: application/json' -H 'Idempotency-Key: demo-1' \
    -d '{"name":"Ada","lang":"en"}' http://127.0.0.1:18081/api/app/v1/hello
done
curl -i http://127.0.0.1:18081/readyz
```

## 配置与装配顺序

[Web 配置示例](../configs/web_bff/local.example.yaml)和 [App 配置示例](../configs/app_bff/local.example.yaml)列出所有字段。可按需在现有配置加入下列块，使用对应端的环境变量覆盖。配置在启动时生效。

```yaml
apiState:
  driver: memory
  maxEntries: 10000
session:
  enabled: true
  requireLogin: false
  cookieName: ""
  secure: true
  ttl: 30m
rateLimit:
  enabled: true
  limit: 60
  window: 1m
idempotency:
  enabled: true
  requireKey: true
  ttl: 5m
storage:
  enabled: true
  root: ../../run/objects
  maxBytes: 8388608
```

[业务组装](../internal/bootstrap/api.go)只向使用 `deps.API` 的路由组安装中间件。框架两端和生成端依次执行请求大小与时限检查、限流、会话加载、`Application.API`、幂等检查和业务处理器。被前置步骤拒绝的请求不会占用幂等键。探针、文档、独立指标端口和未匹配路由不受这些中间件约束。启用文档后，`h.Docs.Handle` 仅为挂载完整 `deps.API` 的组及子组声明相应的 Cookie、请求头和错误。同一前缀下单独注册的公开组不继承这些约束。启用 CORS 时预检允许幂等头，限流时暴露 `Retry-After`。

| 结果 | HTTP / 业务码 | 调用方处理 |
| --- | --- | --- |
| 缺少必填幂等键或格式不合法 | 400 / 40000 | 检查 `data.fields.Idempotency-Key` |
| 缺少必需会话、凭据无效或过期 | 401 / 40100 | 重新认证 |
| 同一范围内幂等键已占用 | 409 / 40900 | 查询原操作的业务状态 |
| 超过窗口限额 | 429 / 42900 | 按 `Retry-After` 指示的秒数等待 |
| 状态存储不可用或内存容量耗尽 | 503 / 50300 | 检查后端、容量和过期策略 |
| 请求时限已到 | 504 / 50400 | 先核实操作结果，再决定是否重试 |

### 内存与 Redis

内存模式下，三项中间件共用本进程的 `apiState.maxEntries` 个条目。访问时回收过期条目，容量满时拒绝新增，已有条目保持到期时间。重启会丢失全部内存状态，多副本之间互不共享。

多副本需将上例的 `apiState` 替换为下列配置。复用已启用的单节点 Redis 实例，实例名默认 `default`。下例使用本地示例中的命名实例 `session`，先将其 `enabled` 设为 true。密码由对应端的环境变量注入。

```yaml
apiState:
  driver: redis
  instance: session
  namespace: shop
```

- 同一项目的副本使用相同命名空间，项目之间使用不同值。命名空间为 1 至 64 个英文字母、数字、下划线或连字符。键前缀为 `gozen:api:v1:<namespace>:<env>:<端名>:`，按用途区分会话、限流和幂等。环境变量示例为 `WEB_BFF_API_STATE_DRIVER`、`WEB_BFF_API_STATE_INSTANCE` 和 `WEB_BFF_API_STATE_NAMESPACE`。
- 确保 Redis 支持脚本、条件写入和毫秒过期，避免淘汰有效记录。会话凭据只以摘要参与键名，值保存业务身份，请选用不含机密的内部标识。请求状态独立于普通缓存的命名空间、TTL 和两级缓存策略。
- `redis.<实例>.required` 沿用原有启动和就绪策略。可选实例离线时，实际需要访问它的业务请求返回 503，恢复后继续使用同一连接池。请求不会切换到内存。只启用文件存储时无需装配请求状态。

### Session

[会话处理](../internal/pkg/httpkit/session.go)只在业务主动签发时创建记录。默认允许未携带 Cookie 的匿名访问。传入无效、过期或重复的会话 Cookie 时返回 401。旧请求的 401 可能晚于新登录响应到达，因此 401 和后端故障都不会改写 Cookie。只有主动注销才发送删除指令。过期时间为固定正整数秒，访问不会自动续期。

默认 Cookie 名为 `gozen_<端名>_<环境>_<项目摘要>`。项目摘要取自 `apiState.namespace`，内存模式未设置命名空间时取自当前项目的 Go 配置包路径。不同端口的浏览器请求可能共享 Cookie。若同一主机运行多个使用相同模块路径的项目，请分别指定不同的命名空间。多副本使用同一个命名空间。

可用 `session.cookieName` 或 `WEB_BFF_SESSION_COOKIE_NAME` 覆盖整个名称。自定义值为 1 至 128 位英文字母、数字、下划线、点或连字符，首字符为字母或数字。自定义后请自行保证项目、端和环境之间名称不同。Cookie 路径为业务前缀，默认启用 HttpOnly、SameSite=Lax 和 Secure。仅在本地 HTTP 调试时可用 `WEB_BFF_SESSION_SECURE=false`。

在路由组装时检查 `deps.Sessions != nil`，将会话管理器注入登录和注销处理器。登录处理器验证身份后、写出响应前执行以下代码，`subject` 来自业务认证结果。

```go
if err := sessions.Issue(c, subject); err != nil {
    h.Fail(c, err, nil)
    return
}
h.Success(c, nil)
```

处理器用 `httpkit.Subject(c.Request.Context())` 读取身份，匿名时返回空字符串。重新签发会先注销当前已加载的会话。注销处理器在同一业务组内调用 `sessions.Revoke(c)`，按上例处理错误。只保护部分接口时保持 `requireLogin: false`，在模块子组校验身份。设为 true 会要求整个业务组提供有效会话。业务负责权限检查和跨站请求防护。

为允许持有过期 Cookie 的客户端重新登录，请在会话检查之外注册认证入口。登录处理器验证身份后用 `Issue` 覆盖旧 Cookie，公开组的请求大小、限流及其他策略单独设置。下面的两个路由组可使用相同前缀。完整回归用例见 [TestPublicAndProtectedDocs](../internal/bff/api_test.go)。

```go
public := r.Group(deps.Server.Prefix, httpkit.Limits(deps.Server, deps.HTTP.Writer))
api := public.Group("", deps.API...)
deps.HTTP.Docs.Handle(public, "POST", "/login", login, loginOperation)
deps.HTTP.Docs.Handle(api, "POST", "/logout", logout, logoutOperation)
```

### 限流与幂等

- [限流](../internal/pkg/httpkit/guards.go)按客户端 IP、方法和路由模板计数，第一次请求开启固定窗口。路径参数和查询参数变化不重置限额，超过上限后拒绝请求且不延长窗口。框架默认不信任转发头，代理后的客户端可能共用额度。窗口必须为正整数毫秒。
- 开启幂等后，POST、PUT、PATCH、DELETE 默认要求单个 `Idempotency-Key`，长度 1 至 128，首字符为英文字母或数字，后续还允许 `_.:-`。设置 `requireKey: false` 可允许省略，已提供的键仍须合法。GET 等其他方法跳过检查。
- 业务可在 `Application.API` 中用 `c.Request = c.Request.WithContext(httpkit.WithSubject(c.Request.Context(), subject))` 注入已验证的身份。幂等范围由端、环境、方法、路由模板、身份和幂等键决定。匿名请求按 IP 区分，共用出口可能冲突，切换网络可能重复执行。客户端每次新操作使用新键，同一次重试沿用原键。路径参数、请求体和查询参数不参与比较。
- 首次请求原子占用键，重复请求直接返回 409，不重放响应。只在确认写出 4xx 时按持有者释放。若业务只通过 `c.Status` 暂设错误码，框架会等待 `Application.API` 完成错误映射。最终写出 422 可重试，写出 500 则保留占用。需要返回无正文的 4xx 时用 `c.AbortWithStatus` 提交状态。仅预设状态、无法确认写出结果、释放失败、成功、5xx、异常和超时均保留占用至 TTL 结束。TTL 从占用开始计时，使用整数毫秒且不得短于 `server.requestTimeout`。超过 TTL 的慢操作、进程重启或 Redis 状态丢失都可能导致重复执行。涉及外部副作用时仍需业务唯一约束、事务或下游幂等键。

### 私有文件存储

[存储组件](../internal/bootstrap/providers/storage.go)启用后打开 `<root>/<环境>/<端名>`，相对路径从主配置文件所在目录解析，初始化失败会阻止启动。开启存储时，环境名只允许小写英文字母、数字、下划线和连字符。目录名须与磁盘上的实际大小写一致。若原有目录为 `Prod`，请先核对归属并备份，避免直接合并到 `prod`。关闭存储时仍兼容原有混合大小写环境名，此时 `deps.Resources.Storage` 为 nil。组装时检查开关并将该对象注入需要它的服务，例如只依赖以下接口。

```go
type Objects interface {
    Put(context.Context, string, []byte) error
    Get(context.Context, string) ([]byte, error)
    Delete(context.Context, string) error
}
```

[本地适配器](../internal/infra/storage/local.go)接受 1 至 128 位小写字母、数字、点、下划线或连字符，首字符限字母或数字。对象键不能包含路径。读写受 `maxBytes` 限制，默认 8 MiB，最大 1 GiB。读和写都在内存处理完整对象。通过同目录临时文件原子替换，读取缺失对象可用 `errors.Is(err, os.ErrNotExist)` 判断，重复删除缺失对象成功。非法键和大小超限分别返回 `storage.ErrInvalidKey`、`storage.ErrTooLarge`。

框架不注册文件路由。生产使用专属且可信的持久化目录，确保服务进程可写并自行安排备份、容量和多副本共享。示例中的 run 目录仅供本地使用。对象的访问权限、内容校验和公开方式由业务决定。进程关闭时由框架释放目录句柄。

## 验证

`make lint test-race test-standalone` 覆盖[配置](../internal/config/api_test.go)、[双端路由](../internal/bff/api_test.go)、[会话与异常](../internal/pkg/httpkit/guards_test.go)、[过期与容量](../internal/infra/apistate/memory_test.go)、[文件隔离](../internal/infra/storage/local_test.go)和[真实进程](../integration/lifecycle_test.go)。使用 `make verify-release VERSION=v0.4.1` 运行包含[多实例 Redis 测试](../integration/api_test.go)的隔离联调。

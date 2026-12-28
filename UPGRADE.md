# GoZen 升级指南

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

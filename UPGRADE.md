# 升级至 GoZen v0.2.0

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

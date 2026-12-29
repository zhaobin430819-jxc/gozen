# GoZen 开发手册

GoZen 是基于 Gin 的模块化应用骨架，框架仓库的 Go Module 为 `gozen.com/framework`。Web 和 App 分别编译、配置、启动和发布，复用业务代码，各自创建连接池。核心包位于 `internal/`。从 v0.3.0 起可用 [GoZen CLI](cli.md) 创建拥有独立模块路径的业务项目。

[开发规范](standards.md) · [待完善清单](backlog.md) · [版本路线图](roadmap.md) · [部署指南](framework.md) · [配置与扩展示例](extensions.md)

## 第一次运行

在项目根目录使用 Go 1.27.5、Make 和 Unix 环境。首次体验使用仓库已有的 dev 配置。MySQL、Redis 默认启用，下面仅为当前进程关闭它们。两个终端分别运行下列命令。

```sh
WEB_BFF_MYSQL_ENABLED=false WEB_BFF_REDIS_ENABLED=false go run ./cmd/web_bff serve --env dev
```

```sh
APP_BFF_MYSQL_ENABLED=false APP_BFF_REDIS_ENABLED=false go run ./cmd/app_bff serve --env dev
```

另开终端验证。如果端口已被占用，可在启动命令前加 `WEB_BFF_SERVER_ADDR=127.0.0.1:9180` 并同步替换请求端口。

```sh
curl -i http://127.0.0.1:8180/readyz
curl -sS 'http://127.0.0.1:8180/api/web/v1/hello?name=Ada&lang=en'
curl -sS -H 'Content-Type: application/json' -d '{"name":"小明"}' http://127.0.0.1:18081/api/app/v1/hello
curl -i 'http://127.0.0.1:8180/api/web/v1/hello?lang=fr'
```

预期就绪返回 200。Web 的 `data` 包含 name、lang 和 `message: "Hello, Ada!"`，App 只返回消息字段，内容为“你好，小明！”。最后一条应返回 400，业务码为 40000。浏览器访问 [Web Swagger UI](http://127.0.0.1:8180/docs) 或 [App OpenAPI](http://127.0.0.1:18081/openapi.json)。前台服务用 Ctrl+C 退出。

如需[开发热重载](cli.md#开发热重载)，可将上面的 `go run ./cmd/web_bff serve --env dev` 替换为 `make dev BFF=web_bff`，保留环境变量。App 端使用 `BFF=app_bff`。

## 一次启动与一次请求

```mermaid
flowchart TD
    A["cmd 与 appcli 选择 BFF 和配置"] --> B["app.Application.Serve"]
    B --> C["bootstrap 校验依赖图并启动组件"]
    C --> D["组装校验器、响应器和路由"]
    D --> E["监听 HTTP"]
    E --> F["Handler 校验并转换 DTO"]
    F --> G["BFF Service 组装视图及映射错误"]
    G --> H["模块 Service 执行业务规则"]
    H --> I["仓储接口"]
    I --> J["内置实现或基础设施适配器"]
    C -.启动失败.-> K["逆序关闭已启动组件"]
    E -.停止信号.-> L["停止就绪并排空请求"]
    L --> K
```

| 想弄清的问题 | 从哪里开始读 | 关键行为 |
| --- | --- | --- |
| 进程怎么管理 | [appcli](../internal/pkg/appcli/root.go) | serve 前台运行，start、restart、status、stop 管理后台实例。status 和 stop 仅加载管理所需配置 |
| 原 common.go 去了哪里 | [application.go](../internal/app/application.go)、[server.go](../internal/app/server.go) | 公共流程归 Application，各端工厂选择路由。新增接口通常不用改这里 |
| 中间件怎么装配 | [注册](../internal/bootstrap/registry.go)、[生命周期](../internal/bootstrap/lifecycle.go)、[健康检查](../internal/bootstrap/health.go)、[内置实现](../internal/bootstrap/providers/) | 启动前校验命名 Provider 的依赖图。旧 Components 工厂随后按注册顺序执行 |
| 怎么把资源给模块 | [Dependencies](../internal/bootstrap/dependencies.go)、[Web 路由](../internal/bff/web_bff/router/router.go) | 在组装处获取具体资源，向业务服务传入它所需的接口 |
| HTTP 怎样进入业务 | [公共路由](../internal/pkg/httpkit/router.go)、[Web Handler](../internal/bff/web_bff/handler/hello.go) | 请求 ID、观测、访问日志、异常恢复及可选 CORS 先执行。业务组再应用请求限制和 Application.API |
| 两端如何复用逻辑 | [Hello 模块](../internal/module/hello/service/hello.go)、[Web 视图](../internal/bff/web_bff/service/hello.go)、[App 视图](../internal/bff/app_bff/service/hello.go) | 共享语言、默认姓名和模板规则，各端独立决定输出字段 |

Hello 是示例业务模块。默认通过 [hello.New](../internal/module/hello/module.go) 注入内置模板仓储。启用数据库不会切换实现，旧的 `hello.source` 已移除。独立的 [MySQL 仓储示例](../examples/hello/hellomysql/mysql_test.go) 展示了如何替换实现。删除示例时同步移除两端注册、相关测试与文档引用。

## 实战一 · 给已有模块增加接口

以在 Web 增加 `GET /api/web/v1/hello/:lang` 为例。以下为练习代码，当前版本已提供 GET 查询参数和 POST 表单两种 Web 路由。先阅读 [请求 DTO](../internal/bff/web_bff/dto/hello.go) 和 [RegisterHello](../internal/bff/web_bff/router/hello.go)。

**第一步**　在 Web 的 `handler/hello.go` 中复用已有路径 DTO 和服务调用。该文件已有所需导入。

```go
func (h *Hello) GreetByPath(c *gin.Context) {
    var path dto.HelloPath
    if bad := h.validator.Path(c, &path); bad != nil {
        h.writer.InvalidParams(c, bad)
        return
    }
    h.greet(c, module.GreetInput{Lang: path.Lang})
}
```

**第二步**　在 `router/hello.go` 的 `RegisterHello` 内，创建 `greeting` 和 `errors` 之后增加注册。使用同一个入口绑定处理器与接口描述。

```go
h.Docs.Handle(api, "GET", "/hello/:lang", greeting.GreetByPath, openapi.Operation{
    Group: "问候", Summary: "使用默认姓名按语言问候",
    Path: dto.HelloPath{}, Response: dto.HelloResponse{}, Errors: errors,
})
```

**第三步**　参照 [双端接口测试](../internal/bff/hello_test.go) 补测试。`/hello/en` 返回 200 和英文问候，`/hello/fr` 返回 400 和字段错误，App 的同路径仍为 404。开启文档时检查 `/openapi.json` 中的 `/api/web/v1/hello/{lang}`，关闭文档后确认业务路由仍可用。直接使用 Gin 注册的路由不会自动进入文档。

## 实战二 · 新增共享业务模块

可先执行 `gozen module order` 和 `gozen bff admin --module order` 生成带内存仓储、路由和测试的样例。下面介绍对已有端的手工接入步骤。

假设增加订单详情，两端展示字段不同。以下路径是新增文件的建议布局。可先完成内存仓储与单元测试，再接入数据库。

| 顺序 | 文件位置 | 实施内容 |
| --- | --- | --- |
| 1 | `internal/module/order/{dto,model}/` | 定义查询输入、业务结果和订单模型。把当前用户身份作为明确的业务输入 |
| 2 | `internal/module/order/service/order.go` | 定义服务契约及最小仓储接口。验证访问权限，区分订单不存在与仓储故障 |
| 3 | `internal/module/order/repository/` | 内存实现用于单测。MySQL 实现接收指定实例，在适配器内把数据库行映射为模块模型 |
| 4 | `internal/module/order/module.go` | 通过构造函数组装仓储和服务。仅在组装处选择实现 |
| 5 | `internal/bff/web_bff/{dto,handler,service}/order.go` | 绑定路径参数、调用模块、转换视图和错误。App 需要该能力时在对应目录单独实现 |
| 6 | `internal/bff/web_bff/router/order.go` 和 `router/router.go` | 定义 RegisterOrder，并在端内显式调用。检查所需资源是否注册，缺失时按模块策略决定是否注册路由 |
| 7 | 模块及 BFF 的 `*_test.go` | 覆盖成功、无权限、不存在、取消、依赖异常和双端字段差异 |

强依赖应在监听前验证。当前路由工厂只返回 `*gin.Engine`，需要返回初始化错误的校验可放入 Provider 的 Start，或在应用工厂加载配置后检查。对 Header、参数和返回体的约束见[开发规范](standards.md)。

## 接入后台任务

以 [Hello 处理器](../cmd/worker/tasks.go) 为例，将共享模块服务注入处理器并按任务类型注册。消费端从任务参数构造模块 DTO，将任务上下文传给业务服务。投递端为同一次业务操作使用稳定 ID。调度器和消费者分别运行，生产计划默认留空。按 [Worker 指南](worker.md) 验证重复投递、取消、重试和停机行为。

## 配置和基础设施

- **选择环境**　显式 `--config` 优先于对应的 CONFIG 环境变量。未指定文件时按 `--env`、对应 ENV 环境变量、local 选择文件。local 需从 [Web 模板](../configs/web_bff/local.example.yaml) 或 [App 模板](../configs/app_bff/local.example.yaml) 复制。`config validate` 不建立网络连接。
- **新增配置**　框架块按文件拆分，参考 [health.go](../internal/config/health.go)。将字段、默认值和验证接到 [Config](../internal/config/config.go)。业务独立 YAML 使用 [LoadFile](../internal/config/files.go) 显式加载。主配置未知字段会报错。详见[文件合并和占位符](extensions.md#配置占位符)。
- **选择实例**　`Resources.MySQL("orders")`、`Redis("session")`、`HTTP("payment")` 返回实例及存在标记。省略名称使用 default。`Cache` 是应用级缓存门面。连接池存在不保证网络可达。
- **数据访问**　[读写分离](extensions.md#mysql-读写分离) 通过实例名关联从库。写后立即读用 `db.Primary(ctx)`，事务内用回调提供的上下文和 `db.Session(ctx)`。数据库结构变更由 Goose 执行，模型生成独立运行，参阅[迁移](framework.md#迁移和集成测试)与[生成器](extensions.md#生成模型与查询代码)。
- **扩展组件**　已有服务接入外部 SDK 时优先定义 Provider。名称唯一，DependsOn 写实际组件名。内置实现放在 `internal/bootstrap/providers/` 并加入 Plan。自定义扩展可以直接追加到 `Application.Providers`。示例见[生命周期与出站请求](extensions.md#生命周期与出站请求)。

## 诊断与交付

| 现象 | 先检查什么 |
| --- | --- |
| 没有数据库也要 DSN | 确认两个进程各自的 MYSQL_ENABLED、REDIS_ENABLED 开关，检查显式配置路径和非空环境覆盖 |
| 存活正常，就绪返回 503 | 检查排空状态、必需实例连通性和 server.probeTimeout。应用中用 Resources.Status 查询最近状态 |
| 可选组件离线但仍就绪 | 这是降级策略。检查 dependency unavailable 或 recovered 日志，验证业务如何处理不可用 |
| 文档返回 404 | 核对端口、环境、docs.enabled 及注册方式。文档位于业务前缀之外 |
| 缓存读到旧值 | 核对 namespace、实例、频道和 TTL。跨进程通知可能丢失，强一致读取应直达主库 |

```sh
go test -count=1 ./internal/module/hello/... ./internal/bff/...
make lint test-race test-standalone test-cli test-tools
```

涉及真实依赖时，准备支持 `include` 的 Docker Compose、OpenSSL 和 curl，使用 `make verify-release` 在临时环境验证。该命令会创建并清理临时容器、网络、卷、本地构建的镜像和生成目录。更多操作见[部署指南](framework.md)、[变更记录](../CHANGELOG.md)和[升级说明](../UPGRADE.md)。

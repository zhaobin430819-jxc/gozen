# Hello 请求链路

从项目根目录执行示例。只想看请求经过哪些层、返回什么结果时，直接运行下面的测试即可。它会在进程内调用真实 Gin 路由，无需配置文件、MySQL 或 Redis。

```sh
GIN_MODE=release go test -v -count=1 ./internal/bff -run '^TestHello'
go test -v ./internal/module/hello/service
```

## 使用开发环境请求两个进程

按[项目启动说明](../../README.md#快速开始)准备 MySQL 和 Redis，注入两个 BFF 的环境变量。Hello 始终从内置仓储读取问候模板。默认检查 MySQL 和 Redis，无需为 Hello 建表。也可以[关闭两项依赖](../../README.md#无外部依赖启动)。

```sh
go build -o bin/ ./cmd/...
bin/web_bff start --env dev
bin/app_bff start --env dev
```

可在支持 HTTP 请求文件的编辑器里运行 [hello.http](hello.http)，也可以执行下面的 curl。Web GET 和 App JSON 的两个参数都可省略。服务会去掉姓名首尾空白，空姓名使用对应语言的默认称呼。姓名最多 64 个字符，语言可选 `zh` 或 `en`，默认为中文。移动端不传字段时请发送 JSON 对象 `{}`。

### Web 查询参数

```sh
curl -sS 'http://127.0.0.1:8180/api/web/v1/hello?name=Ada&lang=en'
```

```json
{"code":0,"msg":"success","data":{"name":"Ada","lang":"en","message":"Hello, Ada!"},"timestamp":1798167640797}
```

### App 请求体

```sh
curl -sS http://127.0.0.1:18081/api/app/v1/hello \
  -H 'Content-Type: application/json' \
  -d '{"name":"小明","lang":"zh"}'
```

```json
{"code":0,"msg":"success","data":{"message":"你好，小明！"},"timestamp":1798167640797}
```

时间戳为响应时的 Unix 毫秒数。App 只需要展示问候语，Web 还可以读取实际使用的姓名和语言。

### 自定义中英文校验提示

错误提示由请求头 `Accept-Language` 选择，支持 `zh`、`en` 及地区变体，多个语言按权重选择。未提供、无法解析或没有匹配语言时使用中文。Hello 的 `lang` 只决定成功时的问候语言。比如 `POST /api/web/v1/hello/zh` 配合 `Accept-Language: en`，有效请求会得到中文问候，校验失败时得到英文提示。

Gin 负责绑定字段，注入的 [validator/v10 校验器](../../internal/pkg/validator/validator.go) 在绑定成功后调用一次 `StructCtx`，使用请求上下文执行 `validate` 规则。[Web DTO](../../internal/bff/web_bff/dto/hello.go) 和 [App DTO](../../internal/bff/app_bff/dto/hello.go) 只声明字段和规则。

```go
type HelloForm struct {
    Name string `form:"name" validate:"required,max=64"`
}
```

需要自定义提示时，在同一 DTO 包的 `hello_messages.go` 中实现 `ValidationMessages()`。项目示例见 [Web 文案](../../internal/bff/web_bff/dto/hello_messages.go) 和 [App 文案](../../internal/bff/app_bff/dto/hello_messages.go)。不实现该方法时自动使用 validator/v10 的内置翻译。

```go
import "gozen.com/framework/internal/pkg/validator"

func (HelloForm) ValidationMessages() validator.Messages {
    return validator.Messages{
        "name.required": {ZH: "请填写姓名", EN: "Please enter your name"},
        "name.max": {
            ZH: "姓名不能超过 {param} 个字符",
            EN: "Name must not exceed {param} characters",
        },
    }
}
```

[消息解析器](../../internal/pkg/validator/message.go) 只在校验失败时读取文案，按当前语言依次查找以下内容。

1. 规则专属提示，键为 `字段名.规则`，例如 `name.required`、`name.max`、`lang.oneof`。
2. 字段通用提示，键为 `name` 或 `lang` 等对外字段名。
3. 内置翻译。如果规则没有对应翻译，返回通用格式提示。

可用 `{field}` 引用对外字段名，用 `{param}` 引用规则参数。例如 `max=64` 的参数为 `64`。嵌套数组的提示在根请求 DTO 上按 `contacts[].email.required` 配置，响应中会保留实际下标，例如 `contacts[0].email`。

| 参数来源 | DTO 绑定标签 | 调用方式 | 示例 |
| --- | --- | --- | --- |
| Query | `form:"lang"` | `h.validator.Query(c, &req)` | `GET /api/web/v1/hello?lang=fr` |
| Path | `uri:"lang"` | `h.validator.Path(c, &path)` | `POST /api/web/v1/hello/fr` |
| 表单 | `form:"name"` | `h.validator.Form(c, &form)` | `POST /api/web/v1/hello/zh`，表单字段为 `name` |
| JSON | `json:"lang"` | `h.validator.JSON(c, &req)` | `POST /api/app/v1/hello` |

表单支持 `application/x-www-form-urlencoded` 和 `multipart/form-data`，只读取请求体。新表单接口先校验路径语言，再校验必填姓名。已有的 Web GET 和 App JSON 仍允许省略姓名。字段键优先使用 `json` 标签，其次是 `form`、`uri`，最后使用 Go 字段名。嵌套字段保留路径和下标。

```go
if bad := h.validator.Form(c, &form); bad != nil {
    h.writer.InvalidParams(c, bad)
    return
}
```

合法路径配合空姓名，触发表单必填规则。

```sh
curl -i -H 'Accept-Language: en' -d 'name=' http://127.0.0.1:8180/api/web/v1/hello/zh
```

```json
{"code":40000,"msg":"Parameter validation failed","data":{"fields":{"name":"Please enter your name"}},"timestamp":1798179693393}
```

将请求头改为 `Accept-Language: zh-CN` 后，`msg` 为「参数校验失败」，`data.fields.name` 为「请填写姓名」。HTTP 状态始终为 400，响应头 `Content-Language` 标明实际选用的提示语言。

```sh
curl -i -H 'Accept-Language: en' 'http://127.0.0.1:8180/api/web/v1/hello?lang=fr'
curl -i -H 'Accept-Language: zh' -d 'name=Ada' http://127.0.0.1:8180/api/web/v1/hello/fr
```

上面两个请求分别返回「Greeting language must be zh or en」和「路径中的语言只支持 zh 或 en」。格式损坏的 JSON 或 Gin 无法定位到字段的类型转换错误统一使用 `data.fields._`。若希望为非数字的路径参数设置字段级提示，可用字符串接收并使用 `validate:"required,numeric"`，然后在 `ValidationMessages()` 中为 `id.numeric` 配置文案。

### 停止示例进程

```sh
bin/web_bff stop --env dev
bin/app_bff stop --env dev
```

## 从入口跟到数据源

| 层 | Web 文件 | App 文件 | 职责 |
| --- | --- | --- | --- |
| 入口与命令 | [main.go](../../cmd/web_bff/main.go)、[root.go](../../cmd/web_bff/command/root.go) | [main.go](../../cmd/app_bff/main.go)、[root.go](../../cmd/app_bff/command/root.go) | 选择 BFF 和配置 |
| 路由入口 | [router.go](../../internal/bff/web_bff/router/router.go) | [router.go](../../internal/bff/app_bff/router/router.go) | 创建本端路由组，调用模块构造函数并传入注册函数 |
| 问候路由 | [router/hello.go](../../internal/bff/web_bff/router/hello.go) | [router/hello.go](../../internal/bff/app_bff/router/hello.go) | 构造本端视图服务和 Handler，注册方法和路径 |
| API 契约 | [dto/hello.go](../../internal/bff/web_bff/dto/hello.go) | [dto/hello.go](../../internal/bff/app_bff/dto/hello.go) | 声明请求字段、校验标签与响应结构 |
| Handler | [handler/hello.go](../../internal/bff/web_bff/handler/hello.go) | [handler/hello.go](../../internal/bff/app_bff/handler/hello.go) | 绑定与校验，映射到模块 DTO，传递请求上下文，写统一响应 |
| BFF 服务 | [service/hello.go](../../internal/bff/web_bff/service/hello.go) | [service/hello.go](../../internal/bff/app_bff/service/hello.go) | 调用模块接口，映射错误，组装本端视图 |

两个 BFF 在各自进程内复用以下实现，没有互相发送 HTTP 请求。

1. [问候模块构造函数](../../internal/module/hello/module.go) 将内置仓储注入模块服务。请求依次经过[共享中间件](../../internal/pkg/httpkit/middleware.go)和对应路由。
2. [模块 DTO](../../internal/module/hello/dto/hello.go) 定义输入 `GreetInput` 和输出 `Greeting`。[模块服务](../../internal/module/hello/service/hello.go) 定义 `Hello` 接口和内部仓储接口，处理默认语言、姓名和问候语拼接。
3. [内置仓储](../../internal/module/hello/repository/builtin.go) 按语言返回[模板模型](../../internal/module/hello/model/template.go)。
4. BFF 将模板缺失映射为 HTTP 404、业务码 40401。其他仓储错误走[统一响应](../../internal/pkg/response/response.go)，返回 HTTP 500、业务码 50000。服务端记录错误，响应中不包含 SQL 或连接信息。

## 独立的 MySQL 仓储示例

[示例适配器](hellomysql/mysql.go) 使用已初始化的数据库实现模板查询接口。[示例测试](hellomysql/mysql_test.go) 在组装时取出数据库并注入适配器，业务服务只接收模板仓储。两个 BFF 均不编译或调用这个示例。

如需单独验证，请将 GOOSE_DBSTRING 和 INTEGRATION_MYSQL_DSN 指向同一独立测试库，然后运行以下命令。迁移会创建示例表，已有模板会保留。测试预期英文模板使用示例默认值。

```sh
make migrate MIGRATIONS_DIR=examples/hello/migrations
go test -tags=integration -count=1 ./examples/hello/hellomysql
```

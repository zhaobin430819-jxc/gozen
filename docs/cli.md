# GoZen 项目生成

v0.3.0 采用独立项目骨架。CLI 内嵌框架源码、测试和模板，生成时按指定 Go Module 路径重写导入及构建参数。业务项目拥有自己的源码、go.mod 和 go.sum，可独立测试和发布。当前不提供供外部项目导入的框架 SDK。

## 创建项目并启动第三个 BFF

在框架仓库根目录执行以下命令。准备 Go 1.27.5、Make 和 Unix 运行环境。目标目录可不存在，已存在时必须为空。示例使用仓库的同级目录，避免将两个项目混在一起。

```sh
make build-cli VERSION=v0.3.0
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

## 命令与文件

三个生成命令都支持 `--dir` 或 `-d` 指定项目根目录，默认值为当前目录。已有文件和同名模块或端会保留，冲突时命令返回非零状态。请在支持 `flock` 的 Unix 本地文件系统上运行。多个命令同时操作同一个项目时会依次执行，锁覆盖目录检查、分配端口、写入和失败回滚。进程结束会释放锁，无需清理锁文件。

| 命令 | 生成结果与约束 |
| --- | --- |
| `gozen init example.com/shop` | 使用 Go 模块路径规则校验名称，支持 `example.com/shop/v2`。路径不能含独立的 `vendor` 段。生成 Web、App、Hello 示例、框架内部包、模型生成工具、测试、配置和 Makefile |
| `gozen module order` | 生成 `internal/module/order` 下的模型、内存仓储、详情服务、构造函数和单测。名称使用小写字母和数字，以字母开头，并符合 Go 导入路径规则。关键字、保留目录名及 `aux`、`con`、`nul`、`com1` 等名称会被拒绝 |
| `gozen bff admin --module order` | 接入上一步生成的模块，创建 `cmd/admin_bff`、应用工厂、端内 DTO、Handler、视图、路由、测试及配置。支持 `admin` 或 `admin_bff`，去掉后缀的名称须匹配 `^[a-z][a-z0-9]*$` |
| `gozen bff ops --port 9182` | 省略模块时接入内置 Hello 的 GET 和表单接口。新端复用现有进程管理、健康探针、校验、响应和 OpenAPI 实现 |

`module` 命令只增加共享代码。已有端需要显式接入新模块，参考[新增共享业务模块](development.md#实战二--新增共享业务模块)。`bff --module` 使用生成的 `New`、`Detail` 和 `ErrNotFound` 契约，手工修改这些接口后需同步调整接入代码。新增模块使用示例业务码，扩展到更多业务时按[开发规范](standards.md)分配业务码并维护契约测试。

## 配置与端口

新项目的 MySQL、Redis 默认关闭，仅 dev 启用文档。原框架仓库的 Web、App 配置保持原值。每个新端有自己的环境变量前缀，例如 `ADMIN_BFF_SERVER_ADDR`，PID 和日志按端名、环境分别放在 run 目录。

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

## 验证与维护

- 在框架仓库执行 `make test-cli`。测试会在临时源码副本加入忽略文件，检查二进制和生成结果是否干净，验证跨进程端口分配与模型参数，再检查独立项目的依赖、编译、四个进程、路由隔离和文档开关。
- 分发 CLI 前从干净的源码检出构建。[骨架文件清单](../skeleton.go)和[模板清单](../internal/scaffold/files.go)逐项列出允许嵌入的文件。新增框架文件时同步审核清单。已列入的文件使用构建时的内容，避免在这些文件中写入私有配置。
- 在生成的项目执行 `make build` 编译全部 `cmd/*_bff`，使用 `make test-race` 执行竞态检查。模型生成继续使用 `tools/modelgen`，按项目实际配置提供数据库和表名。
- CLI 不复制本地配置、运行文件、部署清单或 CI 工作流。生产部署前按实际需求配置认证、监听地址、外部服务和密钥。服务模板默认没有业务认证。
- 替换 CLI 仅影响后续生成。升级已有项目时，在另一个空目录用原模块路径生成基线并审阅差异，按需合并。回退前保留源码与二进制，详见[升级指南](../UPGRADE.md)。

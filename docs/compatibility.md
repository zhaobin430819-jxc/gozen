# GoZen 1.0 兼容性与发行约定

v1.0.0 是首个稳定版本，沿用 RC1 的运行时行为和项目骨架。下述兼容约定从本版起生效，当前没有弃用项。

## 安装和交付

发行来源为 [GoZen 仓库](https://github.com/zhaobin430819-jxc/gozen) 的版本标签。CLI 嵌入项目骨架，初始化后项目使用自己的 Go Module。无需解析 `gozen.com/framework` 域名，不提供跨模块 Go SDK。检出已发布标签后可在仓库根目录执行以下命令。

```sh
version=$(git describe --tags --exact-match HEAD)
make build-cli VERSION="$version" COMMIT="$(git rev-parse HEAD)"
bin/gozen version
bin/gozen init example.com/shop --dir ../shop
(cd ../shop && make lint test build)
```

目标平台为 Linux、macOS 的 amd64 和 arm64。源码构建及生成项目要求 Go 1.27.5、Make、Unix shell 和可用的模块依赖，竞态测试需要 CGO 和 C 工具链。Windows、其他架构及第三方 CGO 扩展不在本次验证范围。框架的四平台分发构建关闭 CGO。Docker Compose 用于隔离联调。

CI 对版本标签使用标签名，对 release/v 开头的发布分支及其 PR 使用分支中的版本号，其他分支使用 dev。所有构建传入实际检出的提交 SHA。升级演练、运行器本机平台的分发程序及 Docker 联调均核对版本和提交。v1.1.0 发布分支的升级基线从 v0.4.2、v1.0.0-rc.1 和 v1.0.0 标签分别构建。

标签工作流全部检查通过后，在对应 Actions 运行中提供 `gozen-<标签>` 工件。下载解包后得到基准记录和 `gozen.tar.gz`。Actions 工件有保留期限，长期可从标签源码构建。解压到空目录，先核对来源和对应的提交，再用已信任的 CLI 执行 `gozen verify <版本目录>`，检查 SHA256SUMS 和文件集合，最后执行本机平台的四个程序的 `version`。校验和用于发现内容变化，不能替代来源认证。配置文件由部署方提供。

## 发布包验收

`make package` 仅打包 Web、App、Worker 和 gozen，避免开发过程中新增的业务端进入框架归档。`make dist` 仍默认构建项目中的全部命令。在干净的版本标签检出目录中执行以下命令。使用独立输出目录，保留已有的构建结果。

```sh
version=$(git describe --tags --exact-match HEAD)
commit=$(git rev-parse HEAD)
make package VERSION="$version" COMMIT="$commit" BIN_DIR="bin/check-$version"
```

[打包脚本](../integration/package.sh)在空目录解压，校验 16 个程序及 SHA256SUMS，核对本机平台的四个程序的版本和提交，再用包内 CLI 生成独立预约项目，构建并通过真实 HTTP 测试后才输出归档。需要允许本地回环监听。其他架构在此步骤仅检查静态构建信息及校验和。

PR 合并后应在合并提交上创建附注标签。下载对应标签的 Actions 工件时，先核对 ZIP 摘要及运行提交。解包后在同一标签的源码根目录执行以下命令，参数指向已解开的版本目录。各支持平台应分别复验。

```sh
export VERSION=$(git describe --tags --exact-match HEAD)
export COMMIT=$(git rev-parse HEAD)
. ./integration/version.sh
root="/path/to/unpacked/$VERSION"
bin/gozen verify "$root" &&
  check_distribution "$root/$(go env GOHOSTOS)-$(go env GOHOSTARCH)" &&
  sh examples/booking/create.sh "$root/$(go env GOHOSTOS)-$(go env GOHOSTARCH)/gozen"
```

## 支持边界

| 接口 | 兼容范围 | 验证 |
| --- | --- | --- |
| [CLI](cli.md) | init、module、bff、dev、build、verify、version 和文档列出的参数。生成项目由业务维护，生成器不覆盖现有业务文件 | [独立项目](../integration/scaffold_test.go)、[工具](../integration/tooling_test.go) |
| BFF 与 Worker | BFF 的 serve、start、stop、restart、status，Worker 的 serve、cron、enqueue、cancel，共用 config validate 和 version。运行中的 status 返回零，已停止时返回非零 | [双端进程](../integration/lifecycle_test.go)、[任务进程](../integration/worker_test.go) |
| 配置 | 已记录的 YAML 字段、环境变量优先级、默认开关、includes、[热更新白名单](reload.md)。新增字段不保证旧程序可读取 | [配置](../internal/config)、[升级演练](../integration/upgrade_test.go) |
| HTTP | /healthz、/readyz，默认业务前缀和示例 Hello 的方法与字段，X-Request-ID，响应 code、msg、data、timestamp（毫秒）和已有错误码语义。客户端按状态码与业务码判断，允许新增字段 | [双端契约](../internal/bff/openapi_test.go)、[请求响应](../internal/bff/hello_test.go) |
| 生成项目扩展 | 保留应用 API 中间件、Validation、Providers 和 Components 的接入方式，以及 Component 的 Name、Start、Health、Close 生命周期 | [组件](../internal/bootstrap/component.go)、[扩展指南](extensions.md) |

业务自行修改的路由、生成文件的逐字内容、日志文案、内部包的全部 Go 符号、Redis 内部键和队列编码不作为外部协议。不同版本的 Worker 共享队列之前先验证任务格式和取消行为。未验证时先停投递、排空再替换。

## 变更与弃用

从 v1.0.0 正式版起，补丁版保持上述契约，次版本以兼容方式新增功能。计划移除或改变默认语义时，先在更新记录中标明弃用版本、替代方式、迁移步骤和最早移除版本，至少保留一个完整次版本的迁移期，常规移除安排在下一主版本。紧急安全修正如需提前调整，单独说明受影响范围和回退风险。没有并行维护所有历史版本的承诺。

独立项目升级时保留同模块路径的原始骨架作为对比基线。分别比较旧骨架、现有项目和新骨架，按文件合并业务修改。详见[升级与回退](../UPGRADE.md)。示例和[性能基线](benchmarks.md)均进入持续检查。

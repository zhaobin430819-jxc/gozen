// gozen 包仅为独立命令提供随版本编译的项目骨架。
package gozen

import "embed"

// 只嵌入逐项审核的文件。新增框架源码时同步更新清单，禁止用目录或通配符收集本地文件。
//
//go:embed go.mod go.sum .gitignore AGENTS.md tools/modelgen/main.go tools/modelgen/module.go tools/modelgen/module_test.go tools/modelgen/repository.go.tmpl
//go:embed tools/ip2region/main.go tools/ip2region/main_test.go
//go:embed internal/pkg/codegen/name.go internal/pkg/codegen/lock.go
//go:embed internal/bff/middleware/doc.go internal/bff/web_bff/middleware/doc.go internal/bff/app_bff/middleware/doc.go
//go:embed cmd/app_bff/command/root.go
//go:embed cmd/app_bff/main.go
//go:embed cmd/web_bff/command/root.go
//go:embed cmd/web_bff/main.go
//go:embed cmd/worker/main.go cmd/worker/tasks.go cmd/worker/main_test.go
//go:embed internal/worker/config.go internal/worker/queue.go internal/worker/queue.lua
//go:embed internal/worker/worker.go internal/worker/schedule.go internal/worker/worker_test.go
//go:embed internal/app/app_bff.go internal/app/application.go internal/app/server.go internal/app/server_test.go
//go:embed internal/app/web_bff.go internal/app/reload.go internal/app/reload_test.go
//go:embed internal/bff/api_test.go internal/bootstrap/storage_test.go internal/config/api_test.go
//go:embed internal/infra/apistate/memory_test.go internal/infra/storage/local_test.go internal/pkg/httpkit/guards_test.go
//go:embed internal/config/api.go internal/bootstrap/api.go internal/bootstrap/providers/storage.go
//go:embed internal/infra/apistate/memory.go internal/infra/redis/apistate.go internal/infra/storage/local.go
//go:embed internal/pkg/httpkit/guards.go internal/pkg/httpkit/session.go
//go:embed internal/bff/app_bff/dto/hello.go internal/bff/app_bff/dto/hello_messages.go
//go:embed internal/bff/app_bff/handler/hello.go
//go:embed internal/bff/app_bff/router/hello.go internal/bff/app_bff/router/router.go
//go:embed internal/bff/app_bff/service/hello.go
//go:embed internal/bff/hello_test.go internal/bff/openapi_test.go
//go:embed internal/bff/helloerror/error.go
//go:embed internal/bff/web_bff/dto/hello.go internal/bff/web_bff/dto/hello_messages.go
//go:embed internal/bff/web_bff/handler/hello.go
//go:embed internal/bff/web_bff/router/hello.go internal/bff/web_bff/router/router.go
//go:embed internal/bff/web_bff/service/hello.go
//go:embed internal/bootstrap/bind_test.go internal/bootstrap/component.go internal/bootstrap/component_test.go
//go:embed internal/bootstrap/dependencies.go internal/bootstrap/health.go internal/bootstrap/lifecycle.go
//go:embed internal/bootstrap/registry.go internal/bootstrap/resources.go internal/bootstrap/resources_test.go
//go:embed internal/bootstrap/providers/cache.go internal/bootstrap/providers/httpclient.go
//go:embed internal/bootstrap/providers/mysql.go internal/bootstrap/providers/providers.go
//go:embed internal/bootstrap/providers/redis.go internal/bootstrap/providers/telemetry.go
//go:embed internal/config/banner.go
//go:embed internal/config/cache.go internal/config/config.go internal/config/config_test.go internal/config/cors.go
//go:embed internal/config/docs.go internal/config/expand.go internal/config/expand_test.go internal/config/files.go
//go:embed internal/config/files_test.go internal/config/health.go internal/config/httpclient.go
//go:embed internal/config/instances.go internal/config/load.go internal/config/log.go internal/config/mysql.go
//go:embed internal/config/redis.go internal/config/runtime.go internal/config/runtime_test.go internal/config/server.go
//go:embed internal/config/telemetry.go
//go:embed internal/infra/cache/cache.go internal/infra/cache/cache_test.go internal/infra/cache/load.go
//go:embed internal/infra/cache/multi.go internal/infra/cache/operations.go
//go:embed internal/infra/clock/carbon.go
//go:embed internal/infra/database/database.go internal/infra/database/replicas.go
//go:embed internal/infra/database/replicas_test.go internal/infra/database/trace_test.go
//go:embed internal/infra/database/transaction.go
//go:embed internal/infra/httpclient/client.go internal/infra/httpclient/client_test.go
//go:embed internal/infra/httpclient/forms.go internal/infra/httpclient/loopback_test.go
//go:embed internal/infra/logger/logger.go internal/infra/logger/logger_test.go
//go:embed internal/infra/redis/invalidation.go internal/infra/redis/redis.go internal/infra/redis/store.go
//go:embed internal/infra/redis/trace.go internal/infra/redis/trace_test.go
//go:embed internal/infra/telemetry/telemetry.go internal/infra/telemetry/telemetry_test.go
//go:embed internal/infra/tracing/span.go
//go:embed internal/module/hello/dto/hello.go
//go:embed internal/module/hello/model/template.go
//go:embed internal/module/hello/module.go
//go:embed internal/module/hello/repository/builtin.go
//go:embed internal/module/hello/service/hello.go internal/module/hello/service/hello_test.go
//go:embed internal/pkg/appcli/root.go internal/pkg/appcli/root_test.go
//go:embed internal/pkg/banner/banner.go internal/pkg/banner/banner_test.go
//go:embed internal/pkg/bffname/name.go
//go:embed internal/pkg/buildinfo/version.go
//go:embed internal/pkg/clock/clock.go
//go:embed internal/pkg/errcode/error.go internal/pkg/errcode/stack.go internal/pkg/errcode/stack_test.go
//go:embed internal/pkg/httpkit/limits_test.go internal/pkg/httpkit/middleware.go internal/pkg/httpkit/router.go
//go:embed internal/pkg/httpkit/router_test.go
//go:embed internal/pkg/i18n/locale.go
//go:embed internal/pkg/ip2region/ip2region.go internal/pkg/ip2region/ip2region_test.go internal/pkg/ip2region/README.md
//go:embed internal/pkg/ip2region/data/ip2region_v4.xdb internal/pkg/ip2region/data/ip2region_v6.xdb
//go:embed internal/pkg/ip2region/data/LICENSE.md internal/pkg/ip2region/data/SHA256SUMS
//go:embed internal/pkg/openapi/document.go internal/pkg/openapi/document_test.go internal/pkg/openapi/schema.go
//go:embed internal/pkg/pagination/page.go internal/pkg/pagination/page_test.go
//go:embed internal/pkg/process/lock.go internal/pkg/process/start.go
//go:embed internal/pkg/requestid/context.go
//go:embed internal/pkg/response/response.go
//go:embed internal/pkg/validator/message.go internal/pkg/validator/validator.go
//go:embed internal/pkg/validator/validator_test.go
var Skeleton embed.FS

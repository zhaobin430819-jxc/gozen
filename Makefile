MIGRATIONS_DIR ?= migrations
BIN_DIR ?= bin
VERSION ?= dev
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILT_AT ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
INFO := gozen.com/framework/internal/pkg/buildinfo
FLAGS := -X $(INFO).Version=$(VERSION) -X $(INFO).Commit=$(COMMIT) -X $(INFO).BuiltAt=$(BUILT_AT)
.PHONY: build build-worker build-web build-app build-cli fmt vet lint tidy test test-race test-standalone test-integration test-cli test-tools test-worker migrate migration-status
build:
	mkdir -p "$(BIN_DIR)"
	go build -trimpath -ldflags "$(FLAGS)" -o "$(BIN_DIR)/" ./cmd/*_bff ./cmd/worker
build-worker:
	go build -trimpath -ldflags "$(FLAGS)" -o "$(BIN_DIR)"/worker ./cmd/worker
build-web:
	go build -trimpath -ldflags "$(FLAGS)" -o "$(BIN_DIR)"/web_bff ./cmd/web_bff
build-app:
	go build -trimpath -ldflags "$(FLAGS)" -o "$(BIN_DIR)"/app_bff ./cmd/app_bff
build-cli:
	go build -trimpath -ldflags "$(FLAGS)" -o "$(BIN_DIR)"/gozen ./cmd/gozen
fmt:
	gofmt -w skeleton.go cmd internal integration examples tools
vet:
	go vet ./...
lint: vet
	test -z "$$(gofmt -l skeleton.go cmd internal integration examples tools)"
	go mod verify
tidy:
	go mod tidy
test:
	go test -count=1 ./...
test-race:
	go test -race -count=1 ./...
test-standalone:
	go test -tags=integration -count=1 -run '^(TestStandalone|TestOptionalPools)$$' ./integration
test-cli:
	go test -tags=scaffold -count=1 -timeout 6m -run '^TestGeneratedProject$$' ./integration
test-tools:
	go test -tags=tooling -count=1 -timeout 6m ./integration
test-worker:
	test -n "$(GOZEN_TEST_REDIS_ADDR)"
	go test -race -tags=integration -count=1 -timeout 120s -run '^TestWorker' ./cmd/worker ./internal/worker ./integration
test-integration:
	go test -tags=integration -count=1 ./integration
migrate:
	GOOSE_DRIVER=mysql goose -dir "$(MIGRATIONS_DIR)" up
migration-status:
	GOOSE_DRIVER=mysql goose -dir "$(MIGRATIONS_DIR)" status

DATABASE ?= default
BFF ?= web_bff
CONFIG_ENV ?= dev
.PHONY: gen-model
gen-model:
	go run ./tools/modelgen -database "$(DATABASE)" -app "$(BFF)" -env "$(CONFIG_ENV)" -tables "$(TABLES)" -config "$(CONFIG_FILE)"$(if $(MODULE), -module "$(MODULE)")

.PHONY: update-ip2region
update-ip2region:
	go run ./tools/ip2region

.PHONY: verify-release
verify-release test-upgrade package: export VERSION := $(VERSION)
verify-release test-upgrade package: export COMMIT := $(COMMIT)
verify-release:
	sh integration/verify.sh

.PHONY: dev dist verify-dist
dev dist verify-dist: build-cli
DIST_DIR ?= $(BIN_DIR)/dist/$(VERSION)
TARGETS ?= linux/amd64,linux/arm64,darwin/amd64,darwin/arm64
dev:
	"$(BIN_DIR)/gozen" dev "$(BFF)" --env "$(CONFIG_ENV)" --config "$(CONFIG_FILE)"
dist:
	"$(BIN_DIR)/gozen" build $(DIST_COMMANDS) --version "$(VERSION)" --commit "$(COMMIT)" --built-at "$(BUILT_AT)" --targets "$(TARGETS)" --out "$(DIST_DIR)"
# 组合执行时先完成构建，单独校验时保留已有产物。
verify-dist: $(filter dist,$(MAKECMDGOALS))
	"$(BIN_DIR)/gozen" verify "$(DIST_DIR)"

.PHONY: bench test-example test-upgrade
bench:
	GIN_MODE=release go test -run '^$$' -bench '^BenchmarkHello$$' -benchmem -cpu=1 -count=3 ./internal/bff
test-example: build-cli
	sh examples/booking/create.sh "$(abspath $(BIN_DIR))/gozen"
test-upgrade:
	sh integration/upgrade.sh

# 正式归档固定以版本号作为顶层目录，避免混用其他版本的校验清单。
.PHONY: package
# 仅正式归档固定四个入口，避免把开发机额外生成的业务端带入发布包。
package: override DIST_COMMANDS := web_bff app_bff worker gozen
package: dist
	sh integration/package.sh "$(abspath $(BIN_DIR))/gozen" "$(abspath $(DIST_DIR))" "$(abspath $(BIN_DIR))/gozen-$(VERSION).tar.gz"

.PHONY: test-modelgen
test-modelgen:
	go test -tags=modelgen -count=1 -timeout 6m -run '^TestModelGeneration$$' ./integration

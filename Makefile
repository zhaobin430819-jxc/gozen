MIGRATIONS_DIR ?= migrations
BIN_DIR ?= bin
VERSION ?= dev
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILT_AT ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
INFO := gozen.com/framework/internal/pkg/buildinfo
FLAGS := -X $(INFO).Version=$(VERSION) -X $(INFO).Commit=$(COMMIT) -X $(INFO).BuiltAt=$(BUILT_AT)
.PHONY: build build-web build-app build-cli fmt vet lint tidy test test-race test-standalone test-integration test-cli migrate migration-status
build:
	mkdir -p "$(BIN_DIR)"
	go build -trimpath -ldflags "$(FLAGS)" -o "$(BIN_DIR)/" ./cmd/*_bff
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
	go run ./tools/modelgen -database "$(DATABASE)" -app "$(BFF)" -env "$(CONFIG_ENV)" -tables "$(TABLES)" -config "$(CONFIG_FILE)"

.PHONY: verify-release
verify-release:
	sh integration/verify.sh

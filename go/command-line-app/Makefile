## Common development tasks for this command-line app.
## Run `make` or `make help` to list all available targets.
##

.DEFAULT_GOAL := help

# Build
BIN_DIR  := bin
BIN_NAME := gizmo
MAIN_PKG := ./cmd/gizmo

METADATA_PKG := $(shell go list ./... | grep -E 'metadata$$' | head -n 1)
LDFLAGS := \
	-X '$(METADATA_PKG).Version=$(shell git describe --tags --always --dirty 2>/dev/null || echo dev)' \
	-X '$(METADATA_PKG).Commit=$(shell git rev-parse --short HEAD 2>/dev/null)' \
	-X '$(METADATA_PKG).Branch=$(shell git rev-parse --abbrev-ref HEAD 2>/dev/null)' \
	-X '$(METADATA_PKG).GoVersion=$(shell go env GOVERSION | sed 's/^go//')' \
	-X '$(METADATA_PKG).BuildTool=GNU Make $(MAKE_VERSION)' \
	-X '$(METADATA_PKG).BuildTime=$(shell date -u +%Y-%m-%dT%H:%M:%SZ)'

# Target platforms for cross-compilation.
PLATFORMS := linux-arm64 linux-amd64 darwin-arm64 darwin-amd64 windows-arm64 windows-amd64

# Coverage
COVERAGE_PROFILE := coverage.out
COVERAGE_REPORT  := coverage.html

# Prints its argument in green.
define print_green
	printf '\033[32m%s\033[0m\n' '$(1)'
endef

# Compiles the binary for the current platform.
define compile
	go build -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/$(BIN_NAME) $(MAIN_PKG); \
	$(call print_green,$(BIN_DIR)/$(BIN_NAME));
endef

# Compiles the binary for a target platform.
define cross_compile
	CGO_ENABLED=0 \
	GOOS=$(word 1,$(subst -, ,$(1))) \
	GOARCH=$(word 2,$(subst -, ,$(1))) \
	go build -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/$(BIN_NAME)-$(1) $(MAIN_PKG); \
	$(call print_green,$(BIN_DIR)/$(BIN_NAME)-$(1));
endef


#### Go

.PHONY: fmt
fmt: ## Format all Go source files
	go fmt ./...

.PHONY: vet
vet: ## Run go vet on all packages
	go vet ./...

.PHONY: tidy
tidy: ## Tidy the go.mod and go.sum files
	go mod tidy

.PHONY: build
build: ## Build the binary for the current platform into bin
	@set -e; $(call compile)

.PHONY: build-all
build-all: ## Build the binary for all target platforms into bin
	@set -e; $(foreach platform,$(PLATFORMS),$(call cross_compile,$(platform)))

.PHONY: install
install: ## Install the binary into GOBIN
	go install -ldflags "$(LDFLAGS)" $(MAIN_PKG)

.PHONY: test
test: ## Run all tests
	go test ./...

.PHONY: test-short
test-short: ## Run all tests except the long-running ones
	go test -short ./...

.PHONY: test-race
test-race: ## Run all tests with the race detector
	go test -race ./...

.PHONY: coverage
coverage: ## Run all tests and generate a coverage report
	go test -covermode=atomic -coverprofile=$(COVERAGE_PROFILE) ./...
	go tool cover -func=$(COVERAGE_PROFILE)
	go tool cover -html=$(COVERAGE_PROFILE) -o $(COVERAGE_REPORT)

.PHONY: clean
clean: ## Remove the binary and generated files
	rm -rf $(BIN_DIR)
	rm -f $(COVERAGE_PROFILE) $(COVERAGE_REPORT)


#### Help

.PHONY: help
help: ## Show this help
	@awk 'BEGIN { FS = ":.*## " } \
		/^####/ { printf "\n\033[1m%s\033[0m\n\n", substr($$0, 6) } \
		/^[a-zA-Z0-9._-]+:.*## / { printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2 }' $(MAKEFILE_LIST)
	@echo

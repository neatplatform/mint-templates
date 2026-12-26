## Common development tasks for this layered gRPC service.
## Run `make` or `make help` to list all available targets.
##

.DEFAULT_GOAL := help

# Build
BIN_DIR  := bin
BIN_NAME := service
MAIN_PKG := ./cmd/service

# Build metadata
VERSION    := $(or $(shell git describe --tags --always --dirty 2>/dev/null),dev)
COMMIT     := $(or $(shell git rev-parse --short HEAD 2>/dev/null),unknown)
BRANCH     := $(or $(shell git rev-parse --abbrev-ref HEAD 2>/dev/null),unknown)
BUILD_TIME := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

# Linker flags
METADATA_PKG := $(shell go list ./metadata)
LDFLAGS := \
  -s -w \
	-X '$(METADATA_PKG).Version=$(VERSION)' \
	-X '$(METADATA_PKG).Commit=$(COMMIT)' \
	-X '$(METADATA_PKG).Branch=$(BRANCH)' \
	-X '$(METADATA_PKG).GoVersion=$(shell go env GOVERSION | sed 's/^go//')' \
	-X '$(METADATA_PKG).BuildTool=GNU Make $(MAKE_VERSION)' \
	-X '$(METADATA_PKG).BuildTime=$(BUILD_TIME)'

# Target platforms for cross-compilation.
PLATFORMS := linux-arm64 linux-amd64 darwin-arm64 darwin-amd64 windows-arm64 windows-amd64

# Coverage
COVERAGE_PROFILE := coverage.out
COVERAGE_REPORT  := coverage.html

# Container
CONTAINER_TOOL ?= podman

IMAGE_FILE ?= Dockerfile
IMAGE_NAME ?= grpc-service-layered
IMAGE_TAG  ?= $(VERSION)

# Comma-separated target platforms for the multi-platform image.
IMAGE_PLATFORMS ?= linux/amd64,linux/arm64

# Compose
COMPOSE_FILE    ?= compose.yaml
COMPOSE         := $(CONTAINER_TOOL) compose -f $(COMPOSE_FILE)
COMPOSE_PROJECT ?= $(shell sed -n 's/^name:[[:space:]]*//p' $(COMPOSE_FILE))

# Silence podman's "external compose provider" warning.
export PODMAN_COMPOSE_WARNING_LOGS ?= false

# Optional list of services to run.
svc ?=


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
	GOOS=$(word 1,$(subst -, ,$(1))) \
	GOARCH=$(word 2,$(subst -, ,$(1))) \
	go build -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/$(BIN_NAME)-$(1) $(MAIN_PKG); \
	$(call print_green,$(BIN_DIR)/$(BIN_NAME)-$(1));
endef

# Builds the container image with the given extra build flags.
define build_image
	$(CONTAINER_TOOL) image build \
		--file $(IMAGE_FILE) \
		--build-arg VERSION="$(VERSION)" \
		--build-arg COMMIT="$(COMMIT)" \
		--build-arg BRANCH="$(BRANCH)" \
		--build-arg BUILD_TIME="$(BUILD_TIME)" \
		$(1) \
		.
endef


#### Protobuf

.PHONY: lint-proto
lint-proto: ## Lint the proto definitions
	go tool buf lint

.PHONY: gen-proto
gen-proto: ## Regenerate Go code from the proto definitions
	go tool buf generate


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

.PHONY: test-integration
test-integration: svc := postgres rustfs
test-integration: compose-up ## Start PostgreSQL and RustFS and run the integration tests against them
	go test -tags integration -count=1 -run '^TestIntegration' ./...

.PHONY: test-system
test-system: ## Start the service with its dependencies and run the system tests against it
	@$(COMPOSE) up -d --wait --build >/dev/null
	go test -tags system -count=1 -run '^TestSystem_' ./...

.PHONY: clean
clean: ## Remove the binary and generated files
	rm -rf $(BIN_DIR)
	rm -f $(COVERAGE_PROFILE) $(COVERAGE_REPORT)


#### Containers

.PHONY: image-build
image-build: ## Build the container image for the current platform
	@$(call build_image,--tag $(IMAGE_NAME):$(IMAGE_TAG))
	@$(call print_green,$(IMAGE_NAME):$(IMAGE_TAG))

# Podman groups the images with --manifest, while Docker does it with --tag.
# Podman does not replace an existing manifest list or image with the same name, so the name is freed first.
.PHONY: image-build-all
image-build-all: ## Build the container image for all target platforms under one tag
ifeq ($(notdir $(CONTAINER_TOOL)),podman)
	@if $(CONTAINER_TOOL) manifest exists $(IMAGE_NAME):$(IMAGE_TAG); then \
		$(CONTAINER_TOOL) manifest rm $(IMAGE_NAME):$(IMAGE_TAG) >/dev/null; \
	elif $(CONTAINER_TOOL) image exists $(IMAGE_NAME):$(IMAGE_TAG); then \
		$(CONTAINER_TOOL) image untag $(IMAGE_NAME):$(IMAGE_TAG) $(IMAGE_NAME):$(IMAGE_TAG); \
	fi
	@$(call build_image,--platform $(IMAGE_PLATFORMS) --manifest $(IMAGE_NAME):$(IMAGE_TAG))
else
	@$(call build_image,--platform $(IMAGE_PLATFORMS) --tag $(IMAGE_NAME):$(IMAGE_TAG))
endif
	@$(call print_green,$(IMAGE_NAME):$(IMAGE_TAG))


#### Compose

.PHONY: compose-up
compose-up: ## Start all containers and wait until they are healthy, or only those listed in svc
	@$(COMPOSE) up -d --wait $(svc) >/dev/null

.PHONY: compose-run
compose-run: ## Rebuild the service and run it in the foreground
	@$(COMPOSE) down service >/dev/null
	@$(COMPOSE) run --rm --build --service-ports service

.PHONY: compose-down
compose-down: ## Stop and remove all containers, or only those listed in svc
	@$(COMPOSE) down $(svc)

.PHONY: compose-list
compose-list: ## List the running containers of the compose project
	@$(COMPOSE) ps --format "table {{.ID}}\t{{.Image}}\t{{.Status}}\t{{.Names}}"

.PHONY: compose-logs
compose-logs: SHELL := bash
compose-logs: ## Select a running container and follow its logs
	@containers=$$($(COMPOSE) ps --format "{{.Names}}"); \
	 printf "🐳 Containers:\n\n"; \
	 PS3=$$'\n👉 Select a container by number: '; \
	 select container in $$containers; do \
	   if [ -n "$$container" ]; then \
	     echo; \
	     $(CONTAINER_TOOL) container logs --follow $$container; \
	     break; \
	   else \
	     printf "❌ Invalid selection. Try again.\n"; \
	   fi; \
	 done

.PHONY: compose-clean
compose-clean: ## Remove all data volumes of the compose project
	@$(CONTAINER_TOOL) volume ls -q --filter "label=com.docker.compose.project=$(COMPOSE_PROJECT)" | xargs -r $(CONTAINER_TOOL) volume rm -f


#### Help

.PHONY: help
help: ## Show this help
	@awk 'BEGIN { FS = ":.*## " } \
		/^####/ { printf "\n\033[1m%s\033[0m\n\n", substr($$0, 6) } \
		/^[a-zA-Z0-9._-]+:.*## / { printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2 }' $(MAKEFILE_LIST)
	@echo

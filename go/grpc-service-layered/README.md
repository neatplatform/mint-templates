[![Go Doc][godoc-image]][godoc-url]
[![Build Status][workflow-image]][workflow-url]
[![Test Coverage][codecov-image]][codecov-url]

# grpc-service-layered

A short description of what this service does and why it exists.

## Quick Start

Running the service locally requires [Podman](https://podman.io) with a compose provider.
To use Docker instead, pass `CONTAINER_TOOL=docker` to `make`.

```sh
make compose-up    # Start the service with its dependencies
make compose-down  # Stop and remove all containers
```

The database is seeded with file metadata only,
so the seeded files have no content to download.

| Port   | Server | Endpoints                                                           |
|--------|--------|---------------------------------------------------------------------|
| `8080` | gRPC   | `file.v1.FileService` and the standard gRPC health service          |
| `9090` | HTTP   | `/live`, `/ready`, and `/metrics` (should not be exposed publicly)  |

## Configuration

Configuration values are read from command-line flags, environment variables, or files, in that order.
See `cmd/service/main.go` for all options and their defaults, and `compose.yaml` for a working local setup.

The PostgreSQL (`POSTGRES_*`) and RustFS (`S3_*`) settings are required.
Tracing is enabled only if `OTLP_GRPC_ENDPOINT` or `OTLP_HTTP_ENDPOINT` is set.

## Development

Run `make` to list all available targets. The most common ones are:

```sh
make gen-proto         # Regenerate Go code from the proto definitions
make build             # Build the binary for the current platform into bin
make test              # Run all tests
make test-race         # Run all tests with the race detector
make coverage          # Run all tests and generate a coverage report
make test-integration  # Start PostgreSQL and RustFS and run the integration tests against them
make test-system       # Start the service with its dependencies and run the system tests against it
make compose-run       # Rebuild the service and run it in the foreground
make image-build       # Build the container image for the current platform
```

  - `make test` runs only the unit tests.
  - The integration and system tests are behind the `integration` and `system` build tags.

### Architecture

Each layer lives in its own directory under `internal`, with one package per domain or dependency.

```
internal/
├── server/        # gRPC and system HTTP servers and their lifecycles
├── handler/       # Implements the gRPC service and maps errors to status codes
├── model/         # Domain models shared by the layers
├── convert/       # Converts between protobuf messages and domain models
├── controller/    # Business logic
├── store/         # Data stores (e.g. file metadata in PostgreSQL)
└── client/        # Clients for external services (e.g. file contents in RustFS)
```

  - A request flows through `server`, `handler`, and `controller`, and then to `store` and `client`.
  - Protobuf types stay in `server`, `handler`, and `convert`; the other layers use only the domain models.

Packages are imported with their domain and layer names combined (e.g. `filehandler`, `filecontroller`),
and all layers are wired together in `cmd/service/main.go`.

### Changing the API

  1. Edit the proto definitions in `proto`.
  2. Run `make lint-proto` and `make gen-proto`. Do not edit the generated code in `gen` by hand.
  3. Update the layers, starting from `model` and `convert`.

### Changing the Database Schema

The scripts in `db/init` run only when PostgreSQL starts with an empty data volume.
To apply changes to them locally, recreate the volumes. This deletes all local data:

```sh
make compose-clean
```


[godoc-url]: https://pkg.go.dev/grpc-service-layered
[godoc-image]: https://pkg.go.dev/badge/grpc-service-layered
[workflow-url]: https://grpc-service-layered/actions/workflows/go.yml
[workflow-image]: https://grpc-service-layered/actions/workflows/go.yml/badge.svg

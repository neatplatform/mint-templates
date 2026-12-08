[![Go Doc][godoc-image]][godoc-url]
[![Build Status][workflow-image]][workflow-url]
[![Test Coverage][codecov-image]][codecov-url]

# command-line-app

A short description of what this app does and why it exists.

## Quick Start

```sh
make build

./bin/gizmo -help
./bin/gizmo -version
```

## Development

Run `make` to list all available targets. The most common ones are:

```sh
make build      # Build the binary for the current platform into bin
make build-all  # Build the binary for all target platforms into bin
make test       # Run all tests
make test-race  # Run all tests with the race detector
make coverage   # Run all tests and generate a coverage report
```

### Commands

Each command lives in its own package under `internal/command`,
and the directory structure mirrors the command structure of the app.
Nested commands have nested directories and packages.

```
internal/command/
├── command.go      # Shared by all commands (e.g. exit codes)
├── hello/          # gizmo hello
├── dice/
│   └── roll/       # gizmo dice roll
```

Command packages are imported in `cmd/gizmo/main.go` with their full command name suffixed with `Cmd`.

Other helper packages that do not need to be accessible outside this module go into `internal` (e.g. `internal/luck`).


[godoc-url]: https://pkg.go.dev/command-line-app
[godoc-image]: https://pkg.go.dev/badge/command-line-app
[workflow-url]: https://command-line-app/actions/workflows/go.yml
[workflow-image]: https://command-line-app/actions/workflows/go.yml/badge.svg

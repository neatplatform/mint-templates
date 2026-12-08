[![Go Doc][godoc-image]][godoc-url]
[![Build Status][workflow-image]][workflow-url]
[![Test Coverage][codecov-image]][codecov-url]

# library

A short description of what this module does and why it exists.

## Quick Start

```go
package main

import (
  "fmt"

  "library"
  "library/stats"
)

func main() {
  fmt.Println(library.Greet("Gopher"))       // Hello, Gopher!
  fmt.Println(stats.Mean([]int{1, 2, 3, 4})) // 2.5
}
```

## Development

Run `make` to list all available targets. The most common ones are:

```sh
make vet        # Run go vet on all packages
make test       # Run all tests
make test-race  # Run all tests with the race detector
make coverage   # Run all tests and generate a coverage report
```


[godoc-url]: https://pkg.go.dev/library
[godoc-image]: https://pkg.go.dev/badge/library
[workflow-url]: https://library/actions/workflows/go.yml
[workflow-image]: https://library/actions/workflows/go.yml/badge.svg

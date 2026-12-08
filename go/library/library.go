// Package library is a template for creating Go libraries.
package library

import "fmt"

// Greet returns a greeting for name, or a generic greeting if name is empty.
func Greet(name string) string {
	if name == "" {
		name = "World"
	}

	return fmt.Sprintf("Hello, %s!", name)
}

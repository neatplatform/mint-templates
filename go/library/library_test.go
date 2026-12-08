package library

import "testing"

func TestGreet(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"Empty", "", "Hello, World!"},
		{"Name", "Gopher", "Hello, Gopher!"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Greet(tc.input); got != tc.expected {
				t.Errorf("Greet(%q): expected %q, got %q", tc.input, tc.expected, got)
			}
		})
	}
}

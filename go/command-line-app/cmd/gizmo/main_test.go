package main

import (
	"errors"
	"os"
	"os/exec"
	"testing"
)

// TestMain runs main instead of the tests when GIZMO_RUN_MAIN is set.
// main calls os.Exit, so the tests run it in a subprocess by re-executing the test binary.
func TestMain(m *testing.M) {
	if os.Getenv("GIZMO_RUN_MAIN") == "1" {
		main()
		return
	}

	// Setup
	code := m.Run()
	// Teardown

	os.Exit(code)
}

func TestMainFunc(t *testing.T) {
	tests := []struct {
		name         string
		args         []string
		expectedCode int
	}{
		{"Version", []string{"--version"}, 0},
		{"Command", []string{"hello"}, 0},
		{"UnknownCommand", []string{"unknown"}, 127},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Re-run the test binary with GIZMO_RUN_MAIN set,
			// so TestMain runs main in the child process.
			cmd := exec.Command(os.Args[0], tc.args...)
			cmd.Env = append(os.Environ(), "GIZMO_RUN_MAIN=1")

			code := 0
			if err := cmd.Run(); err != nil {
				var exitErr *exec.ExitError
				if !errors.As(err, &exitErr) {
					t.Fatalf("failed to run main: %v", err)
				}
				code = exitErr.ExitCode()
			}

			if code != tc.expectedCode {
				t.Errorf("expected exit code %d, got %d", tc.expectedCode, code)
			}
		})
	}
}

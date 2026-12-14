package hello

import (
	"context"
	"testing"
	"time"

	"github.com/neatplatform/craft/ui"

	"command-line-app/internal/command"
)

func TestNew(t *testing.T) {
	c := New(context.Background(), ui.NewNop())

	if c == nil {
		t.Fatal("expected a command, got nil")
	}
}

func TestNewFactory(t *testing.T) {
	cmd, err := NewFactory(context.Background(), ui.NewNop())()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, ok := cmd.(*Command); !ok {
		t.Errorf("expected *Command, got %T", cmd)
	}
}

func TestCommand_Synopsis(t *testing.T) {
	u := ui.NewNop()
	c := New(context.Background(), u)

	if got := c.Synopsis(); got == "" {
		t.Error("expected a non-empty synopsis, got an empty string")
	}
}

func TestCommand_Help(t *testing.T) {
	u := ui.NewNop()
	c := New(context.Background(), u)

	if got := c.Help(); got == "" {
		t.Error("expected a non-empty help, got an empty string")
	}
}

func TestCommand_Run(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	expired, expire := context.WithDeadline(context.Background(), time.Now())
	defer expire()

	tests := []struct {
		name         string
		ctx          context.Context
		ui           ui.UI
		args         []string
		expectedCode int
	}{
		{
			name:         "UndefinedFlag",
			ctx:          context.Background(),
			ui:           ui.NewNop(),
			args:         []string{"--undefined"},
			expectedCode: command.FlagError,
		},
		{
			name:         "Help",
			ctx:          context.Background(),
			ui:           ui.NewNop(),
			args:         []string{"--help"},
			expectedCode: command.FlagError,
		},
		{
			name:         "DefaultName",
			ctx:          context.Background(),
			ui:           ui.NewNop(),
			args:         []string{},
			expectedCode: command.Success,
		},
		{
			name:         "WithName",
			ctx:          context.Background(),
			ui:           ui.NewNop(),
			args:         []string{"--name", "Alice"},
			expectedCode: command.Success,
		},
		{
			name:         "WithNameSingleDash",
			ctx:          context.Background(),
			ui:           ui.NewNop(),
			args:         []string{"-name=Alice"},
			expectedCode: command.Success,
		},
		{
			name:         "TimedOut",
			ctx:          expired,
			ui:           ui.NewNop(),
			args:         []string{},
			expectedCode: command.TimeoutError,
		},
		{
			name:         "Interrupted",
			ctx:          canceled,
			ui:           ui.NewNop(),
			args:         []string{},
			expectedCode: command.InterruptError,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := New(tc.ctx, tc.ui)

			code := c.Run(tc.args)

			if code != tc.expectedCode {
				t.Errorf("expected exit code %d, got %d", tc.expectedCode, code)
			}
		})
	}
}

// Package hello implements the "hello" command.
package hello

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"text/template"
	"time"

	"github.com/hashicorp/cli"
	"github.com/neatplatform/craft/flagit"
	"github.com/neatplatform/craft/ui"

	"command-line-app/internal/command"
)

const (
	timeout  = 1 * time.Second
	synopsis = `Print a greeting and welcome message`
	help     = `
  Prints a greeting for the given name, followed by a short welcome message.

  Usage:  gizmo hello [flags]

  Flags:
    -name    the name to greet (default: {{.Name}})

  Examples:
    gizmo hello
    gizmo hello --name Milad
  `
)

var (
	title    = append(ui.Style{ui.Bold}, ui.FgTrueColor(0x00AFFF)...)
	subtitle = ui.Style{ui.Faint, ui.Italic}
)

// Command is the cli.Command implementation for the "hello" command.
type Command struct {
	ctx context.Context
	ui  ui.UI

	flags struct {
		Name string `flag:"name, The name to greet"`
	}
}

// New creates a new command.
func New(ctx context.Context, u ui.UI) *Command {
	c := &Command{
		ctx: ctx,
		ui:  u,
	}

	// Default flag values
	c.flags.Name = "World"

	return c
}

// NewFactory returns a cli.CommandFactory for creating a new command.
func NewFactory(ctx context.Context, u ui.UI) cli.CommandFactory {
	return func() (cli.Command, error) {
		return New(ctx, u), nil
	}
}

// Synopsis returns a short one-line description of the command.
func (c *Command) Synopsis() string {
	return synopsis
}

// Help returns the long-form help text for the command.
func (c *Command) Help() string {
	var buf bytes.Buffer
	t := template.Must(template.New("help").Parse(help))
	_ = t.Execute(&buf, c.flags)
	return buf.String()
}

// Run parses the flags and runs the command.
func (c *Command) Run(args []string) int {
	if code := c.parse(args); code != command.Success {
		return code
	}

	return c.exec(c.ctx)
}

// parse parses the command-line flags and arguments into the command.
func (c *Command) parse(args []string) int {
	fs := flag.NewFlagSet("hello", flag.ContinueOnError)

	fs.Usage = func() {
		c.ui.Printf(c.Help())
	}

	if err := flagit.Register(fs, &c.flags, true); err != nil {
		return command.FlagError
	}

	if err := fs.Parse(args); err != nil {
		return command.FlagError
	}

	return command.Success
}

// exec implements command logic.
func (c *Command) exec(ctx context.Context) int {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Stop if the context is done.
	if err := ctx.Err(); err != nil {
		return c.done(err)
	}

	// Command implementation
	c.ui.Style(title).Printf("Hello, %s!", c.flags.Name)
	c.ui.Style(subtitle).Printf("Welcome to gizmo, a sample command-line app.")

	return command.Success
}

// done determines the cause of a context cancellation and returns the corresponding exit code.
func (c *Command) done(err error) int {
	if errors.Is(err, context.DeadlineExceeded) {
		c.ui.Printf("Timed out after %s!", timeout)
		return command.TimeoutError
	}

	c.ui.Printf("Interrupted!")
	return command.InterruptError
}

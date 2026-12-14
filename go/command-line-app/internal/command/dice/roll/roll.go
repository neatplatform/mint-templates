// Package roll implements the "dice roll" command.
package roll

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/cli"
	"github.com/neatplatform/craft/ui"

	"command-line-app/internal/command"
	"command-line-app/internal/luck"
)

const (
	timeout   = 5 * time.Second
	rollDelay = 200 * time.Millisecond
	synopsis  = `Roll one or more six-sided dice`
	help      = `
  Rolls the given number of six-sided dice and prints the result of each roll.

  Usage:  gizmo dice roll <count>

  Args:
    count    the number of dice to roll (a positive integer)

  Examples:
    gizmo dice roll 1
    gizmo dice roll 3
  `
)

// Command is the cli.Command implementation for the "dice roll" command.
type Command struct {
	ctx                  context.Context
	plain, fail, success ui.UI

	args struct {
		count int
	}
}

// New creates a new command.
func New(ctx context.Context, u ui.UI) *Command {
	c := &Command{
		ctx:     ctx,
		plain:   u,
		fail:    u.V(1).Style(ui.Style{ui.Bold, ui.FgRed}),
		success: u.V(3).Style(ui.Style{ui.Bold, ui.FgCyan}),
	}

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
	return help
}

// Run parses the args and runs the command.
func (c *Command) Run(args []string) int {
	if code := c.parse(args); code != command.Success {
		return code
	}

	return c.exec(c.ctx)
}

// parse parses the command-line flags and arguments into the command.
func (c *Command) parse(args []string) int {
	// Read and validate args
	if len(args) == 0 {
		c.plain.Printf(c.Help())
		return command.ArgError
	}

	count, err := strconv.Atoi(args[0])
	if err != nil || count <= 0 {
		c.fail.Printf("invalid count %q: must be a positive integer", args[0])
		return command.ArgError
	}

	c.args.count = count

	return command.Success
}

// exec implements command logic.
func (c *Command) exec(ctx context.Context) int {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	results := make([]string, c.args.count)

	for i := range results {
		// Stop if the context is done.
		if err := ctx.Err(); err != nil {
			return c.done(err)
		}

		// Simulate a processing time.
		time.Sleep(rollDelay)

		n, _ := luck.Between(1, 6)
		results[i] = strconv.Itoa(n)
	}

	c.success.Printf("You rolled: %s", strings.Join(results, " "))

	return command.Success
}

// done determines the cause of a context cancellation and returns the corresponding exit code.
func (c *Command) done(err error) int {
	if errors.Is(err, context.DeadlineExceeded) {
		c.fail.Printf("Timed out after %s!", timeout)
		return command.TimeoutError
	}

	c.fail.Printf("Interrupted!")
	return command.InterruptError
}

package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/hashicorp/cli"
	"github.com/neatplatform/craft/ui"

	"command-line-app/metadata"

	diceRollCmd "command-line-app/internal/command/dice/roll"
	helloCmd "command-line-app/internal/command/hello"
)

func main() {
	// Cancel the context when an interrupt or termination signal is received.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	// Restore the default signal behavior after the first signal,
	// so a second Ctrl+C terminates the app immediately.
	go func() {
		<-ctx.Done()
		stop()
	}()

	// Create dependencies
	u := ui.New(4) // Verbosity: 4

	// Create the CLI app
	app := cli.NewCLI("gizmo", metadata.String())
	app.Args = os.Args[1:]
	app.Commands = map[string]cli.CommandFactory{
		"hello":     helloCmd.NewFactory(ctx, u),
		"dice roll": diceRollCmd.NewFactory(ctx, u),
	}

	code, err := app.Run()
	if err != nil {
		u.Printf("%s", err)
	}

	// os.Exit does not run deferred functions, so stop is called explicitly.
	stop()
	os.Exit(code)
}

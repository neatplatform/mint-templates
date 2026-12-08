// Package command provides common functionality for implementing commands.
package command

const (
	// Success is the exit code when a command execution is successful.
	Success int = iota
	// GenericError is the generic exit code when something fails.
	GenericError
	// FlagError is the exit code when an undefined or invalid flag is provided to a command.
	FlagError
	// ArgError is the exit code when an argument is missing or invalid for a command.
	ArgError
	// InputError is the exit code when reading input from the user fails or the input is invalid.
	InputError
	// FileError is the exit code when reading from or writing to a file fails.
	FileError
	// TimeoutError is the exit code when a command does not finish within its timeout.
	TimeoutError
	// InterruptError is the exit code when a command is interrupted by a signal (e.g. Ctrl+C).
	// It follows the shell convention of 128 + the signal number (SIGINT = 2).
	InterruptError int = 130
)

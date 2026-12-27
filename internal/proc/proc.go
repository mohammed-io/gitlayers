// Package proc runs the one-shot git and gh programs through Laravel's process
// package. The runner is standalone (process.New), so no application scope is
// needed, and it has no default timeout: callers' contexts govern how long a
// clone, fetch or large PR read may run.
//
// The contract matches os/exec where callers depend on it. A start failure, a
// timeout or a cancelled context is an error. A non-zero exit is an *ExitError
// carrying the exit code and stderr, and the captured output is returned with
// either.
package proc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"go.laravel.com/process"
)

// runner is shared by every call. A Runner is immutable, so it is safe to use
// from many goroutines.
var runner = process.New(process.Options{}).Timeout(0)

// Options configure one invocation. Zero values mean: the current directory,
// the inherited environment, no stdin, and no streaming.
type Options struct {
	// Dir is the working directory. Empty means the current directory.
	Dir string
	// Stdin is written to the program's standard input. Nil means no input.
	Stdin []byte
	// Env holds "NAME=value" entries added to the inherited environment.
	Env []string
	// Stdout and Stderr, when set, receive the output as it is produced, in
	// addition to the Result. They are for long commands whose progress is
	// read while they run.
	Stdout io.Writer
	Stderr io.Writer
}

// Result is what a finished invocation produced, whether or not it succeeded.
type Result struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// ExitError reports a program that exited non-zero or was killed. Its message
// matches os/exec's ("exit status N"); Stderr carries the program's stderr.
type ExitError struct {
	Code   int
	Stderr []byte
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("exit status %d", e.Code)
}

// ExitCode returns the program's exit status, or -1 when it was killed.
func (e *ExitError) ExitCode() int {
	return e.Code
}

// Run executes program with args and returns its output. The program is never
// run through a shell, so untrusted arguments cannot change what runs.
func Run(ctx context.Context, program string, args []string, opts Options) (Result, error) {
	r := runner
	if opts.Dir != "" {
		r = r.Dir(opts.Dir)
	}
	if opts.Stdin != nil {
		r = r.Input(string(opts.Stdin))
	}
	for _, kv := range opts.Env {
		name, value, _ := strings.Cut(kv, "=")
		r = r.Env(name, value)
	}
	if opts.Stdout != nil {
		r = r.Stdout(opts.Stdout)
	}
	if opts.Stderr != nil {
		r = r.Stderr(opts.Stderr)
	}

	res, err := r.Run(ctx, program, args...)
	if res == nil {
		return Result{}, err
	}
	out := Result{
		Stdout:   []byte(res.Output),
		Stderr:   []byte(res.ErrorOutput),
		ExitCode: res.ExitCode,
	}
	if err != nil {
		return out, err
	}
	if res.Failed() {
		return out, &ExitError{Code: res.ExitCode, Stderr: out.Stderr}
	}
	return out, nil
}

// IsExit reports whether err is a non-zero exit, and returns it.
func IsExit(err error) (*ExitError, bool) {
	var exit *ExitError
	if errors.As(err, &exit) {
		return exit, true
	}
	return nil, false
}

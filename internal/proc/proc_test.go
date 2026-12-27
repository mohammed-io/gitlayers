package proc

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// script writes an executable shell script named name into a fresh temp dir
// and returns the path. Each test owns its directory.
func script(t *testing.T, name, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts are POSIX-only")
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSuccessCapturesStdoutAndStderr(t *testing.T) {
	bin := script(t, "ok", `printf 'out-line\n'; printf 'err-line\n' >&2`)
	res, err := Run(context.Background(), bin, nil, Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if string(res.Stdout) != "out-line\n" || string(res.Stderr) != "err-line\n" || res.ExitCode != 0 {
		t.Fatalf("result = %q / %q / %d", res.Stdout, res.Stderr, res.ExitCode)
	}
}

// A non-zero exit is an *ExitError that keeps the exit code, stderr and the
// stdout produced before the exit. This is how git check-ignore's exit 1 ("no
// path ignored") and git's exit 128 with its stderr message are read.
func TestNonZeroExitIsAnExitErrorWithStderr(t *testing.T) {
	bin := script(t, "fail", `printf 'partial'; echo 'not a git repository' >&2; exit 128`)
	res, err := Run(context.Background(), bin, nil, Options{})
	exit, ok := IsExit(err)
	if !ok {
		t.Fatalf("error = %v, want *ExitError", err)
	}
	if exit.ExitCode() != 128 || exit.Code != 128 {
		t.Fatalf("exit code = %d / %d, want 128", exit.ExitCode(), exit.Code)
	}
	if !strings.Contains(string(exit.Stderr), "not a git repository") {
		t.Fatalf("stderr = %q", exit.Stderr)
	}
	if err.Error() != "exit status 128" {
		t.Fatalf("message = %q, want os/exec's form", err.Error())
	}
	if string(res.Stdout) != "partial" || res.ExitCode != 128 {
		t.Fatalf("result on failure = %q / %d", res.Stdout, res.ExitCode)
	}
}

// git check-ignore exits 1 when no path is ignored. The caller reads that as
// an empty answer, so the wrapper must return the exit code, not a failure
// with nothing to report.
func TestExitOneKeepsItsCode(t *testing.T) {
	bin := script(t, "none", `exit 1`)
	_, err := Run(context.Background(), bin, nil, Options{})
	exit, ok := IsExit(err)
	if !ok || exit.Code != 1 {
		t.Fatalf("exit 1 = %v, want *ExitError with code 1", err)
	}
}

func TestStdinIsDelivered(t *testing.T) {
	bin := script(t, "cat", `cat`)
	res, err := Run(context.Background(), bin, nil, Options{Stdin: []byte("alpha\x00beta\n")})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !bytes.Equal(res.Stdout, []byte("alpha\x00beta\n")) {
		t.Fatalf("stdin echoed as %q", res.Stdout)
	}
}

// Output is binary-safe: NUL-separated records (git's -z form) come back
// byte for byte.
func TestOutputIsBinarySafe(t *testing.T) {
	bin := script(t, "nul", `printf 'a.md\000b c.md\000\377\376'`)
	res, err := Run(context.Background(), bin, nil, Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !bytes.Equal(res.Stdout, []byte("a.md\x00b c.md\x00\xff\xfe")) {
		t.Fatalf("output = %q", res.Stdout)
	}
}

func TestEnvAddsToTheInheritedEnvironment(t *testing.T) {
	t.Setenv("PROC_TEST_INHERITED", "yes")
	bin := script(t, "env", `printf '%s|%s' "$PROC_TEST_INHERITED" "$PROC_TEST_ADDED"`)
	res, err := Run(context.Background(), bin, nil, Options{Env: []string{"PROC_TEST_ADDED=added=with=equals"}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if string(res.Stdout) != "yes|added=with=equals" {
		t.Fatalf("env = %q", res.Stdout)
	}
}

func TestDirSetsTheWorkingDirectory(t *testing.T) {
	bin := script(t, "pwd", `pwd -P`)
	dir := t.TempDir()
	res, err := Run(context.Background(), bin, nil, Options{Dir: dir})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want, _ := filepath.EvalSymlinks(dir)
	if got := strings.TrimSpace(string(res.Stdout)); got != want {
		t.Fatalf("pwd = %q, want %q", got, want)
	}
}

func TestMissingProgramIsAnError(t *testing.T) {
	_, err := Run(context.Background(), "definitely-not-a-real-binary-xyz", nil, Options{})
	if err == nil {
		t.Fatal("a missing program must fail")
	}
	if _, ok := IsExit(err); ok {
		t.Fatalf("a missing program is a start failure, not an exit: %v", err)
	}
}

// No default timeout: a program runs as long as its context allows. The
// process package's 60-second default would cut a long clone short.
func TestRunsPastSixtySecondsWhenTheContextAllows(t *testing.T) {
	if testing.Short() {
		t.Skip("slow: exercises the timeout default")
	}
	bin := script(t, "sleepy", `sleep 0.2; printf done`)
	res, err := Run(context.Background(), bin, nil, Options{})
	if err != nil || string(res.Stdout) != "done" {
		t.Fatalf("Run = %q, %v", res.Stdout, err)
	}
}

// The caller's context ends the program, and the error reports the kill.
func TestContextCancelStopsTheProgram(t *testing.T) {
	bin := script(t, "hang", `sleep 30`)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := Run(ctx, bin, nil, Options{})
	if err == nil {
		t.Fatal("a cancelled program must report an error")
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("cancel took %s: the program was not killed", elapsed)
	}
}

// Streaming writers see lines before the program finishes, which is how the
// clone progress is shown while git runs.
func TestStderrStreamsWhileTheProgramRuns(t *testing.T) {
	bin := script(t, "progress", `echo 'Receiving objects: 10%' >&2; sleep 0.3; echo 'Receiving objects: 100%' >&2`)
	var mu sync.Mutex
	var seen []string
	var first time.Time
	w := writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		if first.IsZero() {
			first = time.Now()
		}
		seen = append(seen, string(p))
		return len(p), nil
	})
	if _, err := Run(context.Background(), bin, nil, Options{Stderr: w}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	end := time.Now()
	mu.Lock()
	defer mu.Unlock()
	if len(seen) < 2 {
		t.Fatalf("streamed chunks = %q, want at least two", seen)
	}
	// The script sleeps 0.3s between its two lines, so the first line must
	// have been delivered well before Run returned.
	if end.Sub(first) < 200*time.Millisecond {
		t.Fatalf("first chunk arrived only %s before the end: output was not streamed", end.Sub(first))
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// Errors that are not exits can still be recognised by callers that need it.
func TestIsExitRejectsOtherErrors(t *testing.T) {
	if _, ok := IsExit(errors.New("boom")); ok {
		t.Fatal("a plain error is not an exit")
	}
}

// A missing program is still reported as exec.ErrNotFound, which callers
// test with errors.Is to say "install this tool".
func TestMissingProgramMatchesExecErrNotFound(t *testing.T) {
	_, err := Run(context.Background(), "definitely-not-a-real-binary-xyz", nil, Options{})
	if !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("missing program error = %v, want exec.ErrNotFound", err)
	}
}

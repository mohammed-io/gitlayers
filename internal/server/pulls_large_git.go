package server

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// git runner for large pull request checkouts. Every command runs with LC_ALL=C
// so progress lines parse, and never prompts. Network auth comes from gh's git
// credential helper passed as a per-command -c flag: no token is read by us,
// written to a URL, a config file, or a log line.

var largePullGitAuth = []string{
	"-c", "credential.helper=",
	"-c", "credential.helper=!gh auth git-credential",
}

// errOutputTooLarge means a command wrote more stdout than its cap allows.
var errOutputTooLarge = errors.New("git output exceeded the size limit")

var largePullProgressRe = regexp.MustCompile(`^(?:remote: )?([A-Za-z][A-Za-z ]*?):\s+(\d{1,3})%(?:\s|$)`)

// parseGitProgress reads one `git --progress` line such as
// "Receiving objects:  45% (1234/2700)" or "remote: Compressing objects: 100%".
func parseGitProgress(line string) (string, int, bool) {
	m := largePullProgressRe.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return "", 0, false
	}
	pct, err := strconv.Atoi(m[2])
	if err != nil || pct > 100 {
		return "", 0, false
	}
	return m[1], pct, true
}

// splitGitLines splits on both \r (progress redraws) and \n.
func splitGitLines(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// capBuffer collects stdout up to max bytes; past that it stops the command.
type capBuffer struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (c *capBuffer) Write(p []byte) (int, error) {
	if c.max > 0 && c.buf.Len()+len(p) > c.max {
		c.over = true
		return 0, errOutputTooLarge
	}
	return c.buf.Write(p)
}

// gitSubcommand names the git verb in an error without echoing the -c helper.
func gitSubcommand(args []string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == "-c" {
			i++
			continue
		}
		if !strings.HasPrefix(args[i], "-") {
			return args[i]
		}
	}
	return "git"
}

// runLargeGit runs git in dir and returns stdout. onProgress receives each
// parsed progress line from stderr. maxOut caps stdout (0 = unlimited).
func runLargeGit(ctx context.Context, dir string, maxOut int, onProgress func(label string, pct int), args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	out := &capBuffer{max: maxOut}
	cmd.Stdout = out
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("start git: %w", err)
	}
	var last string
	sc := bufio.NewScanner(stderr)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	sc.Split(splitGitLines)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if label, pct, ok := parseGitProgress(line); ok && onProgress != nil {
			onProgress(label, pct)
		}
		last = line
	}
	// Drain anything the scanner stopped on so git never blocks on stderr.
	_, _ = io.Copy(io.Discard, stderr)
	waitErr := cmd.Wait()
	if out.over {
		return "", errOutputTooLarge
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", ctxErr
	}
	if waitErr != nil {
		msg := last
		if msg == "" {
			msg = waitErr.Error()
		}
		return "", fmt.Errorf("git %s: %s", gitSubcommand(args), msg)
	}
	return out.buf.String(), nil
}

// gitOutputTrimmed runs a quiet git command and returns trimmed stdout.
func gitOutputTrimmed(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := runLargeGit(ctx, dir, 0, nil, args...)
	return strings.TrimSpace(out), err
}

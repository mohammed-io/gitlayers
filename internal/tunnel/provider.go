package tunnel

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/mohammed-io/gitlayers/internal/proc"
)

// A Provider is one way to reach this computer from a phone: a program that
// runs in the foreground, prints its address and stops serving when it exits.
// To add one, describe it in its own file and list it in Providers.
type Provider struct {
	ID   string
	Name string
	// About says who can open the address, for the person choosing.
	About string
	// Private means only the person's own devices can open the address.
	Private     bool
	DownloadURL string
	binary      string
	// elsewhere lists paths to try when the program is not on PATH: an app
	// opened from the Dock does not get the shell's PATH.
	elsewhere []string
	// install is the command that installs it unattended, if there is one.
	install []string
	args    func(target string) []string
	reader  func() reader
}

// reader understands one provider's output.
type reader interface {
	line(string)
	// url is the public address once the tunnel is ready, or "".
	url() string
	// blocked is a reason it cannot start that waiting will not fix.
	blocked() error
	// failure explains why the program gave up, described by what.
	failure(what string) error
}

// Providers lists the supported providers, the default first.
func Providers() []Provider { return []Provider{cloudflared, tailscale} }

// Get returns the provider with this id; "" means the default.
func Get(id string) (Provider, bool) {
	for _, p := range Providers() {
		if p.ID == id || id == "" {
			return p, true
		}
	}
	return Provider{}, false
}

// ErrNotInstalled means the provider's program was not found.
var ErrNotInstalled = errors.New("the tunnel program is not installed")

// Find locates the provider's program.
func (p Provider) Find() (string, error) {
	if path, err := exec.LookPath(p.binary); err == nil {
		return path, nil
	}
	for _, path := range p.elsewhere {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, nil
		}
	}
	return "", fmt.Errorf("%s: %w", p.Name, ErrNotInstalled)
}

// InstallCommand is the command Install runs, or "" when the person has to
// install it by hand.
func (p Provider) InstallCommand() string {
	if len(p.install) == 0 {
		return ""
	}
	if _, err := exec.LookPath(p.install[0]); err != nil {
		return ""
	}
	return strings.Join(p.install, " ")
}

// Install runs InstallCommand. Call it only after the person agreed to it.
func (p Provider) Install(ctx context.Context) error {
	command := p.InstallCommand()
	if command == "" {
		return errors.New("install " + p.Name + " yourself from " + p.DownloadURL)
	}
	var out bytes.Buffer
	if _, err := proc.Run(ctx, p.install[0], p.install[1:], proc.Options{Stdout: &out, Stderr: &out}); err != nil {
		tail := strings.Split(strings.TrimSpace(out.String()), "\n")
		return fmt.Errorf("%s failed: %w\n%s", command, err, strings.Join(tail[max(0, len(tail)-4):], "\n"))
	}
	return nil
}

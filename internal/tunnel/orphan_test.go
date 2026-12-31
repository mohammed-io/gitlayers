//go:build !windows

package tunnel

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const holdTunnelEnv = "GITLAYERS_TEST_HOLD_TUNNEL"

// TestMain lets a test run this binary as a parent that holds a tunnel open
// until it is killed.
func TestMain(m *testing.M) {
	if bin := os.Getenv(holdTunnelEnv); bin != "" {
		if _, err := Start(context.Background(), cloudflared, bin, "http://127.0.0.1:1"); err != nil {
			os.Exit(1)
		}
		select {}
	}
	os.Exit(m.Run())
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// TestTunnelDiesWithAForceKilledParent covers a parent that gets no chance to
// clean up, including a program that ignores SIGTERM.
func TestTunnelDiesWithAForceKilledParent(t *testing.T) {
	cases := []struct {
		name, trap string
		// wrapped runs the program from a script that does not exec it, as
		// Tailscale's /usr/local/bin/tailscale does.
		wrapped bool
	}{
		{name: "exits on SIGTERM"},
		{name: "ignores SIGTERM", trap: "trap '' TERM\n"},
		{name: "behind a wrapper script", wrapped: true},
		{name: "behind a wrapper, ignores SIGTERM", trap: "trap '' TERM\n", wrapped: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pidFile := filepath.Join(t.TempDir(), "pid")
			bin := fake(t, tc.trap+"echo $$ > '"+pidFile+"'\n"+say(urlLine)+say(connected)+
				"i=0; while [ $i -lt 600 ]; do sleep 0.05; i=$((i+1)); done")
			if tc.wrapped {
				bin = fake(t, "'"+bin+"' \"$@\"\n:")
			}
			parent := exec.Command(os.Args[0])
			parent.Env = append(os.Environ(), holdTunnelEnv+"="+bin)
			if err := parent.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = parent.Process.Kill() }()

			var pid int
			for deadline := time.Now().Add(10 * time.Second); pid == 0; time.Sleep(20 * time.Millisecond) {
				raw, _ := os.ReadFile(pidFile)
				pid, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
				if time.Now().After(deadline) {
					t.Fatal("the tunnel program never started")
				}
			}
			time.Sleep(200 * time.Millisecond)

			if err := parent.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			_, _ = parent.Process.Wait()

			for deadline := time.Now().Add(stopGrace + 3*time.Second); alive(pid); time.Sleep(50 * time.Millisecond) {
				if time.Now().After(deadline) {
					_ = syscall.Kill(pid, syscall.SIGKILL)
					t.Fatal("the tunnel program outlived its parent")
				}
			}
		})
	}
}

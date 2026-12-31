package layergen

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// TestStopKillsDescendantsThatIgnoreSIGTERM covers both ways an agent can
// exit while leaving a child behind: it ignores SIGTERM too and is killed
// after WaitDelay, or it exits at once and only the child ignores it.
func TestStopKillsDescendantsThatIgnoreSIGTERM(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process groups are unix-only")
	}
	cases := []struct{ name, leaderTrap string }{
		{"agent ignores SIGTERM", "trap '' TERM\n"},
		{"agent exits on SIGTERM", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			heartbeat := filepath.Join(dir, "heartbeat")
			// The heartbeat loop ends by itself so a failing run leaks nothing.
			script := tc.leaderTrap +
				"(trap '' TERM; i=0; while [ $i -lt 300 ]; do echo . >> \"" + heartbeat + "\"; sleep 0.05; i=$((i+1)); done) >/dev/null 2>&1 &\n" +
				"sleep 30\n"
			agent := filepath.Join(dir, "agent.sh")
			if err := os.WriteFile(agent, []byte(script), 0o600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			conn, err := launchACP(ctx, "/bin/sh", []string{agent}, dir, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			waitForBytes(t, heartbeat)

			cancel()
			conn.stop()

			// Give an already-running write time to land, then watch.
			time.Sleep(100 * time.Millisecond)
			before := fileSize(t, heartbeat)
			time.Sleep(300 * time.Millisecond)
			if after := fileSize(t, heartbeat); after > before {
				t.Fatal("the agent's child kept running after stop")
			}
		})
	}
}

func waitForBytes(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if info, err := os.Stat(path); err == nil && info.Size() > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the agent's child never started")
}

func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

//go:build !windows

package tunnel

import (
	"io"
	"os/exec"
	"syscall"
)

// watcher runs the program and keeps reading a pipe that only this process can
// write to. When the pipe closes, because we asked it to stop or died without
// the chance to, it ends its whole process group: the program may be a wrapper
// script whose child does the work. macOS has no parent-death signal, so
// something has to stay behind to do this.
//
// "kill 0" means the watcher's own group, which command makes sure is not
// ours. TERM is ignored only after the program has started, so the program
// does not inherit that.
const watcher = `exec 3<&0
"$@" 3<&- &
child=$!
trap '' TERM
( cat <&3; kill -TERM 0; sleep 2; kill -9 0 ) >/dev/null 2>&1 &
exec 3<&-
wait $child
sleep 0.5
kill -9 0`

func command(bin string, args []string) *exec.Cmd {
	cmd := exec.Command("/bin/sh", append([]string{"-c", watcher, "tunnel-watcher", bin}, args...)...)
	// Its own group: a signal to ours must not take the watcher with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

func hold(cmd *exec.Cmd) (io.Closer, error) { return cmd.StdinPipe() }

func (t *Tunnel) end() { _ = t.held.Close() }

func kill(cmd *exec.Cmd) { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }

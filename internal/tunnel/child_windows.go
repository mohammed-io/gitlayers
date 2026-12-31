package tunnel

import (
	"io"
	"os/exec"
)

// Windows runs the program directly. It is not ended if this process is
// force-killed: that needs a job object, which is not wired up.
func command(bin string, args []string) *exec.Cmd { return exec.Command(bin, args...) }

func hold(*exec.Cmd) (io.Closer, error) { return nil, nil }

func (t *Tunnel) end() { _ = t.cmd.Process.Kill() }

func kill(cmd *exec.Cmd) { _ = cmd.Process.Kill() }

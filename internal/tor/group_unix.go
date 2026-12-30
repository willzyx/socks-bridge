//go:build unix

package tor

import (
	"os/exec"
	"syscall"
)

// startGroup is needed here only for tests: the service runs on Windows.
func startGroup(cmd *exec.Cmd) (kill func(), err error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	pid := cmd.Process.Pid
	return func() { syscall.Kill(-pid, syscall.SIGKILL) }, nil
}

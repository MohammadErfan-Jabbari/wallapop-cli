//go:build windows

package sink

import "os/exec"

func configureExecCmd(cmd *exec.Cmd) {
	cmd.WaitDelay = execWaitDelay
}

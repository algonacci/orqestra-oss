//go:build !windows

package agent

import "os/exec"

func configureAgentCommand(cmd *exec.Cmd) {}

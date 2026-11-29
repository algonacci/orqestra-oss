package agent

import (
	"context"
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"
)

func TestAgentCommandsDoNotOpenConsoleWindows(t *testing.T) {
	for _, cmd := range []*exec.Cmd{
		newAgentCommand("orq-missing-test-agent", "--version"),
		newAgentCommandContext(context.Background(), "orq-missing-test-agent", "--version"),
	} {
		if cmd.SysProcAttr == nil || !cmd.SysProcAttr.HideWindow || cmd.SysProcAttr.CreationFlags&windows.CREATE_NO_WINDOW == 0 {
			t.Fatalf("agent command can open a console: %+v", cmd.SysProcAttr)
		}
	}
}

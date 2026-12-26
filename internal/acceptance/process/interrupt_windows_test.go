package process

import (
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"
)

func TestConfigureProcessWindows(t *testing.T) {
	command := &exec.Cmd{}

	configureProcess(command)

	if command.SysProcAttr == nil {
		t.Fatal("missing Windows process creation attributes")
	}

	flags := command.SysProcAttr.CreationFlags

	if flags&windows.CREATE_NEW_PROCESS_GROUP == 0 {
		t.Fatal("missing isolated Windows process group")
	}

	if flags&(windows.CREATE_NEW_CONSOLE|
		windows.DETACHED_PROCESS|
		windows.CREATE_NO_WINDOW) != 0 {
		t.Fatal("process must retain the parent console")
	}
}

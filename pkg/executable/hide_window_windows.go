//go:build windows

package executable

import (
	"os/exec"
	"syscall"
)

const createNoWindow uint32 = 0x08000000

// HideWindow configures a child process so Windows does not pop up a console
// window when a GUI parent spawns console tools such as ffmpeg or ffprobe.
func HideWindow(cmd *exec.Cmd) *exec.Cmd {
	if cmd == nil {
		return nil
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= createNoWindow
	return cmd
}

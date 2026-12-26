//go:build windows

package executable

import (
	"os/exec"
	"syscall"
	"testing"
)

func TestHideWindowWindows(t *testing.T) {
	cmd := HideWindow(exec.Command("cmd.exe", "/c", "echo", "hi"))
	if cmd.SysProcAttr == nil {
		t.Fatal("SysProcAttr is nil")
	}
	if !cmd.SysProcAttr.HideWindow {
		t.Fatal("HideWindow is false, want true")
	}
	if cmd.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Fatalf("CreationFlags = %#x, want CREATE_NO_WINDOW bit set", cmd.SysProcAttr.CreationFlags)
	}

	existing := exec.Command("cmd.exe")
	existing.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000200}
	HideWindow(existing)
	if existing.SysProcAttr.CreationFlags&(0x00000200|createNoWindow) != (0x00000200 | createNoWindow) {
		t.Fatalf("CreationFlags = %#x, want existing flag preserved", existing.SysProcAttr.CreationFlags)
	}

	wrapped := Command("ffmpeg", "-version")
	if wrapped.SysProcAttr == nil || !wrapped.SysProcAttr.HideWindow || wrapped.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Fatalf("Command() did not apply HideWindow: %+v", wrapped.SysProcAttr)
	}
}

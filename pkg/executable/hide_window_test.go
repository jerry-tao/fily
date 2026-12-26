package executable

import (
	"os/exec"
	"testing"
)

func TestHideWindowNilAndReturn(t *testing.T) {
	if got := HideWindow(nil); got != nil {
		t.Fatalf("HideWindow(nil) = %v, want nil", got)
	}
	cmd := exec.Command("echo", "hello")
	if got := HideWindow(cmd); got != cmd {
		t.Fatalf("HideWindow(cmd) returned different *exec.Cmd")
	}
}

package pkg

import (
	"os"
	"strings"
	"testing"

	"github.com/jerry-tao/fily/pkg/log"
)

func TestPrintVersionOutputsCorrectVersion(t *testing.T) {
	expected := "Version: 0.0.1"
	output := captureOutput(PrintVersion)
	if !strings.Contains(output, expected) {
		t.Errorf("expected %q, got %q", expected, output)
	}
}

func captureOutput(f func()) string {
	file, err := os.Create("test.txt")
	if err != nil {
		return ""
	}
	defer func() {
		os.RemoveAll("test.txt")
	}()
	log.SetOutput(file)
	f()
	file.Close()
	o, err := os.ReadFile("test.txt")
	if err != nil {
		return ""
	}
	return string(o)
}

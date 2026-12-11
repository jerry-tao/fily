package executable

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCheckPathNotFound(t *testing.T) {
	err := Check(t.Name())
	if err == nil {
		t.Errorf("expected error when binary not found")
	}
}

func TestCheckBinaryFound(t *testing.T) {
	// Create a dummy binary file for testing
	err := prepareCommand(t.Name(), "example")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	defer clean(t.Name())
	Register("example")

	err = Check(t.Name())
	if err != nil {
		t.Errorf("unexpected error: %v,path: %v", err, os.Getenv("PATH"))
	}
}

func TestCheckBinaryNoRegister(t *testing.T) {
	err := prepareCommand(t.Name(), "example")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	defer clean(t.Name())
	Register("example")

	err = Check(t.Name())
	if err != nil {
		t.Errorf("unexpected error: %v,path: %v", err, os.Getenv("PATH"))
	}

	c := Command("notset", "arg1", "arg2")
	if c != nil {
		t.Errorf("expected error when command not found")
	}
}

func TestCheckBinaryNotFound(t *testing.T) {
	// Create a dummy binary file for testing
	err := prepareCommand(t.Name(), "example")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	defer clean(t.Name())
	Register("example")
	Register("noprepared")

	err = Check(t.Name())
	if err == nil {
		t.Errorf("expected error when binary not found")
	}
}

func TestCommandReturnsExecCmd(t *testing.T) {
	commandMap = map[string]string{}
	err := prepareCommand(t.Name(), "example")
	defer clean(t.Name())
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	Register("example")
	err = Check(t.Name())
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	cmd := Command("example", "arg1", "arg2")
	err = cmd.Run()
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	cp, err := commandPath(t.Name(), "example")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if cmd.Path != cp {
		t.Errorf("expected command path to be '%s', got %s", cp, cmd.Path)
	}
	if len(cmd.Args) != 3 || cmd.Args[1] != "arg1" || cmd.Args[2] != "arg2" {
		t.Errorf("unexpected command arguments: %v", cmd.Args)
	}
}

func TestAppendPathAddsSubdirectoriesToPath(t *testing.T) {
	base := "./testdir"
	err := os.Mkdir(base, 0o755)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	defer os.RemoveAll(base)
	err = os.Mkdir(filepath.Join(base, "subdir"), 0o755)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	err = appendPath(base)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	expectedPath := filepath.Join(base, "subdir")
	if !containsPath(expectedPath) {
		t.Errorf("expected PATH to contain %s", expectedPath)
	}
}

func containsPath(subdir string) bool {
	path := os.Getenv("PATH")
	for _, p := range filepath.SplitList(path) {
		if p == subdir {
			return true
		}
	}
	return false
}

func prepareCommand(name, command string) error {
	err := os.Mkdir(name, 0o755)
	if err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		command = command + ".bat"
	}
	f, err := os.OpenFile(filepath.Join(name, command), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	defer f.Close()

	if runtime.GOOS == "windows" {
		_, err = f.Write([]byte("@echo off\n"))
		if err != nil {
			return err
		}
		_, err = f.Write([]byte("echo Hello, World!\n"))
		if err != nil {
			return err
		}
	} else {
		_, err = f.Write([]byte("#!/bin/sh\n"))
		if err != nil {
			return err
		}
		_, err = f.Write([]byte("echo 'Hello, World!'\n"))
		if err != nil {
			return err
		}
	}

	return err
}
func clean(path string) {
	_ = os.RemoveAll(path)
}

func commandPath(name, command string) (string, error) {
	if runtime.GOOS == "windows" {
		command = command + ".bat"
	}
	return filepath.Abs(filepath.Join(name, command))
}

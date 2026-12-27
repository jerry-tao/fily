package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jerry-tao/fily/pkg"
)

func printVersion() { pkg.PrintVersion() }

func systemLocale() string {
	locale, err := exec.Command("/usr/bin/defaults", "read", "-g", "AppleLocale").Output()
	if err == nil && bytes.HasPrefix(locale, []byte("en")) {
		return "en"
	}
	return "zh-CN"
}

func dataDir() (string, error) {
	base, err := os.UserConfigDir()
	return filepath.Join(base, "Fily"), err
}

func resourceDir(exe string) string {
	return filepath.Join(filepath.Dir(exe), "..", "Resources")
}

func openWorkspace(url string) error { return exec.Command("/usr/bin/open", url).Run() }

func showError(err error) {
	fmt.Fprintln(os.Stderr, err)
	_ = exec.Command("/usr/bin/osascript", "-e", "on run argv", "-e",
		`display alert "Fily" message (item 1 of argv) as warning`, "-e", "end run", "--", err.Error()).Run()
}

func showInfo(message string) {
	_ = exec.Command("/usr/bin/osascript", "-e", "on run argv", "-e",
		`display alert "Fily" message (item 1 of argv) as informational`, "-e", "end run", "--", message).Run()
}

func confirmAction(message string) bool {
	err := exec.Command("/usr/bin/osascript", "-e", "on run argv", "-e",
		`display dialog (item 1 of argv) with title "Fily" buttons {"Cancel", "OK"} default button "Cancel"`,
		"-e", "end run", "--", message).Run()
	return err == nil
}

func chooseFolder(prompt string) (string, bool, error) {
	out, err := exec.Command("/usr/bin/osascript", "-e", "on run argv", "-e",
		`POSIX path of (choose folder with prompt (item 1 of argv))`, "-e", "end run", "--", prompt).Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return "", false, nil
		}
		return "", false, err
	}
	chosen := strings.TrimSpace(string(out))
	if chosen == "" {
		return "", false, nil
	}
	return filepath.Clean(chosen), true, nil
}

func agentPath() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", "com.jerrytao.fily.plist"), err
}

func loginEnabled(exe string) (bool, error) {
	path, err := agentPath()
	if err != nil {
		return false, err
	}
	_, err = os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func setLogin(exe string, enable bool) error {
	path, err := agentPath()
	if err != nil {
		return err
	}
	if !enable {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	var escaped bytes.Buffer
	if err := xml.EscapeText(&escaped, []byte(exe)); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".fily-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = fmt.Fprintf(f, `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>Label</key><string>com.jerrytao.fily</string>
<key>ProgramArguments</key><array><string>%s</string><string>--login</string></array>
<key>RunAtLoad</key><true/>
</dict></plist>
`, escaped.String())
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

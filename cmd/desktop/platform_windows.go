package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"github.com/jerry-tao/fily/pkg"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func printVersion() {
	if _, err := windows.GetFileType(windows.Handle(os.Stdout.Fd())); err == nil {
		pkg.PrintVersion()
		return
	}
	// The GUI subsystem may start without stdout when invoked from a terminal.
	windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole").Call(uintptr(^uint32(0)))
	console, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer console.Close()
	fmt.Fprintln(console, pkg.VersionString())
}

func systemLocale() string {
	id, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage").Call()
	if id&0x3ff == 0x09 { // PRIMARYLANGID, LANG_ENGLISH
		return "en"
	}
	return "zh-CN"
}

func dataDir() (string, error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		if systemLocale() == "en" {
			return "", errors.New("Local application data folder not found")
		}
		return "", errors.New("未找到本地应用数据目录")
	}
	return filepath.Join(base, "Fily", "Data"), nil
}

func resourceDir(exe string) string { return filepath.Dir(exe) }

func openWorkspace(url string) error {
	target, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, target, nil, nil, windows.SW_SHOWNORMAL)
}

func showError(err error) {
	message, _ := windows.UTF16PtrFromString(err.Error())
	title, _ := windows.UTF16PtrFromString("Fily")
	_, _, _ = windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW").Call(0,
		uintptr(unsafe.Pointer(message)), uintptr(unsafe.Pointer(title)), 0x30)
}

func loginEnabled(exe string) (bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer key.Close()
	value, _, err := key.GetStringValue("Fily")
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	return value == windows.ComposeCommandLine([]string{exe, "--login"}), err
}

func setLogin(exe string, enable bool) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if enable {
		return key.SetStringValue("Fily", windows.ComposeCommandLine([]string{exe, "--login"}))
	}
	err = key.DeleteValue("Fily")
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}

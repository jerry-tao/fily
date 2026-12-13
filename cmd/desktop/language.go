//go:build darwin || windows

package main

import (
	"os"
	"path/filepath"
	"strings"
)

type trayLabels struct {
	open, login, quit, switchLanguage string
	starting, useTray, loadFailed     string
}

var trayLanguages = map[string]trayLabels{
	"zh-CN": {
		open: "打开工作空间", login: "登录时自动启动", quit: "退出 Fily", switchLanguage: "English",
		starting: "Fily 正在启动，请稍后从托盘打开工作空间。",
		useTray:  "请从 Fily 托盘菜单打开工作空间。", loadFailed: "无法加载工作空间",
	},
	"en": {
		open: "Open workspace", login: "Start at login", quit: "Quit Fily", switchLanguage: "简体中文",
		starting: "Fily is starting. Open the workspace from the tray in a moment.",
		useTray:  "Open the workspace from the Fily tray menu.", loadFailed: "Couldn’t load the workspace",
	},
}

func trayLocale(root string) string {
	data, err := os.ReadFile(filepath.Join(root, "tray.language"))
	if locale := strings.TrimSpace(string(data)); err == nil {
		if _, ok := trayLanguages[locale]; ok {
			return locale
		}
	}
	return systemLocale()
}

func switchTrayLocale(root, current string) (string, error) {
	next := "en"
	if current == "en" {
		next = "zh-CN"
	}
	if err := os.WriteFile(filepath.Join(root, "tray.language"), []byte(next), 0600); err != nil {
		return current, err
	}
	return next, nil
}

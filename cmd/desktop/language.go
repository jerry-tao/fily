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
	openFailed, unavailable           string
}

var trayLanguages = map[string]trayLabels{
	"zh-CN": {
		open: "打开工作空间", login: "登录时自动启动", quit: "退出 Fily", switchLanguage: "English",
		starting: "Fily 正在启动，请稍后从托盘打开工作空间。",
		useTray:  "请从 Fily 托盘菜单打开工作空间。", loadFailed: "无法加载工作空间",
		openFailed:  "无法自动打开浏览器。请在浏览器中打开 %s",
		unavailable: "无法监听 %s。临时本机地址为 %s。请检查 IP 和端口，或在「设置 → 监听地址」中修改。",
	},
	"en": {
		open: "Open workspace", login: "Start at login", quit: "Quit Fily", switchLanguage: "简体中文",
		starting: "Fily is starting. Open the workspace from the tray in a moment.",
		useTray:  "Open the workspace from the Fily tray menu.", loadFailed: "Couldn’t load the workspace",
		openFailed:  "Couldn’t open the browser. Open %s in your browser.",
		unavailable: "Couldn’t listen on %s. Temporarily using %s on this computer. Check the IP and port or change them in Settings → Listen address.",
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

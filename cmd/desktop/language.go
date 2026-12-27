//go:build darwin || windows

package main

import (
	"os"
	"path/filepath"
	"strings"
)

type trayLabels struct {
	open, login, quit, switchLanguage string
	allowedFolders, addFolder         string
	starting, useTray, loadFailed     string
	openFailed, unavailable           string
	chooseFirstTitle                  string
	chooseFirstMessage                string
	chooseAddTitle                    string
	confirmRemove                     string
	cannotRemoveLast                  string
	invalidFolder                     string
	alreadyAllowed                    string
	removeTooltip                     string
}

var trayLanguages = map[string]trayLabels{
	"zh-CN": {
		open: "打开工作空间", login: "登录时自动启动", quit: "退出 Fily", switchLanguage: "English",
		allowedFolders: "允许访问的目录", addFolder: "添加目录…",
		starting: "Fily 正在启动，请稍后从托盘打开工作空间。",
		useTray:  "请从 Fily 托盘菜单打开工作空间。", loadFailed: "无法加载工作空间",
		openFailed:         "无法自动打开浏览器。请在浏览器中打开 %s",
		unavailable:        "无法监听 %s。临时本机地址为 %s。请检查 IP 和端口，或在「设置 → 监听地址」中修改。",
		chooseFirstTitle:   "选择允许 Fily 访问的目录",
		chooseFirstMessage: "为了保护您电脑上的其他文件，Fily 只能访问您手动授权的目录。\n\n请先选择一个目录（之后可随时在托盘右键菜单中增删）。",
		chooseAddTitle:     "添加允许 Fily 访问的目录",
		confirmRemove:      "确定要将以下目录从允许访问白名单中移除吗？\n\n%s\n\n移除后，该目录下的存储桶将无法被 Fily 访问。",
		cannotRemoveLast:   "至少需要保留一个允许访问的目录。请先添加其他目录，再移除此目录。",
		invalidFolder:      "此目录不能加入白名单（不能选择系统目录或 Fily 应用数据目录）。请选择其他数据目录。",
		alreadyAllowed:     "该目录已在允许访问白名单中。",
		removeTooltip:      "点击从允许访问白名单中移除",
	},
	"en": {
		open: "Open workspace", login: "Start at login", quit: "Quit Fily", switchLanguage: "简体中文",
		allowedFolders: "Allowed folders", addFolder: "Add folder…",
		starting: "Fily is starting. Open the workspace from the tray in a moment.",
		useTray:  "Open the workspace from the Fily tray menu.", loadFailed: "Couldn’t load the workspace",
		openFailed:         "Couldn’t open the browser. Open %s in your browser.",
		unavailable:        "Couldn’t listen on %s. Temporarily using %s on this computer. Check the IP and port or change them in Settings → Listen address.",
		chooseFirstTitle:   "Choose a folder Fily can access",
		chooseFirstMessage: "To protect your other files, Fily can only access folders you authorize.\n\nChoose a folder to get started. You can edit this list anytime from the tray menu.",
		chooseAddTitle:     "Add an allowed folder for Fily",
		confirmRemove:      "Remove this folder from Fily’s allowed list?\n\n%s\n\nBuckets inside this folder will no longer be accessible.",
		cannotRemoveLast:   "At least one allowed folder must remain. Add another folder before removing this one.",
		invalidFolder:      "This folder cannot be allowed (system folders and Fily’s own data folder are not permitted). Choose another folder.",
		alreadyAllowed:     "This folder is already in the allowed list.",
		removeTooltip:      "Click to remove from allowed folders",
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

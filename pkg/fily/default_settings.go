package fily

import (
	"github.com/jerry-tao/fily/pkg/cron"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/jerry-tao/fily/pkg/settings"
)

var defaultSettings = map[string]*settings.Setting{
	"General": {
		Version: 2,
		Upgrade: func(old *settings.Setting) {
			// Legacy installations persisted defaults like explicit choices.
			// Only replace the old hourly preset once, leaving custom times alone.
			for _, item := range old.Items {
				if old.Version < 2 && item.Key == "default_check_interval" && item.Value == "0 * * * *" {
					item.Value = cron.Midnight
				}
			}
		},
		Group:       "General",
		Order:       0,
		Description: "一般设定",
		Items: []*settings.SettingItem{
			{
				Name:  "计算所有文件的完整哈希",
				Key:   "hash_all_files",
				Type:  settings.SettingTypeBool,
				Value: false,
			},
			{
				Name:  "检查间隔",
				Key:   "default_check_interval",
				Type:  settings.SettingTypeCron,
				Value: cron.Midnight,
			},
			{
				Name: "日志等级",
				Key:  "log_level",
				Type: settings.SettingTypeSelect,
				Options: []map[string]any{
					{
						"Error": log.LevelError,
					},
					{
						"Warn": log.LevelWarn,
					},
					{
						"Info": log.LevelInfo,
					},
					{
						"Debug": log.LevelDebug,
					},
				},
				Value: log.LevelInfo,
			},
			{
				Name:  "审计日志",
				Key:   "audit_log",
				Type:  settings.SettingTypeBool,
				Value: false,
			},
		},
	},
	"Sync": {
		Version:     1,
		Hidden:      true,
		Group:       "Sync",
		Description: "同步设定",
		Items: []*settings.SettingItem{
			{
				Name:        "同步间隔",
				Key:         "sync_interval",
				Type:        settings.SettingTypeCron,
				Value:       "0 0 * * *",
				Description: "同步间隔",
			},
			{
				Name:        "Key",
				Key:         "key",
				Type:        settings.SettingTypeString,
				Value:       "",
				Description: "Key",
			},
			{
				Name:        "Secret",
				Key:         "secret",
				Type:        settings.SettingTypeString,
				Value:       "",
				Description: "Secret",
			},
		},
	},
	"Duplicates": {
		Version: 2, Group: "Duplicates", Description: "重复文件检测",
		Items: []*settings.SettingItem{
			{Name: "启用检测", Key: "enabled", Type: settings.SettingTypeBool, Value: true},
			{Name: "同时检测相似图片", Key: "similar_images", Type: settings.SettingTypeBool, Value: false},
			{Name: "检测时间", Key: "schedule", Type: settings.SettingTypeCron, Value: "0 2 * * *"},
		},
	},
	"Advanced": {
		Version:     1,
		Order:       settings.MaxOrder,
		Group:       "Advanced",
		Description: "高级设定，请谨慎修改",
		Items: []*settings.SettingItem{
			{
				Name:        "PProf",
				Key:         "pprof_enable",
				Type:        settings.SettingTypeBool,
				Value:       false,
				Description: "启用PProf",
			},
			{
				Name:        "PProf地址",
				Key:         "pprof_addr",
				Type:        settings.SettingTypeString,
				Value:       "127.0.0.1:6060",
				Description: "PProf地址",
			},
		},
	},
}

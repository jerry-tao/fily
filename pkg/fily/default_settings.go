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
	"S3": {
		Version:     1,
		Group:       "S3",
		Description: "S3 兼容接口",
		Items: []*settings.SettingItem{
			{
				Name:        "启用 S3 接口",
				Key:         "enabled",
				Type:        settings.SettingTypeBool,
				Value:       false,
				Description: "启用独立端口的 S3 兼容对象存储接口",
			},
			{
				Name:        "S3 监听地址",
				Key:         "listen_addr",
				Type:        settings.SettingTypeString,
				Value:       "127.0.0.1:9000",
				Description: "S3 服务监听地址（例如 127.0.0.1:9000 或 0.0.0.0:9000）",
			},
			{
				Name:        "CORS 允许来源",
				Key:         "cors_origins",
				Type:        settings.SettingTypeString,
				Value:       "*",
				Description: "允许跨域访问的来源，逗号分隔，* 表示允许全部来源",
			},
		},
	},
	"Scraper": {
		Version:     5,
		Group:       "Scraper",
		Description: "刮削与网络代理",
		Items: []*settings.SettingItem{
			{
				Name:        "网络代理地址",
				Key:         "proxy_url",
				Type:        settings.SettingTypeString,
				Value:       "",
				Description: "可选，刮削元数据、歌词与封面时使用的 HTTP/SOCKS5 代理（如 http://127.0.0.1:7897），留空则直连或使用环境变量",
			},
			{
				Name:        "停用的刮削源",
				Key:         "disabled_providers",
				Type:        settings.SettingTypeString,
				Value:       "",
				Description: "已停用的刮削源 ID，以逗号分隔",
			},
			{
				Name:        "TMDB API Key",
				Key:         "tmdb_api_key",
				Type:        settings.SettingTypeString,
				Value:       "",
				Description: "可选，用于电影与剧集手动刮削的 TMDB v3 API Key 或 v4 Read Access Token；留空时将自动使用内置默认 Key（如有），填写后优先使用自定义配置",
			},
			{
				Name:        "ASSRT Token",
				Key:         "assrt_token",
				Type:        settings.SettingTypeString,
				Value:       "",
				Description: "用于搜索和下载 ASSRT 字幕",
			},
			{
				Name:        "OpenSubtitles API Key",
				Key:         "opensubtitles_api_key",
				Type:        settings.SettingTypeString,
				Value:       "",
				Description: "用于搜索和下载 OpenSubtitles.com 字幕",
			},
			{
				Name:        "影视刮削语言",
				Key:         "tmdb_language",
				Type:        settings.SettingTypeString,
				Value:       "zh-CN",
				Description: "刮削电影与剧集元数据时的首选语言（如 zh-CN、zh-TW、en-US、ja-JP）",
			},
			{
				Name:        "影视自动刮削",
				Key:         "auto_scrape_media",
				Type:        settings.SettingTypeBool,
				Value:       true,
				Description: "新增且无本地 NFO 的电影与剧集在扫描后自动增量刮削，多候选条目保留待确认",
			},
			{
				Name:        "音乐自动刮削",
				Key:         "auto_scrape_music",
				Type:        settings.SettingTypeBool,
				Value:       true,
				Description: "新增且缺少标签或封面的音乐在扫描后自动增量刮削，多候选条目保留待确认",
			},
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

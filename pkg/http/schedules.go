package http

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jerry-tao/fily/pkg/cron"
	"github.com/jerry-tao/fily/pkg/settings"
)

// Expose only schedule fields to the web workspace. Other settings include backup credentials.
var scheduleKeys = map[string]struct{ group, key string }{
	"indexBucket":      {"General", "default_check_interval"},
	"detectDuplicates": {"Duplicates", "schedule"},
	"syncBucket":       {"Sync", "sync_interval"},
}

func (s *APIService) schedules(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		groups, err := s.impl.GetSettings()
		if err != nil {
			ErrorResponse(err, w)
			return
		}
		result := make(map[string]any)
		for _, setting := range groups {
			if setting.Group == "General" {
				result["hashAllFiles"] = setting.Bool("hash_all_files")
				result["auditLog"] = setting.Bool("audit_log")
			}
			if setting.Group == "Duplicates" {
				result["duplicatesEnabled"] = setting.Bool("enabled")
				result["similarImages"] = setting.Bool("similar_images")
			}
			for name, field := range scheduleKeys {
				if setting.Group == field.group {
					result[name] = setting.String(field.key)
				}
			}
		}
		JSONResponse(result, w)
		return
	}
	var input struct {
		Task, Schedule string
		Enabled        *bool
		HashAllFiles   *bool
		AuditLog       *bool
		SimilarImages  *bool
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	field, ok := scheduleKeys[input.Task]
	spec := strings.Join(strings.Fields(input.Schedule), " ")
	if !ok || spec == "" || (!strings.Contains(spec, " ") && strings.Contains(spec, "TZ=")) || cron.ValidateSpec(spec) != nil {
		ErrorResponse(ErrInvalidParam, w)
		return
	}
	items := []*settings.SettingItem{{Key: field.key, Value: spec}}
	if input.Task == "indexBucket" && input.HashAllFiles != nil {
		items = append(items, &settings.SettingItem{Key: "hash_all_files", Value: *input.HashAllFiles})
	}
	if input.Task == "indexBucket" && input.AuditLog != nil {
		items = append(items, &settings.SettingItem{Key: "audit_log", Value: *input.AuditLog})
	}
	if input.Task == "detectDuplicates" && input.Enabled != nil {
		items = append(items, &settings.SettingItem{Key: "enabled", Value: *input.Enabled})
	}
	if input.Task == "detectDuplicates" && input.SimilarImages != nil {
		items = append(items, &settings.SettingItem{Key: "similar_images", Value: *input.SimilarImages})
	}
	err := s.impl.UpdateSetting(&settings.Setting{
		Group: field.group,
		Items: items,
	})
	if err != nil {
		ErrorResponse(err, w)
		return
	}
	JSONResponse(map[string]string{"schedule": spec}, w)
}

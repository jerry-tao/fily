package settings

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"

	"github.com/jerry-tao/fily/pkg/cron"
	"github.com/jerry-tao/fily/pkg/eventbus"
	bolt "go.etcd.io/bbolt"
)

var (
	ErrSettingNotFound = errors.New("setting not found")
	ErrNameRequired    = errors.New("name is required")
	ErrKeyRequired     = errors.New("key is required")
	ErrTypeRequired    = errors.New("type is required")
)

var db *bolt.DB

const (
	dbname         = "settings.db"
	settingsBucket = "settings"
)

type SettingType string

const (
	MaxOrder = 9999
)

const (
	SettingTypeString = "string"
	SettingTypeInt    = "int"
	SettingTypeBool   = "bool"
	SettingTypeSelect = "select"
	SettingTypeList   = "list"
	SettingTypeCron   = "cron" // A cron expression
)

type Setting struct {
	Version     int                `json:"version,omitempty"`
	Upgrade     func(old *Setting) `json:"-"`
	Group       string             `json:"group"`
	Order       int                `json:"order"` // Order is the order of the setting group
	Description string             `json:"description"`
	Items       []*SettingItem     `json:"items"`
	Hidden      bool               `json:"hidden"` // Hidden will
}

func (s *Setting) Int(key string) int {
	for _, item := range s.Items {
		if item.Key == key {
			// int is a little special, after json unmarshal and marshal it will become float64.
			// TODO consider use more strict type in the future
			// JSON marshals int as float64, so we need to convert it back to int
			// consider drop json, use other proto.
			if v, ok := item.Value.(float64); ok {
				return int(v)
			}
		}
	}

	return 0
}

func (s *Setting) Bool(key string) bool {
	for _, item := range s.Items {
		if item.Key == key {
			if v, ok := item.Value.(bool); ok {
				return v
			}
		}
	}

	return false
}

func (s *Setting) ListInt(key string) []int {
	var result []int
	for _, item := range s.Items {
		if item.Key == key {
			if values, ok := item.Value.([]interface{}); ok {
				for _, value := range values {
					switch v := value.(type) {
					case int:
						result = append(result, v)
					case float64:
						result = append(result, int(v))
					case string:
						value, _ := strconv.Atoi(v)
						result = append(result, value)
					default:
						return result
					}
				}
			}
		}
	}

	return result
}

func (s *Setting) String(key string) string {
	for _, item := range s.Items {
		if item.Key == key {
			if v, ok := item.Value.(string); ok {
				return v
			}
		}
	}

	return ""
}

func (s *Setting) Validate() error {
	for _, item := range s.Items {
		if item.Name == "" {
			return ErrNameRequired
		}

		if item.Key == "" {
			return ErrKeyRequired
		}

		if item.Type == "" {
			return ErrTypeRequired
		}

		v, err := resolveValue(item.Type, item.Value)
		if err != nil {
			return err
		}

		item.Value = v
	}

	return nil
}

type SettingItem struct {
	Name        string           `json:"name"`
	Key         string           `json:"key"`
	Type        SettingType      `json:"type"`
	Options     []map[string]any `json:"options"`
	APIOptions  string           `json:"apiOptions"`
	Value       any              `json:"value"`
	Description string           `json:"description"`
}

func Register(setting Setting) error {
	// Preserve the defaults when merging values from an existing data directory.
	setting.Items = slices.Clone(setting.Items)
	for i, item := range setting.Items {
		copy := *item
		setting.Items[i] = &copy
	}
	err := setting.Validate()
	if err != nil {
		return err
	}

	return db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(settingsBucket))
		old := bucket.Get([]byte(setting.Group))
		if len(old) != 0 {
			var oldSetting Setting
			err = json.Unmarshal(old, &oldSetting)
			if err != nil {
				return err
			}

			// Older databases omitted the version and decode as version zero.
			if setting.Upgrade != nil && oldSetting.Version < setting.Version {
				setting.Upgrade(&oldSetting)
			}
			for _, item := range setting.Items {
				for _, oldItem := range oldSetting.Items {
					if item.Key == oldItem.Key {
						item.Value = oldItem.Value
					}
				}
			}
		}
		raw, err := json.Marshal(setting)
		if err != nil {
			return err
		}

		return bucket.Put([]byte(setting.Group), raw)
	})
}

func DeInit() error {
	return db.Close()
}

func Initialize(path string) error {
	var err error
	db, err = bolt.Open(filepath.Join(path, dbname), os.ModePerm, nil)
	if err != nil {
		return err
	}
	tx, err := db.Begin(true)
	if err != nil {
		return err
	}
	// defer tx.Rollback()
	settingBucket := tx.Bucket([]byte(settingsBucket))
	if settingBucket == nil {
		_, err = tx.CreateBucket([]byte(settingsBucket))
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}

func Get(group string) (*Setting, error) {
	var setting Setting
	err := db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(settingsBucket))
		v := b.Get([]byte(group))
		if v == nil {
			return ErrSettingNotFound
		}

		return json.Unmarshal(v, &setting)
	})

	return &setting, err
}

func All() []Setting {
	settings := make([]Setting, 0)
	err := db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(settingsBucket))

		return b.ForEach(func(k, v []byte) error {
			var setting Setting
			if err := json.Unmarshal(v, &setting); err != nil {
				return err
			}

			settings = append(settings, setting)

			return nil
		})
	})
	if err != nil {
		return nil
	}

	sort.Slice(settings, func(i, j int) bool {
		if settings[i].Order == settings[j].Order {
			return settings[i].Group < settings[j].Group
		}

		return settings[i].Order < settings[j].Order
	})

	return settings
}

var (
	ErrInvalidValue       = errors.New("invalid value")
	ErrInvalidSettingType = errors.New("invalid setting type")
)

func Update(setting *Setting) error {
	return editSetting(setting.Group, func(existSetting *Setting) (bool, error) {
		for _, i := range setting.Items {
			for _, item := range existSetting.Items {
				if item.Key == i.Key {
					var err error
					item.Value, err = resolveValue(item.Type, i.Value)
					if err != nil {
						return false, err
					}
				}
			}
		}

		return true, nil
	})
}

// FilterListInt removes obsolete IDs without overwriting concurrent setting changes.
func FilterListInt(group, key string, keep func(int) bool) error {
	return UpdateListInt(group, key, func(ids []int) ([]int, error) {
		return slices.DeleteFunc(ids, func(id int) bool { return !keep(id) }), nil
	})
}

// UpdateListInt applies a change against the latest stored list in one transaction.
func UpdateListInt(group, key string, update func([]int) ([]int, error)) error {
	return editSetting(group, func(setting *Setting) (bool, error) {
		for _, item := range setting.Items {
			if item.Key == key && item.Type == SettingTypeList {
				before := setting.ListInt(key)
				after, err := update(slices.Clone(before))
				if err != nil || slices.Equal(before, after) {
					return false, err
				}
				item.Value = after
				return true, nil
			}
		}
		return false, ErrSettingNotFound
	})
}

func editSetting(group string, edit func(*Setting) (bool, error)) error {
	var changed bool
	err := db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(settingsBucket))
		raw := bucket.Get([]byte(group))
		if raw == nil {
			return ErrSettingNotFound
		}
		var stored Setting
		if err := json.Unmarshal(raw, &stored); err != nil {
			return err
		}
		var err error
		changed, err = edit(&stored)
		if err != nil || !changed {
			return err
		}
		raw, err = json.Marshal(&stored)
		if err != nil {
			return err
		}
		return bucket.Put([]byte(group), raw)
	})
	if err == nil && changed {
		eventbus.Emit("settings.update", group)
	}
	return err
}

var ErrNilValue = errors.New("nil value")

func resolveValue(settingType SettingType, value any) (any, error) {
	// TODO should we? clearly we should allow nil as default value
	if value == nil {
		return nil, ErrNilValue
	}

	switch settingType {
	case SettingTypeInt:
		return parseInt(value)
	case SettingTypeBool:
		return parseBool(value)
	case SettingTypeString:
		if str, ok := value.(string); ok {
			return str, nil
		}

		return nil, ErrInvalidValue
	case SettingTypeList:
		if reflect.TypeOf(value).Kind() == reflect.Slice {
			return value, nil
		}

		return nil, ErrInvalidValue
	case SettingTypeCron:
		if str, ok := value.(string); ok {
			if err := cron.ValidateSpec(str); err != nil {
				return nil, err
			}

			return str, nil
		}

		return nil, ErrInvalidValue
	case SettingTypeSelect:
		return value, nil
	default:
		return nil, ErrInvalidSettingType
	}
}

func parseInt(value any) (any, error) {
	switch v := value.(type) {
	case int:
		return v, nil
	case float64:
		return int(v), nil
	case string:
		return strconv.Atoi(v)
	default:
		return nil, ErrInvalidValue
	}
}

func parseBool(value any) (any, error) {
	switch v := value.(type) {
	case bool:
		return v, nil
	case string:
		return strconv.ParseBool(v)
	default:
		return nil, ErrInvalidValue
	}
}

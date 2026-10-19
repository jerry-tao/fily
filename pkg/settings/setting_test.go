package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func cleanTest(t *testing.T) {
	err := DeInit()
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	err = os.RemoveAll(t.Name())
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestInitializeCreatesDatabaseFile(t *testing.T) {
	path := filepath.Join(t.Name(), "settings-test")
	os.MkdirAll(path, 0o755)
	defer cleanTest(t)
	Initialize(path)
	if _, err := os.Stat(filepath.Join(path, dbname)); os.IsNotExist(err) {
		t.Errorf("expected database file %s to be created", filepath.Join(path, dbname))
	}
}

func TestAllSettingsWithOrder(t *testing.T) {
	path := filepath.Join(t.Name(), "settings-test")
	os.MkdirAll(path, 0o755)
	defer cleanTest(t)
	Initialize(path)

	settings := []Setting{
		{
			Group: "test-1",
			Order: 1,
			Items: []*SettingItem{
				{
					Name:  "test-name",
					Key:   "test-key",
					Type:  SettingTypeString,
					Value: "test-value",
				},
			},
		},
		{
			Group: "test-3",
			Order: 3,
			Items: []*SettingItem{
				{
					Name:  "test-name",
					Key:   "test-key",
					Type:  SettingTypeString,
					Value: "test-value",
				},
			},
		},
		{
			Group: "test-2",
			Order: 3,
			Items: []*SettingItem{
				{
					Name:  "test-name",
					Key:   "test-key",
					Type:  SettingTypeString,
					Value: "test-value",
				},
			},
		},
	}

	for _, s := range settings {
		if err := Register(s); err != nil {
			t.Fatal("register setting fail:", err)
		}
	}

	ss := All()
	if len(ss) != 3 {
		t.Fatal("wrong result from all settings")
	}
	if ss[0].Group != "test-1" || ss[1].Group != "test-2" || ss[2].Group != "test-3" {
		t.Error("the result order is not match expected")
	}
}

func TestRegisterAddsNewSetting(t *testing.T) {
	path := filepath.Join(t.Name(), "settings-test")
	os.MkdirAll(path, 0o755)
	defer cleanTest(t)
	Initialize(path)

	setting := Setting{
		Group: "test-group",
		Items: []*SettingItem{
			{
				Name:  "test-name",
				Key:   "test-key",
				Type:  SettingTypeString,
				Value: "test-value",
			},
		},
	}
	err := Register(setting)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	s, err := Get("test-group")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if s.Group != "test-group" || s.Items[0].Key != "test-key" || s.Items[0].Value != "test-value" {
		t.Errorf("expected setting to be registered correctly")
	}

	settingUpdate := Setting{
		Group: "test-group",
		Items: []*SettingItem{
			{
				Name:  "test-name",
				Key:   "test-key",
				Type:  SettingTypeString,
				Value: "test-update",
			},
		},
	}
	err = Register(settingUpdate)
	// no version update, value should not change.
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	s, err = Get("test-group")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if s.Group != "test-group" || s.Items[0].Key != "test-key" || s.Items[0].Value != "test-value" {
		t.Errorf("expected setting to be registered correctly")
	}

	settingUpdateVersion := Setting{
		Group:   "test-group",
		Version: 1,
		Items: []*SettingItem{
			{
				Name:  "test-name",
				Key:   "test-key",
				Type:  SettingTypeString,
				Value: "test-update",
			},
			{
				Name:  "test-name-1",
				Key:   "test-key-1",
				Type:  SettingTypeString,
				Value: "test-update",
			},
		},
	}

	err = Register(settingUpdateVersion)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	s, err = Get("test-group")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if len(s.Items) != 2 {
		t.Errorf("expected setting to be registered correctly")
	}
	var found bool
	for _, item := range s.Items {
		if item.Key == "test-key" && item.Value != "test-value" {
			t.Errorf("expected setting to be registered correctly")
		}
		if item.Key == "test-key-1" {
			found = true
			if item.Value != "test-update" {
				t.Errorf("expected setting to be registered correctly")
			}
		}
	}
	if !found {
		t.Errorf("expected setting to be registered correctly")
	}
}

func TestRegister(t *testing.T) {
	path := filepath.Join(t.Name(), "settings-test")
	os.MkdirAll(path, 0o755)
	defer cleanTest(t)
	Initialize(path)

	setting := Setting{
		Group: "test-group",
		Items: []*SettingItem{
			{Name: "CorrectValue", Key: "test-correct", Value: 42, Type: SettingTypeInt},
			{Name: "FloatValue", Key: "test-float", Value: 42.0, Type: SettingTypeInt},
			{Name: "StringValue", Key: "test-string", Value: "42", Type: SettingTypeInt},
			{Name: "InvalidValue", Key: "test-invalid", Value: "invalid", Type: SettingTypeInt},
		},
	}
	err := Register(setting)
	if err == nil {
		t.Errorf("expect err not nil but got nil")
	}
}

func TestGetReturnsErrorForNonExistentSetting(t *testing.T) {
	path := filepath.Join(t.Name(), "settings-test")
	os.MkdirAll(path, 0o755)
	defer cleanTest(t)
	Initialize(path)

	_, err := Get("non-existent-group")
	if err != ErrSettingNotFound {
		t.Errorf("expected error %v, got %v", ErrSettingNotFound, err)
	}
}

func TestUpdateModifiesExistingSetting(t *testing.T) {
	path := filepath.Join(t.Name(), "settings-test")
	os.MkdirAll(path, 0o755)
	defer cleanTest(t)
	Initialize(path)

	setting := Setting{
		Group: "test-group",
		Items: []*SettingItem{
			{Name: "test-name", Key: "test-key", Value: "test-value", Type: SettingTypeString},
		},
	}
	err := Register(setting)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	updatedSetting := Setting{
		Group: "test-group",
		Items: []*SettingItem{
			{Key: "test-key", Value: "new-value"},
		},
	}
	err = Update(&updatedSetting)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	s, err := Get("test-group")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if s.Items[0].Value != "new-value" {
		t.Errorf("expected setting value to be updated to 'new-value', got %v", s.Items[0].Value)
	}
}

func TestUpdateReturnsErrorForInvalidValueType(t *testing.T) {
	path := filepath.Join(t.Name(), "settings-test")
	os.MkdirAll(path, 0o755)
	defer cleanTest(t)
	Initialize(path)

	setting := Setting{
		Group: "test-group",
		Items: []*SettingItem{
			{Key: "test-key", Type: SettingTypeInt, Value: 1},
		},
	}
	Register(setting)

	updatedSetting := Setting{
		Group: "test-group",
		Items: []*SettingItem{
			{Key: "test-key", Value: "invalid-value"},
		},
	}
	err := Update(&updatedSetting)
	if err == nil {
		t.Errorf("expected error for invalid value type")
	}
}

func TestValueTypeBool(t *testing.T) {
	path := filepath.Join(t.Name(), "settings-test")
	os.MkdirAll(path, 0o755)
	defer cleanTest(t)
	Initialize(path)

	setting := Setting{
		Group: "test-group",
		Items: []*SettingItem{
			{Name: "test-name", Key: "test-key", Type: SettingTypeBool, Value: true},
		},
	}
	err := Register(setting)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	updatedSetting := Setting{
		Group: "test-group",
		Items: []*SettingItem{
			{Key: "test-key", Value: "false"},
		},
	}
	err = Update(&updatedSetting)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	s, err := Get("test-group")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if s.Bool("test-key") {
		t.Errorf("expect the result to be false")
	}
}

func TestValueTypeInt(t *testing.T) {
	path := filepath.Join(t.Name(), "settings-test")
	os.MkdirAll(path, 0o755)
	defer cleanTest(t)
	Initialize(path)

	setting := Setting{
		Group: "test-group",
		Items: []*SettingItem{
			{Name: "CorrectValue", Key: "test-correct", Value: 42, Type: SettingTypeInt},
			{Name: "FloatValue", Key: "test-float", Value: 42.0, Type: SettingTypeInt},
			{Name: "StringValue", Key: "test-string", Value: "42", Type: SettingTypeInt},
		},
	}
	err := Register(setting)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	s, err := Get("test-group")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if i := s.Int("test-correct"); i != 42 {
		t.Errorf("expected the value to be 42, but got %v", i)
	}

	if i := s.Int("test-float"); i != 42 {
		t.Errorf("expected the value to be 42, but got %v", i)
	}

	if i := s.Int("test-string"); i != 42 {
		t.Errorf("expected the value to be 42, but got %v", i)
	}

	if i := s.Int("test-invalid"); i != 0 {
		t.Errorf("expected the value to be 0, but got %v", i)
	}

	if i := s.Int("test-non-exist"); i != 0 {
		t.Errorf("expected the value to be 0, but got %v", i)
	}

	update := Setting{
		Group: "test-group",
		Items: []*SettingItem{
			{Name: "CorrectValue", Key: "test-correct", Value: 43, Type: SettingTypeInt},
			{Name: "FloatValue", Key: "test-float", Value: 43.0, Type: SettingTypeInt},
			{Name: "StringValue", Key: "test-string", Value: "43", Type: SettingTypeInt},
		},
	}

	err = Update(&update)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	s, err = Get("test-group")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if i := s.Int("test-correct"); i != 43 {
		t.Errorf("expected the value to be 43, but got %v", i)
	}

	if i := s.Int("test-float"); i != 43 {
		t.Errorf("expected the value to be 43, but got %v", i)
	}

	if i := s.Int("test-string"); i != 43 {
		t.Errorf("expected the value to be 43, but got %v", i)
	}

	if i := s.Int("test-non-exist"); i != 0 {
		t.Errorf("expected the value to be 0, but got %v", i)
	}
}

func TestValueTypeListInt(t *testing.T) {
	path := filepath.Join(t.Name(), "settings-test")
	os.MkdirAll(path, 0o755)
	defer cleanTest(t)
	Initialize(path)

	setting := Setting{
		Group: "test-group",
		Items: []*SettingItem{
			{Name: "CorrectValue", Key: "test-correct", Value: []int{1, 2, 3}, Type: SettingTypeList},
			{Name: "FloatValue", Key: "test-float", Value: []float64{1, 2, 3}, Type: SettingTypeList},
			{Name: "StringValue", Key: "test-string", Value: []string{"1", "2", "3"}, Type: SettingTypeList},
		},
	}
	err := Register(setting)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	s, err := Get("test-group")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if i := s.ListInt("test-correct"); len(i) != 3 {
		t.Errorf("expected the value to be 3, but got %v", len(i))
	}

	if i := s.ListInt("test-float"); len(i) != 3 {
		t.Errorf("expected the value to be 3, but got %v", len(i))
	}

	if i := s.ListInt("test-string"); len(i) != 3 {
		t.Errorf("expected the value to be 3, but got %v", len(i))
	}

	if i := s.ListInt("test-non-exist"); len(i) != 0 {
		t.Errorf("expected the value to be 0, but got %v", len(i))
	}
}

func TestValueTypeString(t *testing.T) {
	path := filepath.Join(t.Name(), "settings-test")
	os.MkdirAll(path, 0o755)
	defer cleanTest(t)
	Initialize(path)

	setting := Setting{
		Group: "test-group",
		Items: []*SettingItem{
			{Name: "CorrectValue", Key: "test-correct", Value: "test", Type: SettingTypeString},
		},
	}
	err := Register(setting)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	s, err := Get("test-group")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if i := s.String("test-correct"); i != "test" {
		t.Errorf("expected the value to be 3, but got %v", len(i))
	}
}

func TestValueTypeCron(t *testing.T) {
	path := filepath.Join(t.Name(), "settings-test")
	os.MkdirAll(path, 0o755)
	defer cleanTest(t)
	Initialize(path)

	setting := Setting{
		Group: "test-group",
		Items: []*SettingItem{
			{Name: "CorrectValue", Key: "test-correct", Value: "test", Type: SettingTypeCron},
		},
	}
	err := Register(setting)
	if err == nil {
		t.Errorf("expected error but got nil")
	}

	setting = Setting{
		Group: "test-group",
		Items: []*SettingItem{
			{Name: "CorrectValue", Key: "test-correct", Value: "0 * * * *", Type: SettingTypeCron},
		},
	}
	err = Register(setting)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	s, err := Get("test-group")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if i := s.String("test-correct"); i != "0 * * * *" {
		t.Errorf("expected the value to be 3, but got %v", len(i))
	}
}

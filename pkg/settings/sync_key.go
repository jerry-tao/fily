package settings

func SyncKey() (string, error) {
	set, err := Get("Sync")
	if err != nil {
		return "", err
	}
	return set.String("key"), nil
}

// UpdateSyncKey applies the change to the current key within one settings transaction.
func UpdateSyncKey(update func(current string) (string, error)) error {
	return editSetting("Sync", func(set *Setting) (bool, error) {
		for _, item := range set.Items {
			if item.Key == "key" && item.Type == SettingTypeString {
				current := set.String("key")
				next, err := update(current)
				if err != nil || next == current {
					return false, err
				}
				item.Value = next
				return true, nil
			}
		}
		return false, ErrSettingNotFound
	})
}

package sync

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/jerry-tao/fily/cmd/commands/internal/locale"
	"github.com/jerry-tao/fily/pkg/synced"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var keyCmd = &cobra.Command{
	Use:   "key",
	Short: "Generate key",
	Long:  `Generate key`,
	RunE:  executeKey,
}

func executeKey(cmd *cobra.Command, args []string) error {
	key, err := synced.GenerateKey()
	if err != nil {
		return err
	}
	fmt.Println(locale.Text(cmd, "Key:", "密钥："), key)
	return nil
}

// Recovery commands accept a plain Base64 key or an existing JSON configuration.
func loadRecoveryService(cmd *cobra.Command) (*synced.Service, error) {
	path := viper.GetString("config")
	if path == "" {
		return nil, errors.New(locale.Text(cmd, "config is required", "请使用 --config 指定配置或密钥文件"))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	data = bytes.TrimSpace(data)
	var config synced.Config
	if bytes.HasPrefix(data, []byte("{")) {
		if err := json.Unmarshal(data, &config); err != nil {
			return nil, err
		}
	} else {
		config.Encrypt.Key = string(data)
	}
	return synced.NewService(&config)
}

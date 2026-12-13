package sync

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/jerry-tao/fily/cmd/commands/internal/locale"
	"github.com/jerry-tao/fily/pkg/synced"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var syncCmd = &cobra.Command{
	Use:   "sync",
	Short: "Sync files",
	Long:  `Sync files`,
	RunE:  exectueSync,
}

func init() {
	syncCmd.PersistentFlags().StringP("config", "c", "", "sync configuration or recovery key file")
	viper.BindPFlag("config", syncCmd.PersistentFlags().Lookup("config"))

}

type Config struct {
	Key      string          `json:"key"`
	Location string          `json:"location"`
	Target   []synced.Target `json:"target"`
}

func Command() *cobra.Command {
	syncCmd.AddCommand(
		keyCmd,
		benchCmd,
		decryptCmd,
		indexCmd,
		restoreCmd,
	)
	return syncCmd
}

func exectueSync(cmd *cobra.Command, args []string) error {
	configFile := viper.GetString("config")
	if configFile == "" {
		return errors.New(locale.Text(cmd, "config is required", "请使用 --config 指定配置或密钥文件"))
	}
	file, err := os.Open(configFile)
	if err != nil {
		return fmt.Errorf(locale.Text(cmd, "cannot open config: %w", "无法打开配置文件：%w"), err)
	}

	defer file.Close()

	var config synced.Config
	err = json.NewDecoder(file).Decode(&config)
	if err != nil {
		return err
	}

	service, err := synced.NewService(&config)
	if err != nil {
		return err
	}
	err = service.Sync()
	if err != nil {
		return err
	}

	fmt.Println(locale.Text(cmd, "sync done", "同步完成"))

	return nil
}

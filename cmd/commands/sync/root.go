package sync

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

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
		return errors.New("config is required")
	}
	file, err := os.Open(configFile)
	if err != nil {
		panic(err)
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

	fmt.Println("sync done")

	return nil
}

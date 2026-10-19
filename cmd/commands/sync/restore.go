package sync

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jerry-tao/fily/pkg/synced"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var restoreCmd = &cobra.Command{
	Use:   "restore",
	Short: "Restore files",
	Long:  `Restore files`,
	Args:  cobra.ExactArgs(2),
	RunE:  executeRestore,
}

func executeRestore(cmd *cobra.Command, args []string) error {
	configFile := viper.GetString("config")
	if configFile == "" {
		return errors.New("config is required")
	}
	file, err := os.Open(configFile)
	if err != nil {
		return err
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
	index, err := service.ReadIndex(args[0])
	if err != nil {
		return err
	}

	for _, item := range index.Items {
		src := filepath.Join(args[0], item.Target)
		target := filepath.Join(args[1], strings.TrimPrefix(item.Path, index.Source))
		os.MkdirAll(filepath.Dir(target), 0o755)
		_, dst, err := service.DecryptCopy(src, target)
		if err != nil {
			return err
		}
		fmt.Println("Decrypted", src, "to", dst)
	}

	return nil
}

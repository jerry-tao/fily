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

// Usage:
// fily sync decrypt <source> <target>
// fily sync decrypt <source>
//  if target is not provided, it will use the source file name as target,
// and save to current directory

var decryptCmd = &cobra.Command{
	Use:   "decrypt",
	Short: "Decrypt",
	Long:  `Decrypt`,
	Args:  cobra.MinimumNArgs(1),
	RunE:  executeDecrypt,
}

func executeDecrypt(cmd *cobra.Command, args []string) error {
	var target string
	if len(args) == 2 {
		target = args[1]
	}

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
	meta, dst, err := service.DecryptCopy(args[0], target)
	if err != nil {
		return fmt.Errorf("decrypt %s to %s failed: %w", args[0], target, err)
	}
	fmt.Printf("Version: %d\n", meta.Version)
	fmt.Printf("Checksum: %s\n", meta.Checksum)
	fmt.Printf("Size: %d\n", meta.Size)
	fmt.Printf("Source Path: %s\n", meta.Path)
	fmt.Printf("Decrypted to %s\n", dst)

	return nil
}

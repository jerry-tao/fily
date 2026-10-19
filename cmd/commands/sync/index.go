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

var indexCmd = &cobra.Command{
	Use:   "index",
	Short: "Index",
	Long:  `Index`,
	Args:  cobra.ExactArgs(1),
	RunE:  executeIndex,
}

func executeIndex(cmd *cobra.Command, args []string) error {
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
	fmt.Println("Source:", index.Source)
	fmt.Println("Time:", index.Time)
	for _, item := range index.Items {
		fmt.Println("-", item.Path, "->", item.Target)
	}

	return nil
}

package sync

import (
	"fmt"

	"github.com/spf13/cobra"
)

var indexCmd = &cobra.Command{
	Use:   "index",
	Short: "Index",
	Long:  `Index`,
	Args:  cobra.ExactArgs(1),
	RunE:  executeIndex,
}

func executeIndex(cmd *cobra.Command, args []string) error {
	service, err := loadRecoveryService()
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

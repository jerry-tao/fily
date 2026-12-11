package sync

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"
)

var restoreCmd = &cobra.Command{
	Use:   "restore",
	Short: "Restore files",
	Long:  `Restore files`,
	Args:  cobra.ExactArgs(2),
	RunE:  executeRestore,
}

func executeRestore(cmd *cobra.Command, args []string) error {
	service, err := loadRecoveryService()
	if err != nil {
		return err
	}
	index, err := service.Restore(args[0], args[1])
	if err != nil {
		return err
	}
	for _, item := range index.Items {
		if !item.IsDir {
			fmt.Println("Decrypted", filepath.Join(args[0], item.Target), "to", filepath.Join(args[1], item.Path))
		}
	}
	return nil
}

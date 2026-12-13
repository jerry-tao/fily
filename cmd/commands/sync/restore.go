package sync

import (
	"fmt"
	"path/filepath"

	"github.com/jerry-tao/fily/cmd/commands/internal/locale"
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
	service, err := loadRecoveryService(cmd)
	if err != nil {
		return err
	}
	index, err := service.Restore(args[0], args[1])
	if err != nil {
		return err
	}
	for _, item := range index.Items {
		if !item.IsDir {
			fmt.Println(locale.Text(cmd, "Decrypted", "已解密"), filepath.Join(args[0], item.Target), locale.Text(cmd, "to", "到"), filepath.Join(args[1], item.Path))
		}
	}
	return nil
}

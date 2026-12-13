package sync

import (
	"fmt"

	"github.com/jerry-tao/fily/cmd/commands/internal/locale"
	"github.com/spf13/cobra"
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

	service, err := loadRecoveryService(cmd)
	if err != nil {
		return err
	}
	meta, dst, err := service.DecryptCopy(args[0], target)
	if err != nil {
		return fmt.Errorf(locale.Text(cmd, "decrypt %s to %s failed: %w", "将 %s 解密到 %s 失败：%w"), args[0], target, err)
	}
	fmt.Printf(locale.Text(cmd, "Version: %d\n", "版本：%d\n"), meta.Version)
	fmt.Printf(locale.Text(cmd, "Checksum: %s\n", "校验和：%s\n"), meta.Checksum)
	fmt.Printf(locale.Text(cmd, "Size: %d\n", "大小：%d\n"), meta.Size)
	fmt.Printf(locale.Text(cmd, "Source Path: %s\n", "源路径：%s\n"), meta.Path)
	fmt.Printf(locale.Text(cmd, "Decrypted to %s\n", "已解密到 %s\n"), dst)

	return nil
}

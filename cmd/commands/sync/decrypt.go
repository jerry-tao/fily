package sync

import (
	"fmt"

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

	service, err := loadRecoveryService()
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

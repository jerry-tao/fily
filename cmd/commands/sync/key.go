package sync

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"

	"github.com/jerry-tao/fily/pkg/synced"
	"github.com/spf13/cobra"
)

var keyCmd = &cobra.Command{
	Use:   "key",
	Short: "Generate key",
	Long:  `Generate key`,
	RunE:  executeKey,
}

func executeKey(cmd *cobra.Command, args []string) error {
	keyNonce := make([]byte, synced.KeyLength+synced.NonceLength)
	_, err := rand.Read(keyNonce)
	if err != nil {
		return err
	}
	fmt.Println("Key:", base64.RawStdEncoding.EncodeToString(keyNonce))
	return nil
}

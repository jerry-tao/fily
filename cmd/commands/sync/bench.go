package sync

import (
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"fmt"
	"io"
	"time"

	"github.com/jerry-tao/fily/pkg/synced"
	"github.com/spf13/cobra"
)

var benchCmd = &cobra.Command{
	Use:   "bench",
	Short: "Benchmark",
	Long:  `Benchmark`,
	RunE:  executeBench,
}

func executeBench(cmd *cobra.Command, args []string) error {
	benchCompress()
	benchEncrypt()
	return nil
}

var (
	blockSize     = 1024 * 128
	benchDuration = 30 * time.Second
)

func benchCompress() {
	now := time.Now()
	writer := gzip.NewWriter(io.Discard)
	block := make([]byte, blockSize)
	_, _ = rand.Read(block)

	var total int64

	for time.Since(now) < benchDuration {
		n, err := writer.Write(make([]byte, blockSize))
		if err != nil {
			panic(err)
		}
		total += int64(n)
	}

	writer.Close()
	fmt.Printf("compress: %.2f MB/s\n", float64(total)/1024/1024/benchDuration.Seconds())
}

func benchEncrypt() {
	now := time.Now()
	block := make([]byte, blockSize)
	_, _ = rand.Read(block)

	var total int64
	key := make([]byte, synced.KeyLength)     // 256 bit key for aes-256
	nonce := make([]byte, synced.NonceLength) // 128 bit nonce for aes
	_, _ = rand.Read(key)
	_, _ = rand.Read(nonce)
	c, err := aes.NewCipher(key)
	if err != nil {
		panic(err)
	}
	stream := cipher.NewCTR(c, nonce)
	w := &cipher.StreamWriter{S: stream, W: io.Discard}

	for time.Since(now) < benchDuration {
		n, err := w.Write(block)
		if err != nil {
			panic(err)
		}
		total += int64(n)
	}

	fmt.Printf("encrypt: %.2f MB/s\n", float64(total)/1024/1024/benchDuration.Seconds())
}

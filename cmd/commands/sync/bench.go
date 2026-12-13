package sync

import (
	"compress/gzip"
	"crypto/rand"
	"fmt"
	"io"
	"time"

	"github.com/jerry-tao/fily/cmd/commands/internal/locale"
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
	benchCompress(cmd)
	benchEncrypt(cmd)
	return nil
}

var (
	blockSize     = 1024 * 128
	benchDuration = 30 * time.Second
)

func benchCompress(cmd *cobra.Command) {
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
	fmt.Printf(locale.Text(cmd, "compress: %.2f MB/s\n", "压缩速度：%.2f MB/s\n"), float64(total)/1024/1024/benchDuration.Seconds())
}

func benchEncrypt(cmd *cobra.Command) {
	now := time.Now()
	block := make([]byte, blockSize)
	_, _ = rand.Read(block)

	var total int64
	key, err := synced.GenerateKey()
	if err != nil {
		panic(err)
	}
	primitive, err := synced.NewBackupCipher(key)
	if err != nil {
		panic(err)
	}
	w, err := primitive.NewEncryptingWriter(io.Discard, []byte("Fily benchmark"))
	if err != nil {
		panic(err)
	}

	for time.Since(now) < benchDuration {
		n, err := w.Write(block)
		if err != nil {
			panic(err)
		}
		total += int64(n)
	}

	if err := w.Close(); err != nil {
		panic(err)
	}
	fmt.Printf(locale.Text(cmd, "encrypt: %.2f MB/s\n", "加密速度：%.2f MB/s\n"), float64(total)/1024/1024/benchDuration.Seconds())
}

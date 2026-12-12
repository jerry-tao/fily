//go:build !windows

package http

import "os"

// Unlink before writing plaintext. The open handle keeps the file alive until
// the download ends, the ticket expires, or the server process exits.
func newDownloadFile() (*os.File, error) {
	f, err := os.CreateTemp("", "fily-decrypt-*")
	if err != nil {
		return nil, err
	}
	if err := os.Remove(f.Name()); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

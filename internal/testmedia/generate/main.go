// Command generate creates disposable inputs for desktop installer checks.
package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/jerry-tao/fily/internal/testmedia"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: go run ./internal/testmedia/generate FFMPEG DIRECTORY")
	}
	files, err := testmedia.Generate(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(os.Args[2], name), data, 0600); err != nil {
			log.Fatal(err)
		}
	}
}

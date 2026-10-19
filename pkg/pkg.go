package pkg

import (
	"github.com/jerry-tao/fily/pkg/log"
)

// Commit is got from  `go run -ldflags="-X github.com/jerry-tao/fily/pkg.Commit=$(git rev-parse HEAD)"`
var Commit string

const Version = "0.0.1"

func PrintVersion() {
	log.Println("Version:", Version, "Commit:", Commit)
}

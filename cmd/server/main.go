// Command server runs the HTTP backend used by the Next.js workspace.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/jerry-tao/fily/pkg"
	"github.com/jerry-tao/fily/pkg/face"
	"github.com/jerry-tao/fily/pkg/fily"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "face-worker" {
		os.Exit(face.WorkerCommand(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("fily-server", flag.ContinueOnError)
	addr := flags.String("listen", "127.0.0.1:8000", "HTTP listen address")
	root := flags.String("path", ".", "directory for databases, settings and logs")
	version := flags.Bool("version", false, "print the Fily version and Git commit")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() > 0 && (flags.NArg() != 1 || flags.Arg(0) != "version") {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if *version || flags.Arg(0) == "version" {
		pkg.PrintVersion()
		return nil
	}
	if *root == "" || *addr == "" {
		return errors.New("--path and --listen cannot be empty")
	}
	service, err := fily.NewService(*root, *addr, nil)
	if err != nil {
		return fmt.Errorf("start Fily server: %w", err)
	}
	<-ctx.Done()
	return service.Stop()
}

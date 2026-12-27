// Command server runs the HTTP backend and optional bundled static workspace.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	iofs "io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/jerry-tao/fily/pkg"
	"github.com/jerry-tao/fily/pkg/executable"
	"github.com/jerry-tao/fily/pkg/face"
	"github.com/jerry-tao/fily/pkg/fily"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "face-worker" {
		if exe, err := executablePath(); err == nil {
			if err := prepareBundledMedia(exe); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		}
		os.Exit(face.WorkerCommand(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func executablePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		return resolved, nil
	}
	return exe, nil
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func prepareBundledMedia(exe string) error {
	appDir := filepath.Dir(exe)
	media := filepath.Join(appDir, "media")
	bin := filepath.Join(media, "bin")
	hasMedia := isDir(media)
	hasBin := isDir(bin)
	hasVips := isFile(filepath.Join(appDir, "vips"))
	if hasMedia && os.Getenv("VIPSHOME") == "" {
		if err := os.Setenv("VIPSHOME", media); err != nil {
			return err
		}
	}
	if err := executable.UseOptionalBundled(bin, appDir); err != nil {
		return err
	}
	var extra []string
	if hasBin {
		extra = append(extra, bin)
	}
	if hasVips {
		extra = append(extra, appDir)
	}
	if len(extra) == 0 {
		return nil
	}
	if current := os.Getenv("PATH"); current != "" {
		extra = append(extra, current)
	}
	return os.Setenv("PATH", strings.Join(extra, string(os.PathListSeparator)))
}

type distFS struct{ root iofs.FS }

func (d distFS) Open(name string) (iofs.File, error) {
	if name == "dist" {
		return d.root.Open(".")
	}
	if rest, ok := strings.CutPrefix(name, "dist/"); ok {
		return d.root.Open(rest)
	}
	return nil, &iofs.PathError{Op: "open", Path: name, Err: iofs.ErrNotExist}
}

func (d distFS) Sub(dir string) (iofs.FS, error) {
	if dir == "dist" {
		return d.root, nil
	}
	if rest, ok := strings.CutPrefix(dir, "dist/"); ok {
		return iofs.Sub(d.root, rest)
	}
	return nil, &iofs.PathError{Op: "sub", Path: dir, Err: iofs.ErrNotExist}
}

func resolveWorkspace(webDir, exe string) (iofs.FS, error) {
	if webDir != "" {
		if isFile(filepath.Join(webDir, "index.html")) {
			return distFS{root: os.DirFS(webDir)}, nil
		}
		if isFile(filepath.Join(webDir, "dist", "index.html")) {
			return os.DirFS(webDir), nil
		}
		return nil, fmt.Errorf("static workspace not found in %s (missing index.html)", webDir)
	}
	if exe != "" {
		appDir := filepath.Dir(exe)
		if isFile(filepath.Join(appDir, "dist", "index.html")) {
			return os.DirFS(appDir), nil
		}
	}
	return nil, nil
}

type stringSliceFlag []string

func (f *stringSliceFlag) String() string { return strings.Join(*f, ",") }

func (f *stringSliceFlag) Set(value string) error {
	value = strings.TrimSpace(value)
	if value != "" {
		*f = append(*f, value)
	}
	return nil
}

func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("fily-server", flag.ContinueOnError)
	addr := flags.String("listen", "127.0.0.1:8000", "HTTP listen address")
	root := flags.String("path", ".", "directory for databases, settings and logs")
	webDir := flags.String("web", "", "directory containing exported static web assets (defaults to dist/ beside the binary if present)")
	version := flags.Bool("version", false, "print the Fily version and Git commit")
	var allowRoots stringSliceFlag
	flags.Var(&allowRoots, "allow-root", "allowed host root directory (may be specified multiple times)")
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
	exe, _ := executablePath()
	spa, err := resolveWorkspace(*webDir, exe)
	if err != nil {
		return err
	}
	if exe != "" {
		if err := prepareBundledMedia(exe); err != nil {
			return err
		}
	}
	service, err := fily.NewServiceWithAllowedRoots(*root, *addr, spa, allowRoots)
	if err != nil {
		return fmt.Errorf("start Fily server: %w", err)
	}
	<-ctx.Done()
	return service.Stop()
}

//go:build darwin || windows

package main

import (
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"fyne.io/systray"
	"github.com/gofrs/flock"
	"github.com/jerry-tao/fily/pkg/executable"
	"github.com/jerry-tao/fily/pkg/face"
	"github.com/jerry-tao/fily/pkg/fily"
)

//go:embed icon.ico
var icon []byte

//go:embed tray.png
var trayIcon []byte

func main() {
	if len(os.Args) > 1 && os.Args[1] == "face-worker" {
		// The worker inherits VIPSHOME and PATH from the desktop service. Set both
		// here too when it is invoked directly for offline package verification.
		exe, err := os.Executable()
		if err == nil {
			err = prepareMedia(exe)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(face.WorkerCommand(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	login := flag.Bool("login", false, "start in the tray at login")
	version := flag.Bool("version", false, "print the Fily version and Git commit")
	flag.Parse()
	if *version || flag.Arg(0) == "version" {
		printVersion()
		return
	}
	if err := run(*login); err != nil {
		showError(err)
		os.Exit(1)
	}
}

func prepareMedia(exe string) error {
	media := filepath.Join(resourceDir(exe), "media")
	if err := os.Setenv("VIPSHOME", media); err != nil {
		return err
	}
	bin, appDir := filepath.Join(media, "bin"), filepath.Dir(exe)
	if err := executable.UseBundled(bin, appDir); err != nil {
		return err
	}
	// Windows media processes need the MinGW runtime DLLs next to Fily.exe.
	paths := []string{bin, appDir, os.Getenv("PATH")}
	return os.Setenv("PATH", strings.Join(paths, string(os.PathListSeparator)))
}

func run(login bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	root, err := dataDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	locale := trayLocale(root)
	labels := trayLanguages[locale]
	lock := flock.New(filepath.Join(root, "desktop.lock"))
	locked, err := lock.TryLock()
	if err != nil {
		return err
	}
	portFile := filepath.Join(root, "desktop.port")
	if !locked {
		if login {
			return nil
		}
		port, err := os.ReadFile(portFile)
		if err != nil {
			return errors.New(labels.starting)
		}
		n, err := strconv.ParseUint(strings.TrimSpace(string(port)), 10, 16)
		if err != nil || n == 0 {
			return errors.New(labels.useTray)
		}
		return openWorkspace(fmt.Sprintf("http://127.0.0.1:%d/", n))
	}
	defer lock.Unlock()
	_ = os.Remove(portFile)
	resources := resourceDir(exe)
	if _, err := os.Stat(filepath.Join(resources, "dist", "index.html")); err != nil {
		return fmt.Errorf("%s: %w", labels.loadFailed, err)
	}
	if err := prepareMedia(exe); err != nil {
		return err
	}
	svc, err := fily.NewDesktopService(root, resources)
	if err != nil {
		return err
	}
	stop := sync.OnceFunc(func() {
		_ = os.Remove(portFile)
		report(svc.Stop())
	})
	defer stop()
	addr := svc.Address()
	if err := os.WriteFile(portFile, []byte(strings.TrimPrefix(addr, "127.0.0.1:")), 0600); err != nil {
		return err
	}
	url := "http://" + addr + "/"
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	systray.Run(func() {
		systray.SetTemplateIcon(trayIcon, icon)
		systray.SetTooltip("Fily")
		open := systray.AddMenuItem(labels.open, url)
		enabled, err := loginEnabled(exe)
		auto := systray.AddMenuItemCheckbox(labels.login, "", enabled)
		if err != nil {
			showError(err)
		}
		language := systray.AddMenuItem(labels.switchLanguage, "")
		systray.AddSeparator()
		quit := systray.AddMenuItem(labels.quit, "")
		go func() {
			if !login {
				report(openWorkspace(url))
			}
			for {
				select {
				case <-open.ClickedCh:
					report(openWorkspace(url))
				case <-auto.ClickedCh:
					if err := setLogin(exe, !auto.Checked()); err != nil {
						showError(err)
					} else if auto.Checked() {
						auto.Uncheck()
					} else {
						auto.Check()
					}
				case <-language.ClickedCh:
					next, err := switchTrayLocale(root, locale)
					if err != nil {
						showError(err)
						continue
					}
					locale = next
					labels = trayLanguages[locale]
					open.SetTitle(labels.open)
					auto.SetTitle(labels.login)
					language.SetTitle(labels.switchLanguage)
					quit.SetTitle(labels.quit)
				case <-quit.ClickedCh:
					systray.Quit()
					return
				case <-signals:
					systray.Quit()
					return
				}
			}
		}()
	}, stop)
	return nil
}

func report(err error) {
	if err != nil {
		showError(err)
	}
}

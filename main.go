package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"runtime"
	"time"

	"github.com/tsingchan/skilldock/internal/watch"
)

//go:embed all:frontend/dist
var frontend embed.FS

const version = "0.11.0"

type rootsFlag []string

func (r *rootsFlag) String() string        { return fmt.Sprint([]string(*r)) }
func (r *rootsFlag) Set(path string) error { *r = append(*r, path); return nil }

func main() {
	var roots rootsFlag
	flag.Var(&roots, "root", "project or workspace directory (repeatable)")
	interval := flag.Duration("interval", time.Hour, "automatic check interval (0 disables)")
	webMode := flag.Bool("web", false, "use the optional loopback web dashboard")
	port := flag.Int("port", 18741, "web dashboard port (0 picks a free port)")
	open := flag.Bool("open", true, "open the optional web dashboard in the browser")
	showVersion := flag.Bool("version", false, "print version")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	native := (runtime.GOOS == "windows" || runtime.GOOS == "darwin") && !*webMode
	fail := func(err error) {
		if native {
			desktopError(err.Error())
			os.Exit(1)
		}
		log.Fatal(err)
	}
	if *interval < 0 {
		fail(errors.New("检查周期必须为 0 或正数。"))
	}
	prefs := loadDesktopPreferences()
	overridden := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "interval" {
			overridden = true
		}
	})
	if native && !overridden && prefs.IntervalMinutes != nil && supportedInterval(*prefs.IntervalMinutes) {
		*interval = time.Duration(*prefs.IntervalMinutes) * time.Minute
	}
	if native && len(roots) == 0 {
		for _, path := range prefs.Roots {
			if root, err := watch.ResolveRoot(path); err == nil {
				roots = append(roots, root)
			}
		}
	}
	if len(roots) == 0 && !native {
		roots = append(roots, ".")
	}
	for i, path := range roots {
		root, err := watch.ResolveRoot(path)
		if err != nil {
			fail(err)
		}
		roots[i] = root
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fail(err)
	}
	assets, err := fs.Sub(frontend, "frontend/dist")
	if err != nil {
		fail(err)
	}
	scan := watch.ScanSettings{Roots: roots, AgentIDs: prefs.AgentIDs}
	if native {
		scan.ExcludedProjects = prefs.ExcludedProjects
	}
	controller := watch.New(home, scan)
	controller.EnableActivityHistory()
	if native {
		err = runDesktop(controller, prefs, *interval, assets)
	} else {
		err = runWeb(controller, *interval, *port, *open, assets)
	}
	if err != nil {
		fail(err)
	}
}

func supportedInterval(minutes int) bool {
	switch minutes {
	case 0, 30, 60, 120, 240, 480:
		return true
	}
	return false
}

func checkTicker(interval time.Duration) (<-chan time.Time, func()) {
	if interval == 0 {
		return nil, func() {}
	}
	ticker := time.NewTicker(interval)
	return ticker.C, ticker.Stop
}

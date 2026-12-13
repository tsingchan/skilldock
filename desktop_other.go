//go:build !windows && !darwin

package main

import (
	"io/fs"
	"time"

	"github.com/tsingchan/skilldock/internal/watch"
)

func runDesktop(*watch.Controller, desktopPreferences, time.Duration, fs.FS) error { return nil }
func desktopError(string)                                                          {}

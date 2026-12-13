//go:build windows || darwin

package main

import (
	"strings"
	"testing"

	"github.com/tsingchan/skilldock/internal/watch"
)

func TestReminderTargetAndDeduplication(t *testing.T) {
	row := watch.Skill{ID: "global", Name: "sample", Global: true, Status: "update", Latest: &watch.CommitInfo{Precise: true, Hash: "first"}}
	seen, first := pendingUpdates([]watch.Skill{row}, nil)
	if first == nil || first.Target.ID != row.ID {
		t.Fatal("single notification needs a direct target")
	}
	if _, repeat := pendingUpdates([]watch.Skill{row}, seen); repeat != nil {
		t.Fatal("repeated notification")
	}
	row.Latest = &watch.CommitInfo{Precise: true, Hash: "next"}
	if _, changed := pendingUpdates([]watch.Skill{row}, seen); changed == nil {
		t.Fatal("a newer commit must be announced")
	}
	project := row
	project.ID = "project"
	project.Global = false
	_, combined := pendingUpdates([]watch.Skill{row, project}, nil)
	if !combined.Target.Updates || strings.Count(combined.Body, "sample") != 1 {
		t.Fatal("expected one combined card")
	}
	row.UpdateBlocked = "conflict"
	if _, blocked := pendingUpdates([]watch.Skill{row}, nil); blocked != nil {
		t.Fatal("blocked update should not prompt")
	}
}

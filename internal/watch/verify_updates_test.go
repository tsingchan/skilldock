package watch

import (
	"context"
	"errors"
	"testing"
)

func TestVerifyUpdatesOnlyPublishesDifferencesWithFiles(t *testing.T) {
	rows := []Skill{
		{ID: "equal", Status: "update"},
		{ID: "changed", Status: "update"},
		{ID: "failed", Status: "update"},
		{ID: "missing", Status: "update", Missing: true},
	}
	results := verifyUpdates(rows, func(_ context.Context, s Skill) (Difference, error) {
		switch s.ID {
		case "equal":
			return Difference{}, nil
		case "changed", "missing":
			return Difference{Files: []FileChange{{Path: "SKILL.md", Kind: "changed"}}}, nil
		case "failed":
			return Difference{}, errors.New("unreachable")
		default:
			panic("unexpected comparison: " + s.ID)
		}
	}, t.Context())
	if rows[0].Status != "current" || rows[1].Status != "update" || rows[2].Status != "unverified" || rows[3].Status != "repair" || rows[3].canUpdate() {
		t.Fatalf("unexpected statuses: %+v", rows)
	}
	if len(results) != 1 || len(results["changed"].Files) != 1 {
		t.Fatalf("the advertised update and its cached file list must agree: %+v", results)
	}
}

func TestLegacyLockMismatchDoesNotClaimAnUpstreamUpdate(t *testing.T) {
	rows := []Skill{
		{ID: "same", Modified: true, Status: "update"},
		{ID: "different", Modified: true, Status: "update"},
		{ID: "offline", Modified: true, Status: "update"},
	}
	diffs := verifyUpdates(rows, func(_ context.Context, row Skill) (Difference, error) {
		switch row.ID {
		case "same":
			return Difference{ComparisonOnly: true}, nil
		case "different":
			return Difference{ComparisonOnly: true, Files: []FileChange{{Path: "SKILL.md", Kind: "changed"}}}, nil
		default:
			return Difference{}, errors.New("offline")
		}
	}, t.Context())
	if !rows[0].MatchesUpstream || rows[0].Status != "current" || rows[1].Status != "different" || rows[1].DifferenceHint != "SKILL.md 的内容不同。" ||
		!diffs["different"].ComparisonOnly || rows[2].Status != "unverified" {
		t.Fatal("ambiguous or identical content was incorrectly classified", rows)
	}
	for _, row := range rows {
		if row.canUpdate() {
			t.Fatal("legacy mismatch allowed automatic replacement")
		}
	}
}

func TestNormalizeCommandOutputKeepsCompletedDownloadAndResult(t *testing.T) {
	raw := "Updating demo…\r\n|\r\n•  Downloading 1 source…o  Downloading 1 source…O  Downloading 1 source….o  Downloaded 1 source\r\n" +
		"\x1b[1G\x1b[J•  Downloading 2 sources…\x1b[1G\x1b[Jo  Downloaded 2 sources\r\n  ✓ Updated demo\r\n"
	const want = "Updating demo…\n• Downloaded 1 source\no  Downloaded 2 sources\n  ✓ Updated demo"
	if got := normalizeCommandOutput(raw); got != want {
		t.Fatalf("normalized command output = %q, want %q", got, want)
	}
}

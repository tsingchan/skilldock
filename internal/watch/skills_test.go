package watch

import (
	"context"
	"testing"
)

func TestCheckReportDistinguishesMixedResults(t *testing.T) {
	rows := []Skill{
		{Name: "updatable"},
		{Name: "edited"},
		{Name: "private", entry: lockEntry{Source: "git@gitlab.example:org/project.git"}},
		{Name: "removed"},
		{Name: "untracked-source"},
		{Name: "current"},
	}
	report := `Checking for skill updates…
  ✗ Failed to check skills from git@gitlab.example:org/project.git
Warning: The following skills from github/other appear to have been deleted upstream:
  • removed

1 skill(s) cannot be checked automatically:
  • untracked-source (No skill path recorded)

↑ updatable has an update
↑ edited has an update
✎ edited has local changes`
	applyCheckReport(rows, report, nil)
	for i, expected := range []string{"update", "update", "error", "unsupported", "unsupported", "current"} {
		if rows[i].Status != expected {
			t.Errorf("%s: got %s, want %s", rows[i].Name, rows[i].Status, expected)
		}
	}
	if !rows[0].canUpdate() || rows[1].canUpdate() {
		t.Fatal("an update must be available and free of project edits")
	}
}

func TestPartialReportAfterTimeoutIsNotCurrent(t *testing.T) {
	rows := []Skill{{Name: "first"}, {Name: "second"}}
	applyCheckReport(rows, "Checking for skill updates…\n↑ first has an update", context.DeadlineExceeded)
	for _, row := range rows {
		if row.Status != "error" {
			t.Errorf("%s: partial result was treated as confirmed (%s)", row.Name, row.Status)
		}
	}
}

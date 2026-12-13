package watch

import "testing"

func TestRenameNeedsExplicitEvidence(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{"`old-name` 已更名为 `new-name`。", "new-name"},
		{"**old-name** was renamed to new-name.", "new-name"},
		{"other-old-name 已更名为 new-name", ""},
		{"old-name was removed, new-name is available", ""},
	} {
		if got := documentedRename(tc.body, "old-name"); got != tc.want {
			t.Fatalf("rename parsed from %q = %q, want %q", tc.body, got, tc.want)
		}
	}
}

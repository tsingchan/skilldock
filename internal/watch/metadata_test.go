package watch

import (
	"strings"
	"testing"
)

func TestDescriptionIsLocalFrontmatterOnly(t *testing.T) {
	for _, test := range []struct{ input, want string }{
		{"\ufeff---\r\nname: test\r\ndescription: >-\r\n  第一段\r\n  第二段\r\n---\r\n# Private body", "第一段 第二段"},
		{"---\ndescription: 'Check: pull requests'\nmetadata:\n  version: 1\n---\n", "Check: pull requests"},
		{"---\ndescription: |\n  A\n  B\n---\n", "A\nB"},
		{"---\nname: sample\n---\ndescription: body", ""},
		{"---\ndescription: prompt without closing delimiter", ""},
		{"---\ndescription: [invalid\n---\n", ""},
	} {
		if got := parseDescription(strings.NewReader(test.input)); got != test.want {
			t.Errorf("got %q, want %q", got, test.want)
		}
	}
}

func TestRepositoryLinkUsesOnlyTrustedHTTPSPaths(t *testing.T) {
	t.Setenv("SKILLDOCK_TRUSTED_HOSTS", "")
	if got := browserURL(lockEntry{Source: "https://gitlab.example.org/unit/repo", SourceType: "git"}); got != "" {
		t.Fatal("untrusted host linked by default")
	}
	t.Setenv("SKILLDOCK_TRUSTED_HOSTS", "code.example.org, GITLAB.example.org")
	for _, test := range []struct{ source, kind, want string }{
		{"team/tools", "github", "https://github.com/team/tools"},
		{"git@gitlab.example.org:unit/group/repo.git", "git", "https://gitlab.example.org/unit/group/repo"},
		{"ssh://git@gitlab.com:2222/group/repo.git", "gitlab", "https://gitlab.com/group/repo"},
		{"https://user:secret@github.com/owner/repo.git?token=sample#branch", "git", "https://github.com/owner/repo"},
		{"https://github.com.evil.invalid/a/b", "git", ""},
		{"https://gitlab.example.org.evil.invalid/a/b", "git", ""},
		{"https://example.com@evil.invalid/a/b", "git", ""},
		{"https://github.com/a/%2e%2e", "git", ""},
		{"https://gitlab.com/../target/repo", "git", ""},
		{"javascript:alert(1)", "git", ""},
		{"file:///tmp/repo", "git", ""},
	} {
		if got := browserURL(lockEntry{Source: test.source, SourceType: test.kind}); got != test.want {
			t.Errorf("%q: got %q, want %q", test.source, got, test.want)
		}
	}
	safe := cleanLog("failed https://name:secret@host.example/org/repo?access_token=secret#fragment")
	if safe != "failed https://host.example/org/repo" {
		t.Fatalf("unredacted URL in log: %q", safe)
	}
}

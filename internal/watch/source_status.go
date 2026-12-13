package watch

import (
	"bytes"
	"context"
	"path"
	"regexp"
	"strings"
	"time"
)

const missingSourceMessage = "官方工具未匹配到原安装名称，暂时无法确认上游状态。"

func resolveMissingSources(ctx context.Context, rows []Skill, pool *repositoryPool) {
	type source struct{ remote, ref string }
	groups := make(map[source][]int)
	for i, row := range rows {
		if row.Status != "unsupported" || row.Message != missingSourceMessage {
			continue
		}
		remote, err := gitRemote(row.entry)
		if err != nil {
			continue
		}
		key := source{remote, row.entry.Ref}
		if key.ref == "" {
			key.ref = "HEAD"
		}
		groups[key] = append(groups[key], i)
	}
	for key, indexes := range groups {
		if ctx.Err() != nil {
			return
		}
		checkMissingRepository(ctx, key.remote, key.ref, rows, indexes, pool)
	}
}

func checkMissingRepository(parent context.Context, remote, ref string, rows []Skill, indexes []int, pool *repositoryPool) {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	checkout, err := pool.get(ctx, remote, ref)
	if err != nil {
		return
	}
	checkout.mu.Lock()
	defer checkout.mu.Unlock()
	repo, commit := checkout.path, checkout.head
	listing, err := runGit(ctx, repo, 2<<20, "ls-tree", "-r", "--name-only", "-z", commit)
	if err != nil {
		return
	}
	readme, _ := runGit(ctx, repo, 256<<10, "show", commit+":README.md")
	paths := strings.Split(string(listing), "\x00")
	for _, index := range indexes {
		row := &rows[index]
		name := row.entry.SkillName
		if name == "" {
			name = row.Name
		}
		replacement := documentedRename(string(readme), name)
		originalPath := strings.ReplaceAll(row.entry.SkillPath, "\\", "/")
		var foundOriginal, foundReplacement bool
		for _, file := range paths {
			if path.Base(file) != "SKILL.md" {
				continue
			}
			folder := path.Base(path.Dir(file))
			if file != originalPath && folder != name && folder != replacement {
				continue
			}
			raw, err := runGit(ctx, repo, 256<<10, "show", commit+":"+file)
			if err != nil {
				continue
			}
			upstreamName := readHeader(bytes.NewReader(raw)).Name
			if upstreamName == name {
				foundOriginal = true
				break
			}
			if replacement != "" && upstreamName == replacement {
				foundReplacement = true
			}
		}
		switch {
		case foundOriginal:
			row.Message = "上游仍有这个 Skill，但官方工具无法按当前安装记录更新。"
		case foundReplacement:
			row.Status = "renamed"
			row.Replacement = replacement
			row.Message = "上游 README 已确认更名，新名称为 " + replacement + "。"
		default:
			row.Message = "当前上游版本未找到原名称和路径。请查看仓库说明，确认是否迁移或更名。"
		}
		if row.Missing {
			row.Message += " 本机仅有旧安装记录，未找到对应的 SKILL.md。"
		}
	}
}

// A deletion hint plus a similarly named new folder is not proof of a
// rename. Require an explicit statement and verify the new SKILL.md name.
func documentedRename(readme, old string) string {
	if !skillNamePattern.MatchString(old) {
		return ""
	}
	plain := strings.NewReplacer("`", "", "**", "").Replace(readme)
	pattern := regexp.MustCompile(`(?im)(?:^|[^a-z0-9_.-])` + regexp.QuoteMeta(old) +
		`[ \t]*(?:已?更名为|已?重命名为|已?改名为|(?:has been |was |is )?renamed to)[ \t]*([a-z0-9_][a-z0-9_.-]*)`)
	match := pattern.FindStringSubmatch(plain)
	if len(match) < 2 {
		return ""
	}
	return strings.TrimRight(match[1], ".")
}

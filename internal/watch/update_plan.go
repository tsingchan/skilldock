package watch

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
)

// Only paths in the verified package baseline or in the new package can
// enter the write set. Never add local-only files to that set.
type updatePlan struct {
	commit string
	before map[string][32]byte
	after  map[string][32]byte
}

func fingerprints(files map[string][]byte) map[string][32]byte {
	result := make(map[string][32]byte, len(files))
	for path, content := range files {
		result[path] = sha256.Sum256(content)
	}
	return result
}

// The content hash used by skills@1.10.1. Input snapshots already have
// normalized path separators and CRLF, with binary files kept intact.
func folderDigest(files map[string][]byte) string {
	hash := sha256.New()
	for _, path := range slices.Sorted(maps.Keys(files)) {
		data := files[path]
		fmt.Fprintf(hash, "%s\x00%d\x00", path, len(data))
		hash.Write(data)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func matchingTemplate(file string, files map[string][]byte) bool {
	for _, suffix := range []string{".example", ".sample", ".template", ".dist"} {
		if _, ok := files[file+suffix]; ok {
			return true
		}
		if dot := strings.LastIndex(file, "."); dot > strings.LastIndex(file, "/")+1 {
			if _, ok := files[file[:dot]+suffix+file[dot:]]; ok {
				return true
			}
		}
	}
	return false
}

// A user can copy a template to a file that later becomes a shipped default.
// Only allow a configuration override, never a script or other package code.
func configOverride(name string, previous, upstream map[string][]byte) bool {
	base := strings.ToLower(path.Base(name))
	switch base {
	case ".env", ".env.local", ".env.dev", ".env.development", ".env.test", ".env.staging", ".env.production", ".env.prod",
		".env.development.local", ".env.test.local", ".env.production.local":
		return true
	}
	ext := path.Ext(base)
	switch ext {
	case ".yaml", ".yml", ".json", ".toml", ".ini", ".conf", ".properties", ".env":
		stem := strings.TrimSuffix(base, ext)
		return stem == "config" || stem == "settings" || stem == "secrets" ||
			matchingTemplate(name, previous) || matchingTemplate(name, upstream)
	default:
		return false
	}
}

func (d *Difference) planChanges(s Skill, local, previous, upstream map[string][]byte) map[string][]byte {
	d.Basis = "本机已安装文件"
	if s.Missing {
		if len(local) != 0 {
			d.blocked = "缺少 SKILL.md，但目录里还有其他文件。为保护本机内容，已暂停补装。"
			d.ComparisonOnly = true
			d.protected = slices.Sorted(maps.Keys(local))
			return local
		}
		previous = map[string][]byte{}
	} else if _, ok := previous["SKILL.md"]; ok {
		if shaPattern.MatchString(s.entry.Commit) {
			d.Basis, d.From = "安装时提交", s.entry.Commit
		} else {
			d.Basis = "本机文件（已通过旧版安装校验）"
		}
	} else {
		digest := s.entry.ComputedHash
		if s.Global {
			digest = s.entry.FolderHash
		}
		common := maps.Clone(local)
		for name := range local {
			if _, ok := upstream[name]; !ok {
				delete(common, name)
			}
		}
		switch {
		case len(digest) == 64 && folderDigest(local) == digest:
			previous = local
		case len(digest) == 64 && folderDigest(common) == digest:
			previous = common
		default:
			// A legacy or absent baseline cannot distinguish a new upstream
			// file from an edited local file with the same name.
			d.ComparisonOnly = true
			onlyTemplateCopies := maps.EqualFunc(common, upstream, bytes.Equal)
			for name, old := range local {
				new, exists := upstream[name]
				if !exists || !bytes.Equal(old, new) {
					d.protected = append(d.protected, name)
					onlyTemplateCopies = onlyTemplateCopies && !exists && matchingTemplate(name, upstream)
				}
			}
			slices.Sort(d.protected)
			if onlyTemplateCopies {
				return common
			}
			d.blocked = "无法确认安装时的原始文件，已暂停覆盖。"
			return local
		}
	}
	for name, content := range local {
		original, tracked := previous[name]
		if tracked && bytes.Equal(content, original) {
			continue
		}
		d.protected = append(d.protected, name)
		if configOverride(name, previous, upstream) {
			continue
		}
		if _, conflict := upstream[name]; !tracked && conflict {
			d.blocked = "新版包含同名文件 " + name + "，已暂停更新。"
		} else if tracked && d.blocked == "" {
			d.blocked = "原安装文件有本地编辑，已暂停更新。"
		}
	}
	for name := range previous {
		if _, exists := local[name]; !exists && d.blocked == "" {
			d.blocked = "原安装文件已在本机移除，已暂停更新。"
		}
	}
	slices.Sort(d.protected)
	if d.blocked == "" {
		d.plan = &updatePlan{commit: d.To, before: fingerprints(previous), after: fingerprints(upstream)}
	}
	return previous
}

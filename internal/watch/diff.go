package watch

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const snapshotLimit = 32 << 20
const patchLimit = 96 << 10

type FileChange struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

type Difference struct {
	From           string       `json:"from"`
	To             string       `json:"to"`
	Basis          string       `json:"basis"`
	Files          []FileChange `json:"files"`
	Patch          string       `json:"patch"`
	Truncated      bool         `json:"truncated"`
	Latest         *CommitInfo  `json:"latest,omitempty"`
	ComparisonOnly bool         `json:"comparisonOnly,omitempty"`
	protected      []string
	blocked        string
	plan           *updatePlan
}

type CommitInfo struct {
	Hash      string `json:"hash"`
	Author    string `json:"author"`
	Committer string `json:"committer"`
	Time      string `json:"time"`
	Subject   string `json:"subject"`
	Precise   bool   `json:"precise"`
}

var shaPattern = regexp.MustCompile(`^[a-fA-F0-9]{40}$`)
var githubRepo = regexp.MustCompile(`^[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$`)
var sshRemote = regexp.MustCompile(`^[a-zA-Z0-9_.-]+@[a-zA-Z0-9_.-]+:[a-zA-Z0-9_./~%+-]+$`)

func gitRemote(entry lockEntry) (string, error) {
	switch entry.SourceType {
	case "github", "gitlab", "git":
	default:
		return "", errors.New("此来源可由官方 CLI 检查，面板暂时无法预览文件差异。")
	}
	source := entry.SourceURL
	if source == "" {
		source = entry.Source
	}
	if entry.SourceType == "github" && githubRepo.MatchString(source) {
		source = "https://github.com/" + strings.TrimSuffix(source, ".git") + ".git"
	}
	if sshRemote.MatchString(source) {
		return source, nil
	}
	u, err := url.Parse(source)
	if err == nil && u.Hostname() != "" &&
		(u.Scheme == "https" || u.Scheme == "http" || u.Scheme == "ssh" || u.Scheme == "git") {
		u.Fragment = ""
		return u.String(), nil
	}
	return "", errors.New("安装记录缺少可识别的 Git 来源。")
}

func (pool *repositoryPool) preview(ctx context.Context, s Skill) (Difference, error) {
	d := Difference{Files: []FileChange{}}
	remote, err := gitRemote(s.entry)
	if err != nil {
		return d, err
	}
	skillPath := strings.ReplaceAll(s.entry.SkillPath, "\\", "/")
	if !fs.ValidPath(skillPath) || path.Base(skillPath) != "SKILL.md" {
		return d, errors.New("安装记录缺少有效的 Skill 路径。")
	}
	temp, err := os.MkdirTemp("", "skilldock-")
	if err != nil {
		return d, err
	}
	defer os.RemoveAll(temp)
	ref := s.entry.Ref
	if ref == "" {
		ref = "HEAD"
	}
	checkout, err := pool.get(ctx, remote, ref)
	if err != nil {
		return d, err
	}
	checkout.mu.Lock()
	defer checkout.mu.Unlock()
	repo := checkout.path
	d.To = checkout.head
	upstream, err := gitSnapshot(ctx, repo, d.To, path.Dir(skillPath))
	if err != nil || upstream["SKILL.md"] == nil {
		if err != nil {
			return d, fmt.Errorf("无法读取上游 Skill 目录 · %w", err)
		}
		return d, errors.New("锁文件记录的上游路径已变化，请查看仓库。")
	}
	installed, err := installedSnapshot(s.installedDir())
	if s.Missing && errors.Is(err, os.ErrNotExist) {
		installed, err = map[string][]byte{}, nil
	}
	if err != nil {
		return d, fmt.Errorf("无法读取本机 Skill 文件 · %w", err)
	}
	if s.localDigest != "" && (s.localDigest == "absent" && len(installed) != 0 ||
		s.localDigest != "absent" && folderDigest(installed) != s.localDigest) {
		return d, errors.New("检查期间本机文件有变化，请重新检查。")
	}
	if maps.EqualFunc(installed, upstream, bytes.Equal) {
		d.Basis, d.ComparisonOnly = "本机已安装文件", s.Modified
		return d, nil
	}
	var baseline map[string][]byte
	if !s.Missing && shaPattern.MatchString(s.entry.Commit) {
		if s.entry.Commit == d.To {
			baseline = upstream
		} else {
			baseline, err = gitSnapshot(ctx, repo, s.entry.Commit, path.Dir(skillPath))
			if err != nil {
				if _, err := runGit(ctx, repo, 8192, "fetch", "--quiet", "--depth=1", "--no-tags", "--", remote, s.entry.Commit); err == nil {
					baseline, _ = gitSnapshot(ctx, repo, s.entry.Commit, path.Dir(skillPath))
				}
			}
		}
	}
	if !s.Missing && baseline["SKILL.md"] == nil {
		digest := s.entry.ComputedHash
		if s.Global {
			digest = s.entry.FolderHash
		}
		if len(digest) == 64 && folderDigest(installed) != digest {
			baseline = matchLegacyFiles(ctx, s, installed, upstream, digest)
		}
	}
	baseline = d.planChanges(s, installed, baseline, upstream)
	// A missing installation has no local version to diff. Its read-only
	// preview lists all files, including packages larger than the patch cap.
	if s.Missing {
		return d, nil
	}
	for file, old := range baseline {
		new, exists := upstream[file]
		if !exists {
			d.Files = append(d.Files, FileChange{file, "removed"})
		} else if !bytes.Equal(old, new) {
			d.Files = append(d.Files, FileChange{file, "changed"})
		}
	}
	for file := range upstream {
		if _, exists := baseline[file]; !exists {
			d.Files = append(d.Files, FileChange{file, "added"})
		}
	}
	if d.plan != nil {
		d.Files = slices.DeleteFunc(d.Files, func(change FileChange) bool {
			return slices.Contains(d.protected, change.Path)
		})
	}
	slices.SortFunc(d.Files, func(l, r FileChange) int { return strings.Compare(l.Path, r.Path) })
	if len(d.Files) == 0 {
		return d, nil
	}
	// A personal file can contain credentials. Only put its path in the
	// preview, never its contents, including on a same-name conflict.
	display := slices.DeleteFunc(slices.Clone(d.Files), func(change FileChange) bool {
		return slices.Contains(d.protected, change.Path)
	})
	if len(display) != 0 {
		d.Patch, d.Truncated, err = makePatch(ctx, temp, display, baseline, upstream)
	}
	if err == nil {
		d.Latest = latestCommit(ctx, repo, remote, ref, d.To, path.Dir(skillPath))
	}
	return d, err
}

func matchLegacyFiles(ctx context.Context, s Skill, local, upstream map[string][]byte, digest string) map[string][]byte {
	if legacy, err := legacyDigest(ctx, s.installedDir(), nil); err == nil && legacy == digest {
		return local
	}
	// Older locks use raw bytes and locale-sensitive path order. Extra files
	// may be excluded only if the remaining package exactly matches the lock.
	var extra []string
	for name := range local {
		if _, found := upstream[name]; !found || configOverride(name, nil, upstream) {
			extra = append(extra, name)
		}
	}
	if len(extra) == 0 {
		return nil
	}
	base := maps.Clone(local)
	for _, name := range extra {
		delete(base, name)
	}
	if folderDigest(base) == digest {
		return base
	}
	if legacy, err := legacyDigest(ctx, s.installedDir(), extra); err == nil && legacy == digest {
		return base
	}
	return nil
}
func fetchRepository(ctx context.Context, repo, remote, ref string) (string, error) {
	if strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, ":\x00\r\n") {
		return "", errors.New("安装记录中有无效的 Git 引用。")
	}
	if err := os.Mkdir(repo, 0700); err != nil {
		return "", err
	}
	if _, err := runGit(ctx, repo, 8192, "init", "--quiet", "--bare"); err != nil {
		return "", err
	}
	if _, err := runGit(ctx, repo, 8192, "fetch", "--quiet", "--depth=2", "--no-tags", "--", remote, ref); err != nil {
		return "", err
	}
	head, err := runGit(ctx, repo, 1024, "rev-parse", "FETCH_HEAD^{commit}")
	if err != nil {
		return "", err
	}
	hash := strings.TrimSpace(string(head))
	if !shaPattern.MatchString(hash) {
		return "", errors.New("无法解析上游提交。")
	}
	return hash, nil
}

func latestCommit(ctx context.Context, repo, remote, ref, head, directory string) *CommitInfo {
	const format = "--format=%H%x00%an%x00%cn%x00%cI%x00%s"
	lookup := func() *CommitInfo {
		out, err := runGit(ctx, repo, 8192, "--literal-pathspecs", "log", "-1", format, head, "--", directory)
		if err != nil {
			return nil
		}
		info := decodeCommitInfo(out)
		shallow, _ := os.ReadFile(filepath.Join(repo, "shallow"))
		if info == nil || slices.Contains(strings.Fields(string(shallow)), info.Hash) {
			return nil
		}
		info.Precise = true
		return info
	}
	if info := lookup(); info != nil {
		return info
	}
	// The boundary commit of a shallow fetch is presented as a root commit.
	// Look a little further back before attributing a change to someone.
	deeper, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if _, err := runGit(deeper, repo, 8192, "fetch", "--quiet", "--deepen=30", "--no-tags", "--", remote, ref); err == nil {
		if info := lookup(); info != nil {
			return info
		}
	}
	out, err := runGit(ctx, repo, 8192, "show", "-s", format, head)
	if err != nil {
		return nil
	}
	return decodeCommitInfo(out)
}

func decodeCommitInfo(raw []byte) *CommitInfo {
	fields := strings.SplitN(strings.TrimRight(string(raw), "\r\n"), "\x00", 5)
	if len(fields) != 5 || !shaPattern.MatchString(fields[0]) {
		return nil
	}
	return &CommitInfo{Hash: fields[0], Author: fields[1], Committer: fields[2], Time: fields[3], Subject: fields[4]}
}

func compareContent(content []byte) []byte {
	if bytes.IndexByte(content, 0) != -1 {
		return content
	}
	return bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
}

func ignored(name string, dir bool) bool {
	return name == "metadata.json" || dir && (name == ".git" || name == "__pycache__" || name == "__pypackages__")
}

func ignoredPath(file string) bool {
	parts := strings.Split(file, "/")
	for i, part := range parts {
		if ignored(part, i < len(parts)-1) {
			return true
		}
	}
	return false
}

func gitSnapshot(ctx context.Context, repo, revision, dir string) (map[string][]byte, error) {
	tree := revision
	if dir != "." {
		tree += ":" + dir
	}
	raw, err := runGit(ctx, repo, snapshotLimit, "archive", "--format=tar", tree)
	if err != nil {
		return nil, err
	}
	results := make(map[string][]byte)
	archive := tar.NewReader(bytes.NewReader(raw))
	for {
		h, err := archive.Next()
		if errors.Is(err, io.EOF) {
			return results, nil
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag != tar.TypeReg || !fs.ValidPath(h.Name) || ignoredPath(h.Name) {
			continue
		}
		content, err := io.ReadAll(archive)
		if err != nil {
			return nil, err
		}
		results[h.Name] = compareContent(content)
	}
}

func installedSnapshot(dir string) (map[string][]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	files := map[string][]byte{}
	var total int64
	err = fs.WalkDir(root.FS(), ".", func(name string, ent fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ignored(ent.Name(), ent.IsDir()) {
			if ent.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !ent.Type().IsRegular() {
			return nil
		}
		info, err := ent.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		if total > snapshotLimit {
			return errors.New("Skill 文件超过 32 MiB 预览上限")
		}
		file, err := root.Open(name)
		if err != nil {
			return err
		}
		defer file.Close()
		content, err := io.ReadAll(io.LimitReader(file, info.Size()+1))
		if err != nil {
			return err
		}
		if int64(len(content)) > info.Size() {
			return errors.New("读取时文件发生变化")
		}
		files[name] = compareContent(content)
		return nil
	})
	return files, err
}

type limitedOutput struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (o *limitedOutput) Write(data []byte) (int, error) {
	space := o.limit - o.buf.Len()
	o.truncated = o.truncated || len(data) > space
	o.buf.Write(data[:min(len(data), space)])
	return len(data), nil
}

func gitCommand(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = commandEnv()
	hideCommandWindow(cmd)
	cmd.WaitDelay = 3 * time.Second
	return cmd
}

func runGit(ctx context.Context, dir string, limit int, args ...string) ([]byte, error) {
	out := limitedOutput{limit: limit}
	stderr := limitedOutput{limit: 350}
	cmd := gitCommand(ctx, dir, args...)
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		message := cleanLog(stderr.buf.String())
		if message == "" {
			message = err.Error()
		}
		return nil, fmt.Errorf("git %s · %s", args[0], message)
	}
	if out.truncated {
		return nil, errors.New("Git 输出超过预览上限")
	}
	return out.buf.Bytes(), nil
}

func makePatch(ctx context.Context, dir string, changes []FileChange, old, next map[string][]byte) (string, bool, error) {
	roots := []string{"installed", "upstream"}
	for _, root := range roots {
		if err := os.Mkdir(filepath.Join(dir, root), 0700); err != nil {
			return "", false, err
		}
	}
	skipped := false
	for _, change := range changes {
		local, err := filepath.Localize(change.Path)
		if err != nil {
			skipped = true
			continue
		}
		for i, snapshot := range []map[string][]byte{old, next} {
			content, exists := snapshot[change.Path]
			if !exists {
				continue
			}
			file := filepath.Join(dir, roots[i], local)
			if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
				return "", false, err
			}
			if err := os.WriteFile(file, content, 0600); err != nil {
				return "", false, err
			}
		}
	}
	cmd := gitCommand(ctx, dir, "diff", "--no-index", "--no-ext-diff", "--no-textconv", "--no-color", "--", roots[0], roots[1])
	out, stderr := limitedOutput{limit: patchLimit}, limitedOutput{limit: 350}
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return "", false, fmt.Errorf("无法生成 Git 差异 · %s %w", cleanLog(stderr.buf.String()), err)
		}
	}
	return strings.ToValidUTF8(out.buf.String(), "�"), out.truncated || skipped, nil
}

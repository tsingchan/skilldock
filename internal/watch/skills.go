package watch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Check output is human-readable. Keep this version stable until the parser
// and the update workflow have been verified with a newer release.
const cliVersion = "1.10.1"
const cliPackage = "skills@" + cliVersion

type lockEntry struct {
	Source       string `json:"source"`
	SourceURL    string `json:"sourceUrl"`
	SourceType   string `json:"sourceType"`
	SkillName    string `json:"skillName"`
	SkillPath    string `json:"skillPath"`
	Commit       string `json:"commit"`
	Ref          string `json:"ref"`
	FolderHash   string `json:"skillFolderHash"`
	ComputedHash string `json:"computedHash"`
	Digest       string `json:"wellKnownDigest"`
	UpdatedAt    string `json:"updatedAt"`
}

type lockFile struct {
	Version int
	Skills  map[string]lockEntry
}

type Skill struct {
	ID              string      `json:"id"`
	Name            string      `json:"name"`
	Root            string      `json:"root"`
	Global          bool        `json:"global"`
	Source          string      `json:"source"`
	RepositoryURL   string      `json:"repositoryUrl,omitempty"`
	Description     string      `json:"description,omitempty"`
	Commit          string      `json:"commit"`
	Status          string      `json:"status"`
	Modified        bool        `json:"modified"`
	MissingBaseline bool        `json:"missingBaseline,omitempty"`
	MatchesUpstream bool        `json:"matchesUpstream,omitempty"`
	DifferenceHint  string      `json:"differenceHint,omitempty"`
	ProtectedFiles  []string    `json:"protectedFiles,omitempty"`
	UpdateBlocked   string      `json:"updateBlocked,omitempty"`
	UpdateKey       string      `json:"updateKey,omitempty"`
	Replacement     string      `json:"replacement,omitempty"`
	Latest          *CommitInfo `json:"latest,omitempty"`
	Missing         bool        `json:"missing"`
	HasRepair       bool        `json:"hasRepair,omitempty"`
	Message         string      `json:"message,omitempty"`
	Kind            string      `json:"kind"`
	LocalPath       string      `json:"localPath"`
	NoDirectory     bool        `json:"noDirectory,omitempty"`
	Locations       []Location  `json:"locations"`
	Owner           string      `json:"owner,omitempty"`
	Managed         bool        `json:"managed"`
	LockPath        string      `json:"-"`
	entry           lockEntry
	plan            *updatePlan
	undo            *repairRecord
	repairLock      [32]byte
	localDigest     string
}

var skillNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)
var remotePattern = regexp.MustCompile(`(?i)\b(?:https?|ssh|git)://[^\s<>"']+`)
var tokenPattern = regexp.MustCompile(`(?i)\b(?:gh[pousr]_|github_pat_|glpat-)[a-z0-9_-]{8,}`)
var ansiPattern = regexp.MustCompile("\\x1b\\[[0-?]*[ -/]*[@-~]")

func cleanLog(s string) string {
	text := remotePattern.ReplaceAllStringFunc(ansiPattern.ReplaceAllString(s, ""), redactURL)
	return strings.TrimSpace(tokenPattern.ReplaceAllString(text, "[已隐藏]"))
}

func (s Skill) scope() string {
	if s.Global {
		return "--global"
	}
	return "--project"
}

func (s Skill) installedDir() string {
	if s.LocalPath != "" {
		return s.LocalPath
	}
	return filepath.Join(s.Root, ".agents", "skills", s.Name)
}

func (s Skill) canUpdate() bool {
	return !s.Missing && s.Status == "update" && s.UpdateBlocked == "" && (!s.Modified || s.plan != nil) && skillNamePattern.MatchString(s.Name) && filepath.IsLocal(s.Name)
}

func readLock(file string) (lockFile, error) {
	var lock lockFile
	data, err := os.ReadFile(file)
	if err != nil {
		return lock, err
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if err := json.Unmarshal(data, &lock); err != nil {
		return lock, err
	}
	if lock.Skills == nil {
		return lock, errors.New("缺少 skills 字段")
	}
	return lock, nil
}

func ResolveRoot(root string) (string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", canonical)
	}
	return canonical, nil
}

func globalLockPath(home string) string {
	if xdg := os.Getenv("XDG_STATE_HOME"); xdg != "" {
		return filepath.Join(xdg, "skills", ".skill-lock.json")
	}
	return filepath.Join(home, ".agents", ".skill-lock.json")
}

func (a *Controller) inventory(scan ScanSettings) ([]Skill, []string) {
	rows := []Skill{}
	warnings := []string{}
	seen := make(map[string]bool)
	byPath := make(map[string][]int)
	directories, projectAgents := agentDirectories(a.home, scan.AgentIDs)
	add := func(file, root string, global bool) {
		if !global && scan.excludes(root) {
			return
		}
		key := pathKey(file)
		if seen[key] {
			return
		}
		seen[key] = true
		lock, err := readLock(file)
		if errors.Is(err, os.ErrNotExist) {
			return
		}
		if err != nil {
			warnings = append(warnings, "无法读取 "+file+" · "+err.Error())
			return
		}
		for name, entry := range lock.Skills {
			id := sha256.Sum256([]byte(key + "\x00" + name))
			s := Skill{
				ID: hex.EncodeToString(id[:16]), Name: name, Root: root, Global: global,
				Source: cleanLog(entry.Source), Commit: entry.Commit, LockPath: file, entry: entry, Status: "pending",
				Kind: "project", Managed: true, Owner: repositoryOwner(entry), RepositoryURL: browserURL(entry),
			}
			if global {
				s.Kind = "user"
			}
			if !filepath.IsLocal(name) || !skillNamePattern.MatchString(name) {
				s.Status, s.Message = "unsupported", "安装名称超出面板支持范围。"
			} else {
				s.LocalPath = s.installedDir()
				_, err := os.Stat(filepath.Join(s.LocalPath, "SKILL.md"))
				s.Missing = errors.Is(err, os.ErrNotExist)
				if s.Missing {
					dir, statErr := os.Stat(s.LocalPath)
					s.NoDirectory = statErr != nil || !dir.IsDir()
				}
				if file, err := repairFile(s); err == nil {
					_, err := os.Stat(file)
					s.HasRepair = err == nil
				}
				if entry.SourceType == "local" || entry.SourceType == "package" {
					s.Status, s.Message = "unsupported", "此来源随本地目录或项目依赖管理。"
				}
				path := installedPathKey(s.LocalPath)
				byPath[path] = append(byPath[path], len(rows))
			}
			rows = append(rows, s)
		}
	}
	add(globalLockPath(a.home), a.home, true)
	for _, root := range scan.Roots {
		discoverProject(root, projectAgents, &directories, &warnings, add)
	}
	for _, directory := range directories {
		if directory.kind != "project" || !scan.excludes(directory.root) {
			addDiscovered(directory, &rows, byPath)
		}
	}
	for i := range rows {
		if rows[i].LocalPath != "" && !rows[i].Missing {
			rows[i].Description = readDescription(rows[i].LocalPath)
		}
	}
	slices.SortFunc(rows, func(l, r Skill) int {
		if c := strings.Compare(strings.ToLower(l.Name), strings.ToLower(r.Name)); c != 0 {
			return c
		}
		return strings.Compare(l.LocalPath, r.LocalPath)
	})
	return rows, warnings
}

func commandEnv() []string {
	env := os.Environ()
	return append(env, "NO_COLOR=1", "FORCE_COLOR=0", "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never", "GIT_ALLOW_PROTOCOL=https:http:ssh:git:file", "npm_config_update_notifier=false")
}

type Execution struct {
	Tool      string   `json:"tool"`
	Args      []string `json:"args"`
	Directory string   `json:"directory"`
	ExitCode  *int     `json:"exitCode,omitempty"`
}

func runSkills(parent context.Context, timeout time.Duration, dir string, env []string, args ...string) (string, *Execution, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd, err := cliCommand(ctx, args...)
	if err != nil {
		return "", nil, err
	}
	cmd.Dir = dir
	cmd.Env = append(commandEnv(), env...)
	// This CLI couples update-time GitHub security advisories to its own
	// telemetry preference. Opt automatic checks out without overriding the
	// user's choice for an explicit install.
	if len(args) > 0 && args[0] == "check" {
		cmd.Env = append(cmd.Env, "DO_NOT_TRACK=1", "SKILLS_CLONE_CONCURRENCY=2")
	}
	hideCommandWindow(cmd)
	cmd.WaitDelay = 3 * time.Second
	output := limitedOutput{limit: 768 << 10}
	cmd.Stdout, cmd.Stderr = &output, &output
	err = cmd.Run()
	execution := &Execution{Tool: cliPackage, Args: cmd.Args, Directory: cmd.Dir}
	if cmd.ProcessState != nil {
		code := cmd.ProcessState.ExitCode()
		execution.ExitCode = &code
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	} else if output.truncated {
		err = errors.New("官方 CLI 输出超过面板上限")
	}
	return normalizeCommandOutput(output.buf.String()), execution, err
}

var lineRedraw = regexp.MustCompile("\\x1b\\[[0-9]*G")
var downloadFrames = regexp.MustCompile(`^(?:[•oO0]\s+)?Downloading \d+ sources?…\.*(?:[•oO0]\s+Downloading \d+ sources?…\.*)*$`)

func normalizeCommandOutput(raw string) string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = lineRedraw.ReplaceAllString(raw, "\r")
	lines := []string{}
	for _, line := range strings.Split(cleanLog(raw), "\n") {
		line = strings.TrimRight(line, "\r")
		if marker := strings.LastIndexByte(line, '\r'); marker >= 0 {
			line = line[marker+1:]
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "|" || downloadFrames.MatchString(trimmed) {
			continue
		}
		if strings.Contains(trimmed, "Downloading ") {
			if completed := strings.LastIndex(trimmed, "Downloaded "); completed >= 0 {
				line = "• " + trimmed[completed:]
			}
		}
		lines = append(lines, line)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func checkScope(ctx context.Context, rows []Skill, repositories *repositoryPool, scheduled bool) []Skill {
	args := []string{"check", rows[0].scope()}
	if scheduled && len(rows) <= 100 {
		for _, row := range rows {
			args = append(args, row.Name)
		}
	}
	output, _, err := runSkills(ctx, 2*time.Minute, rows[0].Root, nil, args...)
	applyCheckReport(rows, output, err)
	resolveMissingSources(ctx, rows, repositories)
	return rows
}

func applyCheckReport(rows []Skill, output string, err error) {
	updates, modified, unavailable := map[string]bool{}, map[string]bool{}, map[string]string{}
	failedSources := []string{}
	block := ""
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(line, "↑ ") && strings.HasSuffix(line, " has an update"):
			updates[strings.TrimSuffix(strings.TrimPrefix(line, "↑ "), " has an update")] = true
		case strings.HasPrefix(line, "✎ ") && strings.HasSuffix(line, " has local changes"):
			modified[strings.TrimSuffix(strings.TrimPrefix(line, "✎ "), " has local changes")] = true
		case strings.HasPrefix(line, "✗ Failed to check "), strings.HasPrefix(line, "✗ Cannot update "):
			failedSources = append(failedSources, line)
		case strings.HasSuffix(line, "appear to have been deleted upstream:"):
			block = missingSourceMessage
		case strings.HasSuffix(line, "cannot be checked automatically:"), strings.Contains(line, "cannot be updated automatically (installed before skillPath tracking):"):
			block = "官方 CLI 无法自动检查这条安装记录。"
		case strings.HasPrefix(line, "• ") && block != "":
			names, _, _ := strings.Cut(strings.TrimPrefix(line, "• "), " (")
			for _, name := range strings.Split(names, ", ") {
				unavailable[name] = block
			}
		case strings.HasPrefix(line, "To refresh:"):
		default:
			block = ""
		}
	}
	var processExit *exec.ExitError
	reportedStatus := errors.As(err, &processExit) && processExit.ExitCode() == 1 &&
		strings.Contains(output, "Checking for skill updates…") &&
		(strings.Contains(output, "skill(s) can be updated") || strings.Contains(output, "differ from skills-lock.json") || len(failedSources) > 0)
	normalExit := err == nil || reportedStatus
	for i := range rows {
		s := &rows[i]
		s.Status, s.Modified = "current", modified[s.Name]
		s.MissingBaseline = s.Modified && s.entry.ComputedHash == ""
		switch {
		case !normalExit, strings.Contains(output, "No installed skills found"), strings.Contains(output, "No project skills can be updated in place"):
			s.Status, s.Message = "error", strings.TrimSpace(clip(output, 400))
			if err != nil && !normalExit {
				s.Message = err.Error() + " · " + s.Message
			}
		case updates[s.Name]:
			s.Status = "update"
		case unavailable[s.Name] != "":
			s.Status, s.Message = "unsupported", unavailable[s.Name]
		default:
			for _, line := range failedSources {
				if mentionsSource(line, s.entry.Source) || mentionsSource(line, s.entry.SourceURL) {
					s.Status, s.Message = "error", "无法读取上游来源，请检查网络或 Git 凭据。"
					break
				}
			}
		}
	}
}

func mentionsSource(line, source string) bool {
	source = cleanLog(source)
	return source != "" && (strings.HasSuffix(line, " "+source) || strings.Contains(line, " "+source+": "))
}

func clip(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return strings.ToValidUTF8(text[:limit], "") + "\n…"
}

func applyUpdate(s Skill) UpdateResult {
	result := UpdateResult{}
	if err := installVerified(s, &result); err != nil {
		result.Error = err.Error()
	}
	return result
}

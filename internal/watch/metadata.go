package watch

import (
	"bufio"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

func readDescription(directory string) string {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return ""
	}
	defer root.Close()
	info, err := root.Lstat("SKILL.md")
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	file, err := root.Open("SKILL.md")
	if err != nil {
		return ""
	}
	defer file.Close()
	return parseDescription(file)
}

func parseDescription(file io.Reader) string {
	return cleanLog(readHeader(file).Description)
}

type skillHeader struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
}

func readHeader(file io.Reader) skillHeader {
	scanner := bufio.NewScanner(io.LimitReader(file, 64<<10))
	if !scanner.Scan() || strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\ufeff")) != "---" {
		return skillHeader{}
	}
	var header strings.Builder
	for scanner.Scan() {
		line := scanner.Text()
		if strings.TrimRight(line, " \t") == "---" {
			var metadata skillHeader
			if yaml.Unmarshal([]byte(header.String()), &metadata) != nil {
				return skillHeader{}
			}
			return metadata
		}
		header.WriteString(line)
		header.WriteByte('\n')
	}
	return skillHeader{}
}

func redactURL(raw string) string {
	uri, err := url.Parse(raw)
	if err != nil || uri.Hostname() == "" {
		return "[地址已隐藏]"
	}
	uri.User, uri.RawQuery, uri.Fragment, uri.ForceQuery = nil, "", "", false
	return uri.String()
}

var repoComponent = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// Convert known clone URLs to repository home pages. Never forward a clone
// credential, a query string, an arbitrary protocol or a local file path.
func browserURL(entry lockEntry) string {
	remote, err := gitRemote(entry)
	if err != nil {
		return ""
	}
	if sshRemote.MatchString(remote) {
		host, path, _ := strings.Cut(remote, ":")
		remote = "ssh://" + host + "/" + path
	}
	u, err := url.Parse(remote)
	if err != nil || u.RawPath != "" || u.Opaque != "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host != "github.com" && host != "gitlab.com" {
		allowed := false
		for _, trusted := range strings.Split(os.Getenv("SKILLDOCK_TRUSTED_HOSTS"), ",") {
			if strings.EqualFold(host, strings.TrimSpace(trusted)) {
				allowed = true
				break
			}
		}
		if !allowed || !repoComponent.MatchString(host) || strings.Contains(host, "..") {
			return ""
		}
	}
	if u.Port() != "" && u.Scheme != "ssh" && u.Port() != "443" {
		return ""
	}
	repository, _, _ := strings.Cut(strings.Trim(u.Path, "/"), "/-/")
	parts := strings.Split(repository, "/")
	if len(parts) < 2 {
		return ""
	}
	if host == "github.com" {
		parts = parts[:2]
	}
	parts[len(parts)-1] = strings.TrimSuffix(parts[len(parts)-1], ".git")
	for _, part := range parts {
		if !repoComponent.MatchString(part) || part == "." || part == ".." || tokenPattern.MatchString(part) {
			return ""
		}
	}
	return "https://" + host + "/" + strings.Join(parts, "/")
}

func (a *Controller) RepositoryURL(id string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	row, ok := a.findLocked(id)
	if !ok || row.RepositoryURL == "" {
		return "", errors.New("这条记录没有可打开的仓库地址。")
	}
	return row.RepositoryURL, nil
}

// Resolve the selected installation on the Go side. The UI cannot pass
// arbitrary files, URLs or shell arguments to the system file manager.
func (a *Controller) LocalDirectory(id string) (string, error) {
	a.mu.Lock()
	row, ok := a.findLocked(id)
	a.mu.Unlock()
	if !ok || !filepath.IsAbs(row.LocalPath) || filepath.Base(row.LocalPath) != row.Name {
		return "", errors.New("未找到该 Skill 的本地路径，请重新检查。")
	}
	dir, err := os.Stat(row.LocalPath)
	if err != nil || !dir.IsDir() {
		return "", errors.New("本地目录不存在或无法访问，请重新检查。")
	}
	return row.LocalPath, nil
}

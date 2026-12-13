package watch

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

type Location struct {
	Path  string `json:"path"`
	Agent string `json:"agent,omitempty"`
}

type skillDirectory struct {
	path, root, kind string
	agents           []string
}

func pathKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

func installedPathKey(path string) string {
	if canonical, err := physicalPath(path); err == nil {
		return pathKey(canonical)
	}
	return pathKey(path)
}

func discoverProject(root string, agents map[string][]string, directories *[]skillDirectory, warnings *[]string, addLock func(string, string, bool)) {
	// Most agents have a private dot-directory. Inspect its skills subtree
	// directly, avoiding walks through caches, conversations or settings.
	type agentPath struct {
		tail  string
		names []string
	}
	markers := make(map[string][]agentPath)
	for parent, names := range agents {
		first, rest, _ := strings.Cut(parent, "/")
		if parent == "" {
			first = "skills"
		} else {
			rest = filepath.Join(rest, "skills")
		}
		markers[first] = append(markers[first], agentPath{rest, names})
	}
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if len(*warnings) < 20 {
				*warnings = append(*warnings, "无法扫描 "+path+" · "+err.Error())
			}
			return nil
		}
		name := pathKey(d.Name())
		if entries, ok := markers[name]; ok && path != root && !d.Type().IsRegular() {
			for _, rule := range entries {
				*directories = append(*directories, skillDirectory{filepath.Join(path, rule.tail), filepath.Dir(path), "project", rule.names})
			}
			if d.IsDir() && (strings.HasPrefix(name, ".") || name == "skills") {
				return fs.SkipDir
			}
		}
		if d.IsDir() && path != root {
			switch name {
			case ".git", "node_modules", "vendor", "dist", "target", ".venv":
				return fs.SkipDir
			}
		}
		if name == "skills-lock.json" && d.Type().IsRegular() {
			addLock(path, filepath.Dir(path), false)
		}
		return nil
	})
}

func addDiscovered(directory skillDirectory, rows *[]Skill, indexed map[string][]int) {
	children, err := os.ReadDir(directory.path)
	if err != nil {
		return
	}
	for _, child := range children {
		if strings.HasPrefix(child.Name(), ".") {
			continue
		}
		localPath := filepath.Join(directory.path, child.Name())
		info, err := os.Stat(filepath.Join(localPath, "SKILL.md"))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		key := installedPathKey(localPath)
		locations := []Location{}
		for _, agent := range directory.agents {
			locations = append(locations, Location{Path: localPath, Agent: agent})
		}
		if len(locations) == 0 {
			locations = append(locations, Location{Path: localPath})
		}
		if matches := indexed[key]; len(matches) > 0 {
			for _, index := range matches {
				row := &(*rows)[index]
				for _, location := range locations {
					if !slices.Contains(row.Locations, location) {
						row.Locations = append(row.Locations, location)
					}
				}
			}
			continue
		}
		id := sha256.Sum256([]byte("local\x00" + key))
		indexed[key] = []int{len(*rows)}
		*rows = append(*rows, Skill{
			ID: hex.EncodeToString(id[:16]), Name: child.Name(), Root: directory.root, Kind: directory.kind,
			Global: directory.kind != "project", LocalPath: localPath, Locations: locations, Status: "local",
		})
	}
}

func repositoryOwner(entry lockEntry) string {
	remote, err := gitRemote(entry)
	if err != nil {
		return ""
	}
	var remotePath, host string
	if sshRemote.MatchString(remote) {
		host, remotePath, _ = strings.Cut(remote, ":")
		_, host, _ = strings.Cut(host, "@")
	} else {
		uri, err := url.Parse(remote)
		if err != nil {
			return ""
		}
		host, remotePath = uri.Hostname(), uri.Path
	}
	beforeRef, _, _ := strings.Cut(remotePath, "/-/")
	parts := strings.Split(strings.Trim(beforeRef, "/"), "/")
	if len(parts) < 2 {
		return ""
	}
	if strings.EqualFold(host, "github.com") || entry.SourceType == "github" {
		return parts[0]
	}
	return cleanLog(strings.Join(parts[:len(parts)-1], "/"))
}

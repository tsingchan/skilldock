package watch

import (
	"context"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type repoKey struct{ remote, ref string }

type checkout struct {
	once             sync.Once
	mu               sync.Mutex
	temp, path, head string
	err              error
}

// Lifetime is one check. Concurrent projects using the same source and ref
// compare against one checkout, including any required history fetches.
type repositoryPool struct {
	checkouts sync.Map
}

func (pool *repositoryPool) get(ctx context.Context, remote, ref string) (*checkout, error) {
	value, _ := pool.checkouts.LoadOrStore(repoKey{remote, ref}, &checkout{})
	repo := value.(*checkout)
	repo.once.Do(func() {
		repo.temp, repo.err = os.MkdirTemp("", "skilldock-git-")
		if repo.err != nil {
			return
		}
		repo.path = filepath.Join(repo.temp, "repo")
		repo.head, repo.err = fetchRepository(ctx, repo.path, remote, ref)
	})
	return repo, repo.err
}

func (pool *repositoryPool) close() {
	pool.checkouts.Range(func(_, value any) bool {
		if temp := value.(*checkout).temp; temp != "" {
			os.RemoveAll(temp)
		}
		return true
	})
}

type commitKey struct{ remote, ref, directory, revision string }
type cachedCommit struct {
	info    *CommitInfo
	expires time.Time
}

// Load metadata only for a selected skill without an existing diff. Serialize
// lookups and avoid repeated Git requests when toggling between projects.
func (a *Controller) Latest(id string) *CommitInfo {
	a.mu.Lock()
	s, ok := a.findLocked(id)
	a.mu.Unlock()
	if !ok || s.Latest != nil || s.Missing || s.Status == "renamed" || s.Status == "unsupported" || s.Status == "unverified" {
		return s.Latest
	}
	remote, err := gitRemote(s.entry)
	skillPath := strings.ReplaceAll(s.entry.SkillPath, "\\", "/")
	if err != nil || !fs.ValidPath(skillPath) || path.Base(skillPath) != "SKILL.md" {
		return nil
	}
	key := commitKey{remote: remote, ref: s.entry.Ref, directory: path.Dir(skillPath)}
	if key.ref == "" {
		key.ref = "HEAD"
	}
	a.commitLookup.Lock()
	defer a.commitLookup.Unlock()
	a.mu.Lock()
	current, active := a.findLocked(id)
	key.revision = a.heads[repoKey{key.remote, key.ref}]
	a.mu.Unlock()
	if !active || current.entry != s.entry || current.Latest != nil || a.ctx.Err() != nil {
		return current.Latest
	}
	if key.revision == "" {
		key.revision = s.entry.Commit
	}
	if saved, found := a.commits[key]; found && time.Now().Before(saved.expires) {
		return saved.info
	}
	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
	defer cancel()
	pool := &repositoryPool{}
	defer pool.close()
	repo, err := pool.get(ctx, remote, key.ref)
	var info *CommitInfo
	if err == nil {
		info = latestCommit(ctx, repo.path, remote, key.ref, repo.head, key.directory)
	}
	if a.commits == nil || len(a.commits) >= 256 {
		a.commits = make(map[commitKey]cachedCommit)
	}
	ttl := 30 * time.Minute
	if info == nil {
		ttl = 2 * time.Minute
	}
	a.commits[key] = cachedCommit{info: info, expires: time.Now().Add(ttl)}
	return info
}

package watch

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"
)

// Check the package contents locally and ask each Git ref for just its ID.
// Only a previously verified result for the same lock, content and ref may
// skip the CLI. A failed probe always falls back to the ordinary check.
func reusableResults(ctx context.Context, scheduled bool, rows, prior []Skill, previousHeads map[repoKey]string) (map[int]Skill, map[repoKey]string) {
	heads := make(map[repoKey]string)
	reused := make(map[int]Skill)
	groups := make(map[repoKey][]int)
	for i := range rows {
		row := &rows[i]
		if row.Status != "pending" || ctx.Err() != nil {
			continue
		}
		remote, err := gitRemote(row.entry)
		if err != nil {
			continue
		}
		files, err := installedSnapshot(row.installedDir())
		if row.Missing && errors.Is(err, os.ErrNotExist) {
			// A lock-only project (common with sparse checkouts) need not
			// download the whole repo every hour. Detect new partial files too.
			row.localDigest = "absent"
		} else if err != nil {
			continue
		} else {
			row.localDigest = folderDigest(files)
		}
		key := repoKey{remote, row.entry.Ref}
		if key.ref == "" {
			key.ref = "HEAD"
		}
		groups[key] = append(groups[key], i)
	}
	if !scheduled || len(prior) == 0 {
		return reused, heads
	}
	byID := make(map[string]Skill, len(prior))
	for _, s := range prior {
		byID[s.ID] = s
	}
	heads = probeRefs(ctx, groups)
	for key, indexes := range groups {
		head := heads[key]
		if head == "" {
			continue
		}
		for _, index := range indexes {
			s := rows[index]
			old, exists := byID[s.ID]
			if !exists || old.entry != s.entry || old.localDigest != s.localDigest || old.Missing != s.Missing ||
				old.Missing && old.Status != "renamed" && old.Status != "repair" ||
				old.Status == "error" || old.Status == "unverified" || old.Status == "pending" {
				continue
			}
			known := previousHeads[key]
			if known == "" && old.Status == "current" {
				known = old.entry.Commit
			}
			if known == head {
				reused[index] = old
			}
		}
	}
	return reused, heads
}

func probeRefs(ctx context.Context, groups map[repoKey][]int) map[repoKey]string {
	queue := make(chan repoKey, len(groups))
	for key := range groups {
		queue <- key
	}
	close(queue)
	var wg sync.WaitGroup
	var mu sync.Mutex
	result := make(map[repoKey]string)
	for range min(2, len(groups)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for key := range queue {
				if ctx.Err() != nil {
					return
				}
				if head := probeRef(ctx, key); head != "" {
					mu.Lock()
					result[key] = head
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	return result
}

func probeRef(parent context.Context, key repoKey) string {
	if strings.HasPrefix(key.ref, "-") || strings.ContainsAny(key.ref, "*?[:\r\n\x00") {
		return ""
	}
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	data, err := runGit(ctx, os.TempDir(), 4096, "ls-remote", "--exit-code", "--", key.remote, key.ref)
	if err != nil {
		return ""
	}
	fields := strings.Fields(string(data))
	if len(fields) != 2 || !shaPattern.MatchString(fields[0]) {
		return ""
	}
	if fields[1] != key.ref && fields[1] != "refs/heads/"+key.ref && fields[1] != "refs/tags/"+key.ref {
		return ""
	}
	return fields[0]
}

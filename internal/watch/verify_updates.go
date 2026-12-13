package watch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

// The CLI's lock and remote hints identify candidates. Publish an update and
// its preview together, based on an actual comparison against one Git commit.
func verifyUpdates(rows []Skill, compare func(context.Context, Skill) (Difference, error), parent context.Context) map[string]Difference {
	jobs := make(chan int, len(rows))
	for index, s := range rows {
		if s.Status == "update" || (s.Modified || s.Missing) && s.Status == "current" {
			jobs <- index
		}
	}
	count := len(jobs)
	close(jobs)
	type result struct {
		index int
		diff  Difference
		err   error
	}
	results := make(chan result, count)
	for range min(2, count) {
		go func() {
			for index := range jobs {
				ctx, cancel := context.WithTimeout(parent, 45*time.Second)
				diff, err := compare(ctx, rows[index])
				cancel()
				results <- result{index, diff, err}
			}
		}()
	}
	saved := make(map[string]Difference, count)
	for range count {
		result := <-results
		row := &rows[result.index]
		row.ProtectedFiles = result.diff.protected
		row.UpdateBlocked = result.diff.blocked
		row.Latest = result.diff.Latest
		row.plan = result.diff.plan
		if row.plan != nil || result.diff.ComparisonOnly && len(row.ProtectedFiles) > 0 && result.diff.blocked == "" {
			row.Modified, row.MissingBaseline = false, false
		}
		switch {
		case result.err != nil:
			row.Status, row.Message = "unverified", "暂时无法确认文件差异。"+clip(result.err.Error(), 420)
		case row.Missing:
			row.Status = "repair"
			if row.plan == nil && row.UpdateBlocked == "" {
				row.UpdateBlocked = "未能确认补装文件清单，已暂停写入。"
			}
		case len(result.diff.Files) == 0:
			row.Status = "current"
			row.MatchesUpstream = result.diff.ComparisonOnly && len(row.ProtectedFiles) == 0
		case result.diff.ComparisonOnly || row.UpdateBlocked != "":
			row.Status = "different"
			if result.diff.ComparisonOnly {
				row.DifferenceHint = summarizeDifference(result.diff.Files)
			}
			saved[row.ID] = result.diff
		default:
			row.Status = "update"
			// Bind an update to the exact version and local snapshot the user
			// reviewed. An identical scheduled recheck can keep the same key.
			sum := sha256.Sum256([]byte(row.ID + "\x00" + row.localDigest + "\x00" + result.diff.From + "\x00" + result.diff.To + "\x00" + row.entry.SkillPath))
			row.UpdateKey = hex.EncodeToString(sum[:])
			saved[row.ID] = result.diff
		}
	}
	return saved
}

func summarizeDifference(files []FileChange) string {
	if len(files) != 1 {
		return fmt.Sprintf("本机与上游有 %d 个文件不同。", len(files))
	}
	file := files[0]
	switch file.Kind {
	case "removed":
		return "本机多了 " + file.Path + "。"
	case "added":
		return "上游多了 " + file.Path + "。"
	default:
		return file.Path + " 的内容不同。"
	}
}

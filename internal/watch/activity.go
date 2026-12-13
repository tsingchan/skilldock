package watch

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
)

type checkTrigger string

const (
	launchCheck    checkTrigger = "启动检查"
	manualCheck    checkTrigger = "手动检查"
	scheduledCheck checkTrigger = "定时检查"
	scopeCheck     checkTrigger = "扫描范围变更后检查"
	agentCheck     checkTrigger = "Agent 变更后检查"
	updatedCheck   checkTrigger = "更新后复查"
	removalCheck   checkTrigger = "移除后复查"
	restoreCheck   checkTrigger = "恢复后复查"
	repairCheck    checkTrigger = "补装操作后复查"
)

func countText(n int) string { return fmt.Sprintf("%d 项", n) }

func activityName(raw string) string {
	if strings.Contains(raw, "://") || strings.ContainsAny(raw, "?=\\/") || tokenPattern.MatchString(raw) {
		return "名称已隐藏"
	}
	raw = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return -1
		}
		return r
	}, raw)
	return clip(raw, 180)
}

func folderName(path string) string {
	if path == "" || strings.Contains(path, "://") {
		return ""
	}
	return activityName(filepath.Base(filepath.Clean(path)))
}

func shortCommit(value string) string {
	if shaPattern.MatchString(value) {
		return value[:10]
	}
	return ""
}

func scopeName(kind, root string) string {
	switch kind {
	case "project":
		if root == "" {
			return "项目级"
		}
		return "项目级 · " + folderName(root)
	case "agent":
		return "Agent 专属"
	case "user":
		return "用户共享"
	}
	return ""
}

func activityItem(s Skill) ActivityItem {
	scope := scopeName(s.Kind, s.Root)
	if s.Kind == "agent" && len(s.Locations) > 0 && s.Locations[0].Agent != "" {
		scope += " · " + activityName(s.Locations[0].Agent)
	}
	return ActivityItem{ID: s.ID, Scope: scope, Name: activityName(s.Name), From: shortCommit(s.Commit), Protected: len(s.ProtectedFiles)}
}

func finding(s Skill) string {
	switch {
	case s.Status == "renamed":
		return "已更名为 " + activityName(s.Replacement)
	case s.Status == "repair" && s.UpdateBlocked != "":
		return "补装已暂停"
	case s.Status == "repair":
		return "仅有安装记录"
	case s.Status == "error":
		return "检查失败"
	case s.Status == "unverified":
		return "差异待核实"
	case s.Status == "unsupported":
		return "无法自动检查"
	case s.Missing:
		return "安装文件缺失"
	case s.UpdateBlocked != "":
		return "已暂停更新"
	case s.Status == "different":
		return "与上游不同"
	case s.Status == "update":
		return "有更新"
	case s.MatchesUpstream:
		return "与上游一致"
	case s.Modified:
		return "安装记录不符"
	case s.Status == "local":
		return "仅本地"
	case len(s.ProtectedFiles) > 0:
		return "保留本机文件"
	}
	return "已是最新"
}

func (a *Controller) logCheck(trigger checkTrigger, start time.Time, state Dashboard, diffs map[string]Difference) {
	if a.history == nil {
		return
	}
	e := Activity{Kind: "check", Title: string(trigger), Started: start.UTC(), At: state.Checked.UTC()}
	updates, attention, failed := 0, 0, 0
	for _, s := range state.Skills {
		item := activityItem(s)
		item.State = finding(s)
		if d, ok := diffs[s.ID]; ok {
			item.To = shortCommit(d.To)
			item.Files = len(d.Files)
		}
		item.Attention = s.Status == "renamed" || s.UpdateBlocked != "" || s.Modified && !s.MatchesUpstream || s.Missing || s.Status == "error" || s.Status == "unverified" || s.Status == "unsupported"
		if s.Status == "update" && s.UpdateKey != "" {
			updates++
		}
		if item.Attention {
			attention++
		}
		if s.Status == "error" || s.Status == "unverified" {
			failed++
		}
		e.Items = append(e.Items, item)
	}
	e.Summary = fmt.Sprintf("共 %d 项 · %d 项可更新 · %d 项需关注", len(state.Skills), updates, attention)
	if failed > 0 {
		e.Summary += " · " + countText(failed) + "未核实"
	}
	if len(state.Warnings) > 0 {
		e.Summary += fmt.Sprintf(" · %d 条扫描提示", len(state.Warnings))
		for _, warning := range state.Warnings {
			area, _, _ := strings.Cut(warning, " · ")
			note := "部分目录未能扫描，请检查访问权限。"
			if path, ok := strings.CutPrefix(area, "无法读取 "); ok {
				note = "无法读取安装记录 · " + folderName(filepath.Dir(path))
			} else if strings.HasPrefix(warning, "可以浏览本机清单") {
				note = "运行环境不完整，请在应用设置中检查 Git、Node.js 和 npm。"
			}
			if !slices.Contains(e.Notes, note) {
				e.Notes = append(e.Notes, note)
			}
		}
	}
	if attention > 0 || len(state.Warnings) > 0 {
		e.Result = "attention"
	}
	if failed > 0 && failed == len(state.Skills) {
		e.Result = "failed"
	}
	a.record(e)
}

// Persist only fixed descriptions. Git errors and CLI output can contain
// credentials, private paths, file contents or other untrusted strings.
func failureSummary(err error) string {
	if errors.Is(err, fs.ErrPermission) {
		return "没有足够的文件访问权限"
	}
	if errors.Is(err, fs.ErrNotExist) {
		return "未找到所需文件或目录"
	}
	text := err.Error()
	switch {
	case strings.Contains(text, "已在扫描列表"):
		return "该目录已在扫描列表中，未重复添加"
	case strings.Contains(text, "配置") || strings.Contains(text, "备份") || strings.Contains(text, "本机文件"):
		return "本机文件或备份未通过核对，请检查文件状态"
	case strings.Contains(text, "预览") || strings.Contains(text, "变化") || strings.Contains(text, "失效"):
		return "记录或文件已变化，请重新检查后再试"
	case strings.Contains(text, "占用") || strings.Contains(text, "重名") || strings.Contains(text, "同名"):
		return "原位置或同名记录已存在，未覆盖"
	case strings.Contains(text, "准备更新") || strings.Contains(text, "下载"):
		return "无法准备更新，请检查来源和网络"
	case strings.Contains(text, "目录"):
		return "请检查目录路径和访问权限"
	case strings.Contains(text, "任务") || strings.Contains(text, "稍后"):
		return "有其他任务正在执行"
	}
	return "操作未完成，请核对当前状态"
}

func (a *Controller) logOperation(e Activity, err error) {
	if err != nil {
		e.Result = "failed"
		e.Summary = failureSummary(err)
	}
	a.record(e)
}

func (a *Controller) logInstall(title string, s Skill, start time.Time, outcome UpdateResult) {
	if a.history == nil {
		return
	}
	item := activityItem(s)
	e := Activity{Title: title, Target: item.Name, Scope: item.Scope, Started: start.UTC()}
	if outcome.Error != "" {
		a.logOperation(e, errors.New(outcome.Error))
		return
	}
	e.Summary = "操作完成"
	if title == "撤销补装" {
		e.Summary = "已移除补装文件并恢复原记录"
	} else if s.plan != nil {
		item.To = shortCommit(s.plan.commit)
		for name, sum := range s.plan.after {
			if !slices.Contains(s.ProtectedFiles, name) && s.plan.before[name] != sum {
				item.Files++
			}
		}
		for name := range s.plan.before {
			if _, ok := s.plan.after[name]; !ok && !slices.Contains(s.ProtectedFiles, name) {
				item.Files++
			}
		}
		e.Summary = fmt.Sprintf("变更 %d 个文件", item.Files)
		item.Protected = len(outcome.Preserved)
		if item.Protected > 0 {
			e.Summary += fmt.Sprintf(" · 已保护 %d 个本机文件", item.Protected)
		}
	}
	if outcome.BackupWarning != "" {
		e.Result = "attention"
		e.Summary += " · 备份清理需关注"
	}
	e.Items = []ActivityItem{item}
	a.record(e)
}

func (a *Controller) RecordSetting(name, value string, err error) {
	a.logOperation(Activity{Title: "调整设置", Target: name, Summary: value}, err)
}

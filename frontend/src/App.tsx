import { useCallback, useEffect, useRef, useState } from "react";
import type { FormEvent, ReactNode } from "react";
import {
  ArrowDownToLine, ArrowUpRight, Bell, BellOff, Boxes, Check, ChevronDown, ChevronRight, CircleAlert,
  Clock3, Code2, ExternalLink, FileDiff, Folder, FolderOpen, GitFork, Globe2, Layers3, ListFilter,
  LogOut, Package, Plus, RefreshCw, Search, Settings2, Terminal, Undo2, X, ArchiveRestore, Trash2, History,
} from "lucide-react";
import { api, desktop } from "./transport";
import type { Agent, AppInfo, CommitInfo, Dashboard, Difference, Reminder, Skill, ToolStatus, UpdateResult } from "./transport";
import { AgentPicker } from "./AgentPicker";
import { SkillActions } from "./SkillActions";
import { DirectoryCheck } from "./DirectoryCheck";
import { ProgressRing } from "./ProgressRing";
import { ActivityHistoryView } from "./ActivityHistory";
import "./activity.css";
import type { Action } from "./SkillActions";
import type { RepairPreview, ScanImpact, ScanRemoval } from "./transport";

type Scope = "all" | "updates" | "user" | "agent" | "project" | "attention";
type Preview = { skill: Skill; result?: Difference; error?: string };
type Outcome = UpdateResult & { id: string; message?: string };
type Repair = { skill: Skill; undo: boolean; plan?: RepairPreview; error?: string; checked?: string };
type DirectoryRemoval = { action: ScanRemoval; path: string; impact?: ScanImpact; error?: string };
const filters = [
  { id: "all", label: "全部 Skills", icon: Layers3 },
  { id: "updates", label: "有更新", icon: ArrowUpRight },
  { id: "user", label: "用户共享", icon: Globe2 },
  { id: "agent", label: "Agent 专属", icon: Terminal },
  { id: "project", label: "项目级", icon: FolderOpen },
  { id: "attention", label: "需关注", icon: CircleAlert },
] as const;
const fileLabels = { added: "新增", removed: "删除", changed: "修改" };
const comparisonLabels = { added: "仅上游", removed: "仅本机", changed: "内容不同" };
const noSkills: Skill[] = [];
const scopeLabels = { user: "用户共享", agent: "Agent 专属", project: "项目级" };
const intervals = [
  { minutes: 30, label: "每 30 分钟" }, { minutes: 60, label: "每小时" },
  { minutes: 120, label: "每 2 小时" }, { minutes: 240, label: "每 4 小时" },
  { minutes: 480, label: "每 8 小时" }, { minutes: 0, label: "仅启动时和手动" },
];

function agentsOf(skill: Skill) {
  return [...new Set((skill.locations ?? []).flatMap(({ agent }) => agent ? [agent] : []))];
}

function LinkedPaths({ skill }: { skill: Skill }) {
  const aliases = new Map<string, string[]>();
  for (const location of skill.locations ?? []) {
    if (location.path === skill.localPath) continue;
    const names = aliases.get(location.path) ?? [];
    if (location.agent) names.push(location.agent);
    aliases.set(location.path, names);
  }
  if (!aliases.size) return null;
  return <details className="linked-paths"><summary>其他发现路径</summary>
    <ul>{[...aliases].map(([path, names]) => <li key={path}><strong>{names.join("、")}</strong><code>{path}</code></li>)}</ul>
  </details>;
}

function timeLabel(value: string) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : new Intl.DateTimeFormat("zh-CN", {
    year: "numeric", month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit",
  }).format(date);
}

function LatestCommit({ skill, checked }: { skill: Skill; checked?: string }) {
  const [loaded, setLoaded] = useState<CommitInfo | null>();
  const eligible = skill.managed && !skill.missing && !["unsupported", "unverified", "renamed", "error"].includes(skill.status);
  useEffect(() => {
    if (skill.latest || !eligible || !checked || checked.startsWith("0001")) return;
    let disposed = false;
    let requested = false;
    const lookup = () => {
      if (requested) return;
      if (document.hidden) return;
      requested = true;
      void api.latest(skill.id).then((result) => { if (!disposed) setLoaded(result); })
        .catch(() => { if (!disposed) setLoaded(null); });
    };
    const wait = window.setTimeout(lookup, 500);
    document.addEventListener("visibilitychange", lookup);
    return () => {
      disposed = true;
      window.clearTimeout(wait);
      document.removeEventListener("visibilitychange", lookup);
    };
  }, [skill.id, skill.latest, eligible, checked]);
  const latest = skill.latest || loaded;
  if (!eligible) return null;
  if (!latest) return <div><dt>最近提交</dt><dd>{loaded === null ? "暂未查到" : "正在查询…"}</dd></div>;
  return <div><dt>{latest.precise ? "最近提交" : "分支提交"}</dt>
    <dd className="latest-commit">
      <strong>{latest.committer || "提交人未记录"}</strong>
      {latest.author && latest.author !== latest.committer && <span>作者 {latest.author}</span>}
      <span>{timeLabel(latest.time)} · <code title={latest.hash}>{latest.hash.slice(0, 8)}</code></span>
      <span className="commit-subject" title={latest.subject}>{latest.subject}</span>
    </dd>
  </div>;
}

function attention(skill: Skill) {
  return skill.status === "renamed" || Boolean(skill.updateBlocked) || (skill.modified && !skill.matchesUpstream) || skill.missing || skill.status === "error" ||
    skill.status === "unsupported" || skill.status === "unverified";
}

function status(skill: Skill) {
  if (skill.status === "renamed") return { label: "上游已更名", tone: "warn" };
  if (skill.status === "repair") return { label: skill.updateBlocked ? "补装已暂停" : "仅有安装记录", tone: "warn" };
  if (skill.matchesUpstream) return { label: "与上游一致", tone: "neutral" };
  if (skill.updateBlocked) return { label: "已暂停更新", tone: "warn" };
  if (skill.status === "current" && skill.protectedFiles?.length) return { label: "保留本机文件", tone: "neutral" };
  if (skill.status === "different") return { label: "与上游不同", tone: "warn" };
  if (skill.missingBaseline) return { label: "缺少校验记录", tone: "warn" };
  if (skill.modified) return { label: "安装记录不符", tone: "warn" };
  if (skill.status === "update") return { label: "有更新", tone: "positive" };
  if (skill.status === "error") return { label: "检查失败", tone: "warn" };
  if (skill.status === "unverified") return { label: "差异待核实", tone: "warn" };
  if (skill.status === "unsupported") return { label: "无法自动检查", tone: "neutral" };
  if (skill.missing) return { label: "安装文件缺失", tone: "warn" };
  if (skill.status === "local") return { label: "仅本地", tone: "neutral" };
  return skill.status === "current" ? { label: "已是最新", tone: "neutral" } : { label: "待检查", tone: "neutral" };
}

function ExecutionDetails({ result }: { result: UpdateResult }) {
  const { execution, log } = result;
  if (!execution && !log) return null;
  return <details className="execution-details"><summary>执行命令与日志</summary>
    {execution && <dl>
      <div><dt>工具</dt><dd>官方 {execution.tool} CLI</dd></div>
      <div><dt>执行命令</dt><dd><code>{execution.args.map((arg) => /\s/.test(arg) ? '"' + arg + '"' : arg).join(" ")}</code></dd></div>
      <div><dt>工作目录</dt><dd><code>{execution.directory}</code></dd></div>
      {execution.exitCode !== undefined && <div><dt>退出码</dt><dd>{execution.exitCode}</dd></div>}
    </dl>}
    {log && <pre aria-label="命令输出">{log}</pre>}
  </details>;
}

function sourceLabel(skill: Skill) {
  const source = skill.repositoryUrl || skill.source;
  return source.replace(/^(https?:\/\/|ssh:\/\/)/, "").replace(/^git@([^:]+):/, "$1/").replace(/\.git$/, "");
}

function Description({ text }: { text: string }) {
  const [expanded, setExpanded] = useState(false);
  const [overflows, setOverflows] = useState(false);
  const paragraph = useRef<HTMLParagraphElement>(null);
  useEffect(() => {
    const node = paragraph.current;
    if (!node || expanded) return;
    const measure = () => setOverflows(node.scrollHeight > node.clientHeight + 1);
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(node);
    return () => observer.disconnect();
  }, [expanded, text]);
  return <div className="skill-description">
    <p ref={paragraph} className={expanded ? "" : "collapsed"}>{text}</p>
    {(expanded || overflows) && <button type="button" aria-expanded={expanded}
      onClick={() => setExpanded(!expanded)}>{expanded ? "收起介绍" : "展开介绍"}</button>}
  </div>;
}

function InstallationNote({ skill }: { skill: Skill }) {
  if (skill.status === "repair") return skill.updateBlocked
    ? <div className="warning">{skill.updateBlocked}</div>
    : <p className="install-note">有安装记录，但在记录路径下没有找到 <code>SKILL.md</code>。如果这里不需要这个 Skill，可以保持现状。补装会下载上游版本，可能和原来不同。</p>;
  if (skill.updateBlocked) return <div className="warning">
    <p>{skill.updateBlocked}</p>
    {skill.differenceHint && <p>{skill.differenceHint}</p>}
    {skill.protectedFiles?.length ? <p>保护的本机文件：{skill.protectedFiles.join("、")}</p> : null}
  </div>;
  if (skill.protectedFiles?.length && (skill.status === "update" || skill.status === "current")) {
    return <p className="install-note">
      {skill.status === "update" ? "更新前会备份，更新后会核对并保留 " : "上游文件已是最新，本机另有 "}<strong>{skill.protectedFiles.join("、")}</strong>。
    </p>;
  }
  if (skill.matchesUpstream) {
    return <p className="install-note">本机文件与上游一致，无需更新。项目的安装记录未通过校验。</p>;
  }
  if (!skill.modified) return skill.message ? <div className="warning">{skill.message}</div> : null;
  const explanation = skill.missingBaseline
    ? "项目锁文件缺少校验值，无法核对安装时的内容。"
    : "当前文件与项目安装记录（skills-lock.json）未能匹配。旧记录或文件改动都可能造成这种情况。";
  return <div className="warning">
    <p>{explanation}</p>
    {skill.status === "different" && <p>{skill.differenceHint}缺少安装时的提交，无法判断哪一边改过。</p>}
    {skill.status === "update" && <p>可以预览安装时的提交与上游之间的差异。</p>}
    {skill.message && <p>{skill.message}</p>}
    <p>为保护本机文件，已暂停一键更新。</p>
  </div>;
}

function lastFolder(root: string) {
  return root.split(/[\\/]/).filter(Boolean).at(-1) || root;
}

function errorMessage(error: unknown) {
  return error instanceof Error ? error.message : String(error);
}

function ScopeBadge({ skill }: { skill: Skill }) {
  const label = status(skill);
  const hint = skill.updateBlocked || (skill.matchesUpstream ? "已核对本机与上游文件内容。" :
    skill.modified ? "项目安装记录与当前文件未能匹配，点击查看原因。" : undefined);
  return <span className={"badge " + label.tone} title={hint}><i />{label.label}</span>;
}

function Modal({ title, children, close, wide = false }: { title: string; children: ReactNode; close: () => void; wide?: boolean }) {
  const element = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const dialog = element.current;
    dialog?.showModal();
    return () => dialog?.close();
  }, []);
  return <dialog ref={element} className={wide ? "modal wide" : "modal"} aria-label={title}
    onCancel={(event) => { event.preventDefault(); close(); }}>
    <header className="modal-header">
      <h2>{title}</h2>
      <button type="button" className="icon-button" aria-label="关闭" onClick={close}><X size={19} /></button>
    </header>
    {children}
  </dialog>;
}

export function App() {
  const [state, setState] = useState<Dashboard | null>(null);
  const [appInfo, setAppInfo] = useState<AppInfo>();
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [settingsBusy, setSettingsBusy] = useState(false);
  const [settingsError, setSettingsError] = useState("");
  const [tools, setTools] = useState<ToolStatus[]>();
  const [activeFilter, setFilter] = useState<Scope>("all");
  const [activeAgent, setAgent] = useState("");
  const [manageAgents, setManageAgents] = useState(false);
  const [projectLayout, setProjectLayout] = useState<"groups" | "flat">("groups");
  const [collapsed, setCollapsed] = useState<Set<string>>(() => new Set());
  const [query, setQuery] = useState("");
  const [selectedID, setSelectedID] = useState<string>();
  const [notify, setNotify] = useState(false);
  const [notice, setNotice] = useState("");
  const [reminder, setReminder] = useState<Reminder>();
  const [bridgeError, setBridgeError] = useState("");
  const [preview, setPreview] = useState<Preview>();
  const [repair, setRepair] = useState<Repair>();
  const [action, setAction] = useState<Action>();
  const [historySearch, setHistorySearch] = useState<string>();
  const [outcome, setOutcome] = useState<Outcome>();
  const [applying, setApplying] = useState<string>();
  const [addOpen, setAddOpen] = useState(false);
  const [path, setPath] = useState("");
  const [pathError, setPathError] = useState("");
  const [pathBusy, setPathBusy] = useState(false);
  const [directoryRemoval, setDirectoryRemoval] = useState<DirectoryRemoval>();
  const [scanUndo, setScanUndo] = useState<{ token: string; label: string }>();
  const checkControl = useRef<HTMLDivElement>(null);
  const scanRequest = useRef(0);
  const [checkPressed, setCheckPressed] = useState(false);
  const latestRequest = useRef(0);
  const diffRequest = useRef(0);
  const searchInput = useRef<HTMLInputElement>(null);
  const seen = useRef(new Set<string>());

  const refresh = useCallback(async () => {
    const request = ++latestRequest.current;
    try {
      const snapshot = await api.state();
      if (request !== latestRequest.current) return;
      setState(snapshot);
      setBridgeError("");
    } catch (error) {
      if (request === latestRequest.current) setBridgeError(errorMessage(error));
    }
  }, []);

  const navigate = useCallback(async () => {
    if (!desktop) return;
    try {
      const target = await api.navigation();
      if (!target) return;
      setReminder(undefined);
      setQuery("");
      setAgent("");
      setFilter(target.updates ? "updates" : "all");
      setSelectedID(target.id);
      diffRequest.current++;
      setPreview(undefined);
      setRepair(undefined);
      setAction(undefined);
      setHistorySearch(undefined);
      setAddOpen(false);
      scanRequest.current++;
      setDirectoryRemoval(undefined);
      setSettingsOpen(false);
      setManageAgents(false);
      await refresh();
    } catch {
      // A later event or state refresh can retry after the window resumes.
    }
  }, [refresh]);

  const receiveReminder = useCallback(async () => {
    if (!desktop) return;
    const pending = await api.reminder().catch(() => null);
    if (pending) setReminder(pending);
  }, []);

  useEffect(() => {
    if (!reminder) return;
    const timer = window.setTimeout(() => setReminder(undefined), 14000);
    return () => window.clearTimeout(timer);
  }, [reminder]);

  useEffect(() => {
    if (!desktop || !state?.running) return;
    const timer = window.setInterval(() => { if (!document.hidden) void refresh(); }, 2200);
    return () => window.clearInterval(timer);
  }, [state?.running, refresh]);

  useEffect(() => {
    let disposed = false;
    let stopListen: (() => void) | undefined;
    void refresh();
    void api.info().then((value) => { if (!disposed) setAppInfo(value); }).catch(() => {});
    void api.notify().then((value) => { if (!disposed) setNotify(value); }).catch(() => {});
    void api.listen(() => { void refresh(); }, setNotice, () => { void navigate(); }, receiveReminder).then((stop) => {
      if (disposed) stop();
      else { stopListen = stop; void refresh(); void navigate(); void receiveReminder(); }
    }).catch((error: unknown) => setBridgeError(errorMessage(error)));
    return () => { disposed = true; stopListen?.(); };
  }, [refresh, navigate, receiveReminder]);

  useEffect(() => {
    if (!notice) return;
    const timeout = window.setTimeout(() => setNotice(""), 5000);
    return () => window.clearTimeout(timeout);
  }, [notice]);

  useEffect(() => {
    if (!scanUndo) return;
    const timer = window.setTimeout(() => setScanUndo(undefined), 8000);
    return () => window.clearTimeout(timer);
  }, [scanUndo]);

  useEffect(() => {
    function searchShortcut(event: KeyboardEvent) {
      if (event.key.toLowerCase() === "f" && (event.ctrlKey || event.metaKey) && !document.querySelector("dialog[open]")) {
        event.preventDefault();
        searchInput.current?.focus();
      }
    }
    window.addEventListener("keydown", searchShortcut);
    return () => window.removeEventListener("keydown", searchShortcut);
  }, []);

  const skills = state?.skills ?? noSkills;
  const updates = skills.filter((skill) => skill.status === "update" && !!skill.updateKey);
  const currentPreviewSkill = preview && skills.find((item) => item.id === preview.skill.id);
  const stalePreview = preview && (!currentPreviewSkill || preview.skill.updateKey !== currentPreviewSkill.updateKey ||
    preview.skill.status !== currentPreviewSkill.status);
  const attentionCount = skills.filter(attention).length;
  const counts: Record<Scope, number> = {
    all: skills.length, updates: updates.length, attention: attentionCount,
    user: skills.filter((skill) => skill.kind === "user").length,
    agent: skills.filter((skill) => skill.kind === "agent").length,
    project: skills.filter((skill) => skill.kind === "project").length,
  };
  const running = state?.running || "";
  const checked = Boolean(state?.checked && !state.checked.startsWith("0001"));
  const normalizedQuery = query.trim().toLowerCase();
  const hasFilters = Boolean(normalizedQuery || activeAgent);
  const visible = skills.filter((skill) => {
    if (activeAgent && !agentsOf(skill).includes(activeAgent) ||
        activeFilter === "updates" && !skill.updateKey ||
        (activeFilter === "user" || activeFilter === "agent" || activeFilter === "project") && skill.kind !== activeFilter ||
        activeFilter === "attention" && !attention(skill)) return false;
    return [skill.name, skill.replacement ?? "", skill.localPath, skill.source, skill.owner ?? "", skill.description ?? ""].some((value) => value.toLowerCase().includes(normalizedQuery));
  });
  const grouped = activeFilter === "project" && projectLayout === "groups";
  const projects = new Map<string, Skill[]>();
  if (activeFilter === "project") {
    for (const skill of visible) {
      const group = projects.get(skill.root);
      if (group) group.push(skill);
      else projects.set(skill.root, [skill]);
    }
  }
  const projectGroups = [...projects].sort(([left], [right]) => left.localeCompare(right));
  const shown = grouped ? visible.filter((skill) => !collapsed.has(skill.root)) : visible;
  const selected = shown.find((skill) => skill.id === selectedID) ?? shown.find((skill) => skill.status === "update") ?? shown[0];

  useEffect(() => {
    if (desktop || !notify || !state || state.running || state.checked.startsWith("0001")) return;
    const pending = (state.skills ?? []).filter((skill) => skill.updateKey);
    const fresh = pending.filter((skill) => !seen.current.has(skill.updateKey!));
    seen.current = new Set(pending.map((skill) => skill.updateKey!));
    if (fresh.length && typeof Notification !== "undefined") {
      try {
        const notification = new Notification(fresh.length + " 个 Skill 有更新", { body: fresh.slice(0, 4).map((skill) => skill.name).join("、") });
        notification.onclick = () => {
          window.focus();
          setAgent("");
          setQuery("");
          setFilter(fresh.length === 1 ? "all" : "updates");
          setSelectedID(fresh.length === 1 ? fresh[0]?.id : undefined);
        };
      }
      catch { setNotice(fresh.length + " 个 Skill 有更新"); }
    }
  }, [notify, state]);

  async function check() {
    setCheckPressed(true);
    try {
      if (!await api.check()) setNotice("已有检查或更新正在进行。");
      await refresh();
    } catch (error) { setNotice(errorMessage(error)); }
    finally { setCheckPressed(false); }
  }

  async function inspect(skill: Skill) {
    const request = ++diffRequest.current;
    setOutcome(undefined);
    setPreview({ skill });
    try {
      const result = await api.diff(skill.id);
      if (request === diffRequest.current) setPreview({ skill, result });
    } catch (error) {
      if (request === diffRequest.current) setPreview({ skill, error: errorMessage(error) });
    }
  }

  function closePreview() {
    diffRequest.current++;
    setPreview(undefined);
  }

  async function showRepair(skill: Skill, undo = false) {
    const request = ++diffRequest.current;
    setRepair({ skill, undo });
    setOutcome(undefined);
    try {
      const plan = await api.previewRepair(skill.id, undo);
      if (request === diffRequest.current) setRepair({ skill, undo, plan, checked: state?.checked });
    } catch (error) {
      if (request === diffRequest.current) setRepair({ skill, undo, error: errorMessage(error) });
    }
  }

  function cancelRepair() {
    if (applying) return;
    diffRequest.current++;
    setRepair(undefined);
  }

  async function confirmRepair() {
    if (!repair?.plan || applying || running || repair.checked !== state?.checked) return;
    const { skill, undo, plan } = repair;
    setApplying(skill.id);
    setReminder(undefined);
    try {
      const result = await api.confirmRepair(skill.id, plan.token, undo);
      const message = undo ? "已撤销补装，恢复了原安装记录。" : "补装完成。可在此处撤销本次补装。";
      setOutcome({ ...result, id: skill.id, message });
      if (result.error) {
        setRepair({ skill, undo, error: result.error });
      } else {
        setRepair(undefined);
        openOverview("all");
        setSelectedID(skill.id);
        setNotice(message);
      }
    } catch (error) {
      setRepair({ skill, undo, error: errorMessage(error) });
    } finally {
      setApplying(undefined);
      await refresh();
    }
  }

  async function apply(skill: Skill) {
    if (!skill.updateKey || applying || running) return;
    setReminder(undefined);
    setSelectedID(skill.id);
    setApplying(skill.id);
    setOutcome(undefined);
    try {
      const result = await api.update(skill.id, skill.protectedFiles ?? [], skill.updateKey);
      setOutcome({ id: skill.id, ...result });
      if (!result.error) {
        closePreview();
        setNotice(skill.name + " 已更新，正在重新检查。");
      }
    } catch (error) {
      setOutcome({ id: skill.id, log: "", error: errorMessage(error) });
    } finally {
      setApplying(undefined);
      await refresh();
    }
  }

  async function saveRoot(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pathBusy) return;
    if (!path.trim()) {
      setPathError("请输入或选择一个项目目录。");
      return;
    }
    setPathBusy(true);
    setPathError("");
    try {
      await api.add(path.trim());
      setScanUndo(undefined);
      setAddOpen(false);
      const top = checkControl.current?.getBoundingClientRect().top;
      if (top !== undefined && top < 40) window.scrollTo({ top: 0 });
    } catch (error) { setPathError(errorMessage(error)); }
    finally {
      setPathBusy(false);
      await refresh();
    }
  }

  async function browse() {
    setPathBusy(true);
    try {
      const selectedPath = await api.choose();
      if (selectedPath) { setPath(selectedPath); setPathError(""); }
    } catch (error) { setPathError(errorMessage(error)); }
    finally { setPathBusy(false); }
  }

  async function previewDirectoryRemoval(action: ScanRemoval, folder: string) {
    const request = ++scanRequest.current;
    const pending = { action, path: folder };
    setDirectoryRemoval(pending);
    try {
      const impact = await api.previewScanRemoval(action, folder);
      if (request === scanRequest.current) setDirectoryRemoval({ ...pending, impact });
    } catch (error) {
      if (request === scanRequest.current) setDirectoryRemoval({ ...pending, error: errorMessage(error) });
    }
  }

  function cancelDirectoryRemoval() {
    if (pathBusy) return;
    scanRequest.current++;
    setDirectoryRemoval(undefined);
  }

  async function confirmDirectoryRemoval() {
    if (pathBusy || !directoryRemoval?.impact) return;
    const { action, path, impact } = directoryRemoval;
    setPathBusy(true);
    try {
      const token = await api.confirmScanRemoval(impact.token);
      setDirectoryRemoval(undefined);
      setNotice("");
      setScanUndo({ token, label: (action === "remove-root" ? "已移除扫描目录 " : "已从汇总移除 ") + lastFolder(path) });
      await refresh();
    } catch (error) {
      setDirectoryRemoval({ action, path, error: errorMessage(error) });
    } finally { setPathBusy(false); }
  }

  async function restoreScan(folder?: string) {
    if (pathBusy || (!folder && !scanUndo)) return;
    setPathBusy(true);
    try {
      if (folder) await api.restoreProject(folder);
      else if (scanUndo) await api.undoScanRemoval(scanUndo.token);
      setScanUndo(undefined);
      setNotice(folder ? "已恢复项目 " + lastFolder(folder) : "已撤销移除，原扫描范围已恢复");
      await refresh();
    } catch (error) { setScanUndo(undefined); setNotice(errorMessage(error)); }
    finally { setPathBusy(false); }
  }

  function toggleProject(root: string) {
    setCollapsed((previous) => {
      const next = new Set(previous);
      if (next.has(root)) next.delete(root);
      else next.add(root);
      return next;
    });
  }

  async function toggleNotify() {
    try {
      const enabled = await api.setNotify(!notify);
      setNotify(enabled);
      if (!enabled) setReminder(undefined);
      if (!enabled && !desktop && !notify) setNotice("浏览器未授予通知权限。");
    } catch (error) { setNotice(errorMessage(error)); }
  }

  function clearFilters() {
    setAgent("");
    setQuery("");
  }

  function openOverview(scope: Scope) {
    clearFilters();
    setFilter(scope);
  }

  function openAddRoot() {
    setPath("");
    setPathError("");
    setAddOpen(true);
  }

  async function openSettings() {
    setSettingsOpen(true);
    setSettingsError("");
    setTools(undefined);
    try {
      setAppInfo(await api.info());
      setTools(await api.tools());
    }
    catch (error) { setSettingsError(errorMessage(error)); }
  }

  async function saveAgents(selectedAgents: Agent[]) {
    await api.setAgents(selectedAgents.map((agent) => agent.id));
    setScanUndo(undefined);
    if (!selectedAgents.some((agent) => agent.name === activeAgent)) setAgent("");
    await refresh();
    setManageAgents(false);
    setNotice("Agent 扫描范围已保存");
  }

  async function changeInterval(minutes: number) {
    setSettingsBusy(true);
    setSettingsError("");
    try {
      await api.setInterval(minutes);
      setAppInfo(await api.info());
    } catch (error) { setSettingsError(errorMessage(error)); }
    finally { setSettingsBusy(false); }
  }

  async function setKeepInTray() {
    if (!appInfo || settingsBusy) return;
    setSettingsBusy(true);
    setSettingsError("");
    try {
      const next = !appInfo.keepInTray;
      await api.setKeepInTray(next);
      setAppInfo({ ...appInfo, keepInTray: next });
    } catch (error) { setSettingsError(errorMessage(error)); }
    finally { setSettingsBusy(false); }
  }

  async function quit() {
    setSettingsBusy(true);
    setSettingsError("");
    try { await api.exit(); }
    catch (error) {
      if (settingsOpen) setSettingsError(errorMessage(error));
      else setNotice(errorMessage(error));
      setSettingsBusy(false);
    }
  }

  const checkBusy = Boolean(running || checkPressed || applying);
  const updatingSkill = action?.kind === "update" || action?.kind === "protect";
  const checkLabel = running === "check" || checkPressed ? "正在检查" : running === "update" || applying ?
    (updatingSkill ? "正在更新" : "正在处理") : "检查更新";
  const activity = running === "check" || checkPressed ? "正在核对可更新的 Skill" : running === "update" || applying ? "正在处理本机文件" :
    checked ? "上次检查 " + new Intl.DateTimeFormat("zh-CN", {
    month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit",
  }).format(new Date(state!.checked)) : running ? "正在读取安装记录" : "等待首次检查";

  function updateButton(skill: Skill) {
    if (skill.updateBlocked) {
      return <button type="button" className="button secondary" disabled title={skill.updateBlocked}>已暂停更新</button>;
    }
    return <button className="button primary" type="button" onClick={() => {
      setAction({ kind: skill.protectedFiles?.length ? "protect" : "update", skill, checked: state?.checked });
    }}
      disabled={Boolean(running || applying || skill.modified || skill.updateBlocked || skill.status !== "update")}>
      <ArrowDownToLine size={16} />{applying === skill.id ? "正在更新…" : skill.protectedFiles?.length ? "备份并更新" : "更新此 Skill"}
    </button>;
  }

  function renderSkill(skill: Skill) {
    const scope = skill.kind === "project" && !grouped ? lastFolder(skill.root) : scopeLabels[skill.kind];
    return <button type="button" key={skill.id} className={"skill-row" + (skill.id === selected?.id ? " selected" : "")}
      aria-pressed={skill.id === selected?.id} onClick={() => setSelectedID(skill.id)}>
      <span className="skill-glyph"><Package size={17} strokeWidth={1.65} /></span>
      <span className="skill-label"><strong title={skill.name}>{skill.name}</strong>
        <small title={skill.kind === "project" ? skill.root : skill.source || skill.localPath}>
          {scope} · {skill.source || skill.repositoryUrl ? sourceLabel(skill) : agentsOf(skill).join("、") || lastFolder(skill.root)}
        </small></span>
      <ScopeBadge skill={skill} />
      <ChevronRight className="row-arrow" size={15} />
    </button>;
  }

  const allCollapsed = projectGroups.every(([root]) => collapsed.has(root));
  const unscannedProjects = activeFilter === "project" && !state?.roots.length && desktop;
  const emptyMessage = !state ? bridgeError ? "暂时无法读取清单。" : "正在读取安装记录…" :
    running === "check" && !checked ? "正在读取安装记录…" :
    hasFilters ? "没有符合当前筛选条件的 Skill。" :
    unscannedProjects ? "还没有添加项目扫描目录。" :
    activeFilter === "updates" ? "暂无待更新的 Skill。" :
    activeFilter === "all" ? "暂未找到已安装的 Skill。" : "此范围暂无 Skill。";

  return <div className="layout">
    <aside className="sidebar" aria-label="SkillDock 导航">
      <div className="brand"><span className="brand-icon"><Boxes size={21} strokeWidth={1.75} /></span><span>SkillDock</span></div>
      <nav className="navigation" aria-label="清单范围">
        {filters.map(({ id, label, icon: Icon }) => <button key={id} className={activeFilter === id ? "nav-link selected" : "nav-link"}
          type="button" aria-pressed={activeFilter === id} onClick={() => setFilter(id)}>
          <Icon size={17} strokeWidth={1.75} /><span>{label}</span><span className="nav-count">{counts[id]}</span>
        </button>)}
      </nav>
      <div className="agent-picker"><div className="agent-heading"><label htmlFor="filter-agent">按 Agent 查看</label>
        {desktop && <button type="button" className="manage-agents" disabled={!state || running === "update"}
          aria-label="管理 Agent" onClick={() => setManageAgents(true)}>管理</button>}
        </div>
        <select id="filter-agent" aria-label="按 Agent 查看" value={activeAgent} onChange={(event) => setAgent(event.target.value)}>
          <option value="">全部 Agent</option>
          {state?.agents.map((agent) => <option key={agent.id} value={agent.name}>{agent.name}</option>)}
        </select>
      </div>
      <section className="roots" aria-label="项目扫描目录">
        <div className="roots-heading"><h2>项目扫描目录</h2>{desktop && <button type="button" className="icon-button"
          aria-label="添加项目扫描目录" title="选择代码仓库或上层工作区以查找项目级 Skill" disabled={pathBusy || running === "update"} onClick={openAddRoot}><Plus size={17} /></button>}</div>
        {state?.roots.map((root) => <div className="root-path" key={root} title={root}>
          <Folder size={15} /><span>{lastFolder(root)}</span>
          {desktop && <button type="button" className="icon-button root-remove" aria-label={"移除扫描目录 " + lastFolder(root)}
            title={"移除扫描目录 " + root} disabled={pathBusy || running === "update"}
            onClick={() => void previewDirectoryRemoval("remove-root", root)}><X size={14} /></button>}
        </div>)}
        {!state?.roots.length && <p className="muted roots-empty">添加代码目录以显示项目级 Skill</p>}
        {desktop && !!state?.excludedProjects.length && <details className="excluded-projects">
          <summary>已移除项目（{state.excludedProjects.length}）</summary>
          {state.excludedProjects.map((root) => <div className="root-path" key={root} title={root}>
            <span>{lastFolder(root)}</span>
            <button type="button" className="restore-project" disabled={pathBusy || running === "update"}
              aria-label={"恢复项目 " + lastFolder(root)} onClick={() => void restoreScan(root)}>恢复</button>
          </div>)}
        </details>}
      </section>
      <footer className="application-footer">
        <button type="button" className="nav-link exit-app" onClick={() => setHistorySearch("")}>
          <History size={16} />活动记录
        </button>
        <button type="button" className="nav-link exit-app" disabled={!!applying}
          onClick={() => setAction({ kind: "removed" })}><ArchiveRestore size={16} />已移除</button>
        <button type="button" className="notification nav-link" aria-pressed={notify} onClick={() => { void toggleNotify(); }}>
          {notify ? <Bell size={17} /> : <BellOff size={17} />}<span>{desktop ? "桌面提醒" : "浏览器提醒"}</span><i className={notify ? "switch enabled" : "switch"} />
        </button>
        <div className="application-tools">
          {desktop && <button type="button" className="nav-link application-settings" onClick={() => { void openSettings(); }}>
            <Settings2 size={16} /><span>应用设置</span>
          </button>}
          {appInfo && <span className="app-version" aria-label={"当前版本 " + appInfo.version}>v{appInfo.version}</span>}
        </div>
        {desktop && <button type="button" className="nav-link exit-app" disabled={settingsBusy || running === "update" || Boolean(applying)}
          onClick={() => { void quit(); }}><LogOut size={16} /><span>{running === "update" || applying ? "更新完成后可退出" : "退出应用"}</span></button>}
      </footer>
    </aside>
    <main className="workspace">
      <header className="page-heading">
        <div><h1>我的 Skills</h1><p className="activity"><Clock3 size={15} />{activity}</p></div>
        <div className="check-control" ref={checkControl}>
          {state?.rootCheck && <DirectoryCheck key={state.rootCheck.id} check={state.rootCheck} />}
          <button type="button" className="button primary check" disabled={checkBusy} aria-busy={checkBusy}
            onClick={() => { void check(); }}>
            {checkBusy ? <ProgressRing /> : <RefreshCw size={17} strokeWidth={1.85} aria-hidden="true" />}
            {checkLabel}
          </button>
        </div>
      </header>
      <section className="overview" aria-label="安装概览">
        <button type="button" className="metric" onClick={() => openOverview("all")}>
          <span className="metric-icon mist"><Package size={19} /></span><span><small>全部记录</small><strong>{skills.length}</strong></span><ChevronRight className="metric-arrow" size={16} />
        </button>
        <button type="button" className="metric" onClick={() => openOverview("updates")}>
          <span className="metric-icon mint"><ArrowUpRight size={21} /></span><span><small>可更新</small><strong>{updates.length}</strong></span><ChevronRight className="metric-arrow" size={16} />
        </button>
        <button type="button" className="metric" onClick={() => openOverview("attention")}>
          <span className="metric-icon sand"><CircleAlert size={19} /></span><span><small>需关注</small><strong>{attentionCount}</strong></span><ChevronRight className="metric-arrow" size={16} />
        </button>
      </section>
      {bridgeError && <div className="warning" role="alert">{bridgeError}</div>}
      {state?.warnings?.map((warning) => <div key={warning} className="warning" role="status">{warning}</div>)}
      <div className="workbench">
        <section className="panel inventory" aria-label="安装清单">
          <header className="panel-header">
            <h2>{activeFilter === "all" ? "安装清单" : filters.find(({ id }) => id === activeFilter)?.label}</h2>
            <label className="search"><Search size={16} /><input ref={searchInput} type="search" placeholder="搜索 Skills" aria-label="搜索 Skills"
              value={query} onChange={(event) => setQuery(event.target.value)} /></label>
          </header>
          {activeFilter === "project" && <div className="project-toolbar">
            <div className="project-layout" role="group" aria-label="项目清单视图">
              <button type="button" aria-pressed={grouped} onClick={() => setProjectLayout("groups")}>按项目分组</button>
              <button type="button" aria-pressed={!grouped} onClick={() => setProjectLayout("flat")}>合并列表</button>
            </div>
            {grouped && projectGroups.length > 1 && <button type="button" className="fold-projects"
              onClick={() => setCollapsed(allCollapsed ? new Set() : new Set(projectGroups.map(([root]) => root)))}>
              {allCollapsed ? "展开全部" : "收起全部"}
            </button>}
          </div>}
          <div className="list-labels"><span>Skill · 来源</span><span>状态</span></div>
          <div className={"skill-list" + (activeFilter === "project" ? " project-list" : "")}>
            {grouped ? projectGroups.map(([root, entries]) => <section key={root} aria-label={"项目 " + lastFolder(root)}>
              <div className="project-heading">
                <button type="button" className="project-toggle" aria-expanded={!collapsed.has(root)} title={root}
                  onClick={() => toggleProject(root)}>
                  {collapsed.has(root) ? <ChevronRight size={16} /> : <ChevronDown size={16} />}
                  <span className="project-title"><strong>{lastFolder(root)}</strong><small>{root}</small></span>
                  <span className="project-count">{entries.length} 个</span>
                </button>
                {desktop && <button type="button" className="icon-button" disabled={pathBusy || running === "update"} title="从项目汇总移除"
                  aria-label={"移除项目 " + lastFolder(root)} onClick={() => void previewDirectoryRemoval("exclude-project", root)}><X size={14} /></button>}
              </div>
              {!collapsed.has(root) && entries.map(renderSkill)}
            </section>) : visible.map(renderSkill)}
            {!visible.length && <div className="empty"><ListFilter size={24} /><p>{emptyMessage}</p>
              {state && hasFilters && <button type="button" className="button secondary" onClick={clearFilters}>清除筛选</button>}
              {state && !hasFilters && unscannedProjects && <button type="button" className="button secondary" onClick={openAddRoot}>
                <Plus size={16} />添加扫描目录
              </button>}
            </div>}
          </div>
          <footer className="panel-footer">{activeFilter === "project" ? projectGroups.length + " 个项目 · " : ""}{visible.length} 项{normalizedQuery ? "匹配" : ""}</footer>
        </section>
        <section className="panel detail" aria-label="Skill 信息">
          <header className="panel-header"><h2>Skill 信息</h2>
            {selected?.localPath ? <div className="skill-tools">
              <button type="button" className="icon-button" title="查看此 Skill 的活动记录" aria-label="查看此 Skill 的活动记录"
                onClick={() => setHistorySearch(selected.name)}><History size={16} /></button>
              <button type="button" className="remove-skill" disabled={!!applying || running === "update"}
              onClick={() => setAction({ kind: "remove", skill: selected, checked: state?.checked })}>
              <Trash2 size={14} />{selected.missing ? "移除安装记录" : "移除 Skill"}
            </button></div> : <span className="detail-indicator"><Code2 size={18} /></span>}
          </header>
          {selected ? <div className="detail-content" key={selected.id}>
            <div className="detail-name"><span className="skill-glyph big"><Package size={24} strokeWidth={1.65} /></span><h3>{selected.name}</h3><ScopeBadge skill={selected} /></div>
            {selected.description && <Description text={selected.description} />}
            <dl className="metadata">
              <div><dt>安装范围</dt><dd>{scopeLabels[selected.kind]}{selected.kind === "project" && " · " + lastFolder(selected.root)}</dd></div>
              <div><dt>{selected.missing ? "记录路径" : "本地路径"}</dt><dd className="path-value">
                <code title={selected.localPath}>{selected.localPath || "未定位"}</code>
                {desktop && selected.localPath && <button type="button" className="icon-button open-directory"
                  aria-label="打开本地目录" disabled={selected.noDirectory}
                  title={selected.noDirectory ? "本机目录不存在或无法访问" : appInfo?.platform === "darwin" ? "在 Finder 中打开" : "在文件资源管理器中打开"}
                  onClick={() => void api.openDirectory(selected.id).catch((err) => {
                    setReminder(undefined);
                    setNotice(errorMessage(err));
                  })}>
                  <FolderOpen size={16} />
                </button>}
              </dd></div>
              {!!agentsOf(selected).length && <div><dt>关联 Agent</dt><dd>{agentsOf(selected).join("、")}</dd></div>}
              <div><dt>来源</dt><dd><GitFork size={14} />
                {selected.repositoryUrl ? <a href={selected.repositoryUrl} target="_blank" rel="noopener noreferrer" referrerPolicy="no-referrer"
                  title={"在默认浏览器中打开 " + selected.repositoryUrl}
                  onClick={(event) => {
                    if (!desktop) return;
                    event.preventDefault();
                    void api.openRepository(selected.id).catch(() => setNotice("无法打开仓库，请检查系统默认浏览器。"));
                  }}>{sourceLabel(selected)} <ExternalLink size={12} aria-hidden="true" /></a> :
                  selected.source ? sourceLabel(selected) : "来源未记录"}
              </dd></div>
              <div><dt>仓库属主</dt><dd>{selected.owner || "未记录"}</dd></div>
              {selected.commit && <div><dt>安装提交</dt><dd title={selected.commit}><code>{selected.commit.slice(0, 10)}</code></dd></div>}
              <LatestCommit skill={selected} checked={state?.checked} />
            </dl>
            <LinkedPaths skill={selected} />
            {!selected.managed && <p className="muted local-note">此 Skill 由原安装方式维护。</p>}
            <InstallationNote skill={selected} />
            {selected.status === "repair" && !selected.updateBlocked && <div className="detail-actions">
              <button type="button" className="button secondary" onClick={() => void showRepair(selected)} disabled={!!applying || running === "update"}>
                <FileDiff size={16} />预览补装方案
              </button>
            </div>}
            {selected.hasRepair && !selected.missing && <div className="detail-actions">
              <button type="button" className="button secondary" onClick={() => void showRepair(selected, true)} disabled={!!applying || running === "update"}>
                <Undo2 size={16} />撤销上次补装
              </button>
            </div>}
            {(selected.status === "update" || selected.status === "different") && <div className="detail-actions">
              {!selected.missing && <button type="button" className="button secondary" onClick={() => { void inspect(selected); }}><FileDiff size={17} />查看差异</button>}
              {selected.status === "update" && updateButton(selected)}
            </div>}
            {outcome?.id === selected.id && <div className="update-result" role="status">
              <p>{outcome.error || outcome.message || "更新完成。"}</p>
              {!!outcome.preserved?.length && <p>已备份并核对，原样保留 {outcome.preserved.join("、")}。</p>}
              {outcome.backupWarning && <p className="warning">{outcome.backupWarning}</p>}
              <ExecutionDetails result={outcome} />
            </div>}
          </div> : <div className="empty"><Package size={25} /><p>选择一个 Skill 查看详情</p></div>}
        </section>
      </div>
    </main>
    {repair && <Modal title={repair.undo ? "撤销上次补装" : "预览补装方案"} close={cancelRepair}>
      <section className="repair-body">
        <div className="repair-name"><Package size={19} /><h3>{repair.skill.name}</h3>
          <span>{repair.skill.global ? "用户共享" : "项目级 · " + lastFolder(repair.skill.root)}</span>
        </div>
        {repair.error && <div role="alert" className="warning">{repair.error}
          {outcome?.id === repair.skill.id && <ExecutionDetails result={outcome} />}
        </div>}
        {!repair.plan && !repair.error && <p role="status">正在核对文件和安装记录…</p>}
        {repair.plan && <>
          {repair.plan.outsideSparse && <div className="warning">
            <strong>这个路径不在 Git 稀疏检出范围内</strong>
            <p>当前项目只检出了部分目录。如果只是查阅项目资料，建议保持现状。补装会在本机创建这些文件。</p>
          </div>}
          <p>{repair.undo ? "将移除上次补装的文件，并恢复原安装记录。撤销后，此处的 Skill 将无法使用。" :
            "记录路径下缺少 SKILL.md。确认后将下载下列上游版本，可能与原安装版本不同。补装无法找回已丢失的个人配置。"}</p>
          <dl className="metadata">
            <div><dt>来源</dt><dd>{sourceLabel(repair.skill)}</dd></div>
            <div><dt>{repair.undo ? "补装版本" : "上游版本"}</dt><dd><code title={repair.plan.commit}>{repair.plan.commit.slice(0, 12)}</code></dd></div>
            <div><dt>目标目录</dt><dd>{repair.skill.localPath}</dd></div>
            <div><dt>安装记录</dt><dd>{repair.plan.lock}</dd></div>
          </dl>
          <details className="repair-files" open>
            <summary>{repair.undo ? "移除" : "新增"} {repair.plan.files.length} 个文件 · {repair.undo ? "恢复" : "更新"} 1 条安装记录</summary>
            <ul tabIndex={0} aria-label="文件清单">{repair.plan.files.map((file) => <li key={file}><code>{file}</code></li>)}</ul>
          </details>
          <p className="repair-impact">{repair.skill.global ? "使用共享目录的 Agent 都会受影响。" : "只操作所选项目，Git 可能显示本地变更。不会自动提交或推送。"}
            {repair.undo ? "如文件或该条记录有变化，将停止撤销。" : "仅写入空目录或新目录。文件和该条记录未变动时，可在 Skill 信息中撤销补装。"}</p>
          {!applying && repair.checked !== state?.checked && <p role="status" className="warning">检查结果已刷新，请重新预览后再确认。</p>}
        </>}
      </section>
      <footer className="modal-footer">
        <button type="button" className="button secondary" onClick={cancelRepair} disabled={!!applying}>{repair.undo ? "取消" : "保持现状"}</button>
        {repair.plan && !applying && repair.checked !== state?.checked
          ? <button type="button" className="button secondary" onClick={() => void showRepair(repair.skill, repair.undo)}>重新预览</button>
          : repair.plan && <button type="button" className="button primary" onClick={() => void confirmRepair()} disabled={!!running || !!applying}>
          {applying ? (repair.undo ? "正在撤销…" : "正在补装…") : running ? "等待检查完成" : repair.undo ? "确认撤销" : "确认补装"}
        </button>}
      </footer>
    </Modal>}
    {preview && <Modal title={preview.skill.name + (preview.skill.status === "different" ? " · 文件对比" : " · 更新差异")} close={closePreview} wide>
      <div className="diff-body">
        {preview.error && <div className="warning" role="alert">{preview.error}</div>}
        {!preview.result && !preview.error && <p className="loading" role="status">正在读取文件差异…</p>}
        {preview.result && <>
          {(preview.skill.updateBlocked || !!preview.skill.protectedFiles?.length) && <InstallationNote skill={preview.skill} />}
          <div className="diff-basis">{preview.result.basis} {preview.result.from && <code>{preview.result.from.slice(0, 10)}</code>} <span>→</span> 上游 <code>{preview.result.to.slice(0, 10)}</code></div>
          {preview.result.latest && <div className="commit-summary">
            <span>{preview.result.latest.precise ? "此 Skill 最近变更" : "上游分支提交"}</span>
            <strong>{preview.result.latest.subject}</strong>
            <span title={preview.result.latest.hash}>提交人 {preview.result.latest.committer || "未知"}{preview.result.latest.author &&
              preview.result.latest.author !== preview.result.latest.committer ? " · 作者 " + preview.result.latest.author : ""} · {timeLabel(preview.result.latest.time)} · <code>{preview.result.latest.hash.slice(0, 10)}</code></span>
          </div>}
          <h3>{preview.result.files.length ? preview.result.files.length + " 个文件有变动" : "所比较的常规文件内容相同。"}</h3>
          <ul className="diff-files" tabIndex={0} aria-label="变动文件清单">{preview.result.files.map((file) => <li key={file.path}><span className={file.kind}>
            {(preview.result?.comparisonOnly ? comparisonLabels : fileLabels)[file.kind]}</span><code>{file.path}</code></li>)}</ul>
          {preview.result.patch && <pre className="patch" tabIndex={0} aria-label="文件文本差异">
            {preview.result.patch.trimEnd().split("\n").map((line, index) => <span key={index}
              className={line.startsWith("+++") || line.startsWith("---") || line.startsWith("diff --git") ? "file-line" :
                line.startsWith("+") ? "plus-line" : line.startsWith("-") ? "minus-line" : line.startsWith("@@") ? "hunk-line" : undefined}>{line || " "}</span>)}
          </pre>}
          {preview.result.truncated && <p className="muted">文本差异过长，已截断。上方仍列出全部变动文件。</p>}
        </>}
        {outcome?.id === preview.skill.id && outcome.error && <div className="warning" role="alert">
          {outcome.error}<ExecutionDetails result={outcome} />
        </div>}
      </div>
      <footer className="modal-footer">
        <button type="button" className="button secondary" onClick={closePreview}>返回</button>
        {stalePreview ? <>
          <span role="status" className="stale-diff">检查结果已变化，当前差异已过期。</span>
          {currentPreviewSkill && ["update","different"].includes(currentPreviewSkill.status) &&
            <button type="button" className="button primary" onClick={() => void inspect(currentPreviewSkill)}>重新查看差异</button>}
        </> : !!preview.result?.files.length && !preview.result.comparisonOnly && updateButton(preview.skill)}
      </footer>
    </Modal>}
    {directoryRemoval && <Modal title={directoryRemoval.action === "remove-root" ? "移除扫描目录？" : "从汇总移除项目？"} close={cancelDirectoryRemoval}>
      <section className="repair-body directory-removal">
        <div className="repair-name"><Folder size={19} /><h3>{lastFolder(directoryRemoval.path)}</h3></div>
        <code className="directory-full-path">{directoryRemoval.path}</code>
        {!directoryRemoval.impact && !directoryRemoval.error && <p role="status">正在核对影响范围…</p>}
        {directoryRemoval.error && <p className="warning" role="alert">{directoryRemoval.error}</p>}
        {directoryRemoval.impact && <>
          <p>{directoryRemoval.action === "exclude-project" ?
            <>这个项目的 <strong>{directoryRemoval.impact.records} 条 Skill 记录</strong>将从汇总隐藏，停止检查更新。可在左侧「已移除项目」中恢复。</> :
            directoryRemoval.impact.covered ? "另一个扫描目录仍覆盖这里。移除后，相关项目会继续显示并检查更新。" :
            <>移除后将停止扫描此目录。{directoryRemoval.impact.records ?
              <>当前有 <strong>{directoryRemoval.impact.projects} 个项目的 {directoryRemoval.impact.records} 条 Skill 记录</strong>将从清单隐藏。</> :
              "当前清单中没有会被隐藏的记录。"}单独添加的子目录会保留，以后可以重新添加此目录。</>}</p>
          {!!directoryRemoval.impact.exclusions && <p className="warning">将同时清除 {directoryRemoval.impact.exclusions} 个项目的排除设置。重新添加目录时，这些项目会再次出现。</p>}
          <p className="backup-notice"><Check size={15} />仅调整扫描范围，不会删除本机目录、Skill 或个人配置。</p>
        </>}
      </section>
      <footer className="modal-footer">
        <button type="button" className="button secondary" disabled={pathBusy} onClick={cancelDirectoryRemoval}>取消</button>
        {directoryRemoval.error ? <button className="button secondary" type="button"
          onClick={() => void previewDirectoryRemoval(directoryRemoval.action, directoryRemoval.path)}>重新核对</button> :
          <button className="button danger" type="button" disabled={pathBusy || !directoryRemoval.impact || running === "update"}
            onClick={() => void confirmDirectoryRemoval()}>{pathBusy ? "正在移除…" : "确认移除"}</button>}
      </footer>
    </Modal>}
    {addOpen && <Modal title="添加项目扫描目录" close={() => { if (!pathBusy) setAddOpen(false); }}>
      <form onSubmit={(event) => { void saveRoot(event); }}>
        <div className="folder-form"><label htmlFor="folder-path">代码仓库或工作区路径</label>
          <p className="folder-description">选择项目或上级目录。添加后自动检查其中的 Skill，不会自动安装或更新。</p>
          <div className="folder-input"><input id="folder-path" autoFocus placeholder="粘贴目录路径，或点击浏览" value={path}
            disabled={pathBusy} aria-invalid={!!pathError} onChange={(event) => { setPath(event.target.value); setPathError(""); }} />
            <button type="button" className="button secondary" disabled={pathBusy} onClick={() => { void browse(); }}><FolderOpen size={16} />浏览</button></div>
          {pathError && <p className="warning" role="alert">{pathError}</p>}
        </div>
        <footer className="modal-footer"><button type="button" className="button secondary" onClick={() => setAddOpen(false)} disabled={pathBusy}>取消</button>
          <button type="submit" className="button primary" disabled={pathBusy || !path.trim()}><Plus size={16} />添加目录</button></footer>
      </form>
    </Modal>}
    {manageAgents && state && <Modal title="管理 Agent" close={() => setManageAgents(false)}>
      <AgentPicker current={state.agents} onSave={saveAgents} onCancel={() => setManageAgents(false)} />
    </Modal>}
    {settingsOpen && <Modal title="应用设置" close={() => setSettingsOpen(false)}>
      <div className="settings-body">
        <div className="settings-row">
          <div><strong>Agent 扫描范围</strong><p>已选择 {state?.agents.length ?? 0} 个 Agent</p></div>
          <button type="button" className="button secondary" disabled={!state || running === "update"}
            onClick={() => { setSettingsOpen(false); setManageAgents(true); }}>管理 Agent</button>
        </div>
        <div className="settings-row">
          <div><strong>自动检查更新</strong><p>每轮检查结束后开始计时，检查期间不会重复运行。</p></div>
          <select className="check-frequency" aria-label="自动检查更新" disabled={settingsBusy || !appInfo}
            value={appInfo ? appInfo.intervalSeconds / 60 : 60}
            onChange={(event) => { void changeInterval(Number(event.target.value)); }}>
            {appInfo && !intervals.some((entry) => entry.minutes * 60 === appInfo.intervalSeconds) &&
              <option value={appInfo.intervalSeconds / 60}>每 {appInfo.intervalSeconds} 秒</option>}
            {intervals.map(({minutes, label}) => <option key={minutes} value={minutes}>{label}</option>)}
          </select>
        </div>
        <div className="settings-row">
          <div><strong>{appInfo?.platform === "darwin" ? "关闭窗口后保留菜单栏图标" : "关闭窗口后驻留托盘"}</strong>
            <p>{appInfo?.keepInTray ? "关闭后继续检查更新。选择「退出应用」可完全退出。" : "点击窗口关闭按钮将退出应用。开启后可在后台检查更新。"}</p></div>
          <button type="button" className="settings-toggle" role="switch" aria-label="关闭窗口后驻留托盘"
            aria-checked={appInfo?.keepInTray ?? false} disabled={settingsBusy || !appInfo} onClick={() => { void setKeepInTray(); }}>
            <i className={appInfo?.keepInTray ? "switch enabled" : "switch"} />
          </button>
        </div>
        <section className="tool-list" aria-label="运行环境">
          <h3>运行环境</h3>
          <p>浏览本机清单只需要系统窗口组件。检查和更新需要 Node.js 22.20.0 或更高版本、npm 和 Git。</p>
          {tools?.map((tool) => <div key={tool.name} className={tool.ready ? "tool-ready" : "tool-missing"}>
            {tool.ready ? <Check size={15} /> : <CircleAlert size={15} />}<strong>{tool.name}</strong><span>{tool.detail}</span>
          </div>)}
          {!tools && !settingsError && <p>正在检查本机环境…</p>}
          <p>首次检查通过 npm 获取官方 CLI。私有仓库使用本机已有的 Git 访问权限。</p>
          <p>Skill 介绍从本机读取。更新检查会连接仓库，已关闭检查时的 CLI 遥测。手动更新沿用官方工具的审计和遥测设置。</p>
        </section>
        {settingsError && <p className="warning" role="alert">{settingsError}</p>}
      </div>
      <footer className="modal-footer settings-footer">
        <button type="button" className="button secondary" disabled={settingsBusy || running === "update" || Boolean(applying)}
          title={running === "update" || applying ? "更新完成后可退出" : undefined} onClick={() => { void quit(); }}><LogOut size={16} />退出应用</button>
        <button type="button" className="button primary" onClick={() => setSettingsOpen(false)}>完成</button>
      </footer>
    </Modal>}
    {action && <Modal title={action.kind === "protect" ? "更新前，先保护本机配置" : action.kind === "update" ? "确认更新这份 Skill？" : action.kind === "removed" ? "已移除的 Skill" :
      action.skill.missing ? "移除安装记录？" : "移除这份 Skill？"} close={() => { if (!applying) setAction(undefined); }}>
      <SkillActions action={action} checked={state?.checked} running={!!running} busy={!!applying}
        scope={action.kind === "removed" ? "" : scopeLabels[action.skill.kind] + (action.skill.kind === "project" ? " · " + lastFolder(action.skill.root) : "")}
        close={() => setAction(undefined)} onBusy={setApplying}
        apply={async (skill) => { await apply(skill); setAction(undefined); }}
        done={(message) => {
          setAction(undefined);
          setReminder(undefined);
          setOutcome(undefined);
          setNotice(message);
          void refresh();
        }} />
    </Modal>}
    {historySearch !== undefined && <Modal wide title="活动记录" close={() => setHistorySearch(undefined)}>
      <ActivityHistoryView initialSearch={historySearch} revision={state?.activityRevision ?? 0} skills={skills} locate={(id) => {
        setHistorySearch(undefined);
        openOverview("all");
        setSelectedID(id);
        window.requestAnimationFrame(() => document.querySelector('.skill-row[aria-pressed="true"]')?.scrollIntoView({ block: "nearest" }));
      }} />
    </Modal>}
    {reminder && historySearch === undefined && !scanUndo && !directoryRemoval && !action && !manageAgents && !preview && !repair && !settingsOpen && !addOpen && <aside className="update-popup" role="status" aria-label="Skill 更新提醒">
      <img src="/assets/skilldock.png" alt="" />
      <div><small>SkillDock</small><strong>{reminder.title}</strong>
        <p>{reminder.body}</p>
        <button type="button" onClick={() => {
          openOverview(reminder.target.updates ? "updates" : "all");
          setSelectedID(reminder.target.id);
          setReminder(undefined);
          if (reminder.target.id) {
            const skill = skills.find((item) => item.id === reminder.target.id);
            if (skill?.status === "update") void inspect(skill);
          }
        }}>{reminder.target.updates ? "查看待更新清单" : "查看差异"} <ArrowUpRight size={15} /></button>
      </div>
      <button type="button" className="icon-button" aria-label="关闭更新提醒" onClick={() => setReminder(undefined)}><X size={16} /></button>
    </aside>}
    {scanUndo ? <div className="toast undo-scan" role="status"><Check size={17} /><span>{scanUndo.label}</span>
      <button type="button" disabled={pathBusy || running === "update"} onClick={() => void restoreScan()}><Undo2 size={14} />撤销</button>
    </div> : notice && !reminder && <div className="toast" role="status"><Check size={17} />{notice}</div>}
  </div>;
}

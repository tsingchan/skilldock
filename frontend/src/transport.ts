export type Skill = {
  id: string;
  name: string;
  root: string;
  global: boolean;
  source: string;
  repositoryUrl?: string;
  description?: string;
  commit: string;
  status: "pending" | "current" | "update" | "repair" | "error" | "unsupported" | "unverified" | "local" | "different" | "renamed";
  hasRepair?: boolean;
  replacement?: string;
  latest?: CommitInfo;
  kind: "user" | "agent" | "project";
  localPath: string;
  noDirectory?: boolean;
  locations: { path: string; agent?: string }[] | null;
  owner?: string;
  managed: boolean;
  modified: boolean;
  missingBaseline?: boolean;
  matchesUpstream?: boolean;
  protectedFiles?: string[];
  updateBlocked?: string;
  updateKey?: string;
  differenceHint?: string;
  missing: boolean;
  message?: string;
};

export type Agent = { id: string; name: string; project: string; user: string; shared: boolean };
export type RootCheck = { id: string; path: string; done: boolean; records: number; unverified: number; warning: boolean };
export type ScanRemoval = "remove-root" | "exclude-project";
export type ScanImpact = { token: string; projects: number; records: number; exclusions: number; covered: boolean };

export type Dashboard = {
  activityRevision: number;
  agents: Agent[];
  skills: Skill[] | null;
  roots: string[];
  excludedProjects: string[];
  warnings: string[] | null;
  running: "" | "check" | "update";
  checked: string;
  rootCheck?: RootCheck;
};

export type ActivityItem = {
  id?: string; name: string; scope?: string; state?: string; change?: string;
  from?: string; to?: string; files?: number; protected?: number; attention?: boolean; absent?: boolean;
};
export type Activity = {
  id: string; at: string; started: string; kind: "check" | "user" | "system";
  title: string; target?: string; scope?: string; result: "success" | "attention" | "failed";
  summary: string; items?: ActivityItem[]; first?: boolean; notes?: string[];
};
export type ActivityHistory = { entries: Activity[]; warning?: string; more: boolean };

export type CommitInfo = { hash: string; author: string; committer: string; time: string; subject: string; precise: boolean };
export type Difference = {
  from: string;
  to: string;
  basis: string;
  files: { path: string; kind: "added" | "removed" | "changed" }[];
  patch: string;
  truncated: boolean;
  comparisonOnly?: boolean;
  latest?: CommitInfo;
};

export type Navigation = { id?: string; updates: boolean };
export type RepairPreview = { token: string; lock: string; files: string[]; commit: string; outsideSparse: boolean };
export type Retention = "30d" | "keep" | "none";
export type RemovalPreview = { token: string; lock: string; link: string; files: string[]; protected: boolean; expiresAt: string };
export type RemovedSkill = { id: string; name: string; path: string; kind: Skill["kind"]; lock?: string; link?: string; recordOnly: boolean; removedAt: string; expiresAt?: string; protected?: boolean; sizeBytes: number };
export type PurgePreview = { token: string; count: number; sizeBytes: number };
export type Reminder = { title: string; body: string; target: Navigation };
export type AppInfo = { version: string; keepInTray: boolean; platform: string; intervalSeconds: number };
export type ToolStatus = { name: string; ready: boolean; detail: string };
export type UpdateResult = {
  log: string;
  preserved?: string[];
  backupWarning?: string;
  error?: string;
  execution?: { tool: string; args: string[]; directory: string; exitCode?: number };
};
const token = document.querySelector<HTMLMetaElement>('meta[name="skilldock-token"]')?.content || "";
export const desktop = !/^[a-f0-9]{64}$/.test(token);

async function invoke<T>(name: string, ...args: unknown[]): Promise<T> {
  const { Call } = await import("@wailsio/runtime");
  return Call.ByName("main.Desktop." + name, ...args);
}

async function request<T>(url: string, method = "GET", body?: object): Promise<T> {
  const response = await fetch(url, {
    method,
    headers: { "X-SkillDock": token, ...(body ? { "Content-Type": "application/json" } : {}) },
    body: body ? JSON.stringify(body) : undefined,
  });
  const result = await response.json();
  if (!response.ok) throw new Error(result.error || "请求失败。");
  return result;
}

export const api = {
  info: () => desktop ? invoke<AppInfo>("Info") : request<AppInfo>("/api/info"),
  tools: () => invoke<ToolStatus[]>("Tools"),
  agentCatalog: () => invoke<Agent[]>("AgentCatalog"),
  setAgents: (ids: string[]) => invoke<void>("SetAgents", ids),
  openRepository: (id: string) => invoke<void>("OpenRepository", id),
  openDirectory: (id: string) => invoke<void>("OpenSkillDirectory", id),
  setKeepInTray: (enabled: boolean) => invoke<void>("SetKeepInTray", enabled),
  setInterval: (minutes: number) => invoke<void>("SetInterval", minutes),
  reminder: () => invoke<Reminder | null>("TakeReminder"),
  latest: (id: string) => desktop ? invoke<CommitInfo | null>("Latest", id) : request<CommitInfo | null>("/api/latest?id=" + encodeURIComponent(id)),
  exit: () => invoke<void>("Exit"),
  state: () => desktop ? invoke<Dashboard>("Snapshot") : request<Dashboard>("/api/state"),
  history: () => desktop ? invoke<ActivityHistory>("History") : request<ActivityHistory>("/api/history"),
  check: () => desktop ? invoke<boolean>("Check") : request<boolean>("/api/check", "POST"),
  diff: (id: string) => desktop ? invoke<Difference>("Preview", id) : request<Difference>("/api/diff?id=" + encodeURIComponent(id)),
  update: (id: string, files: string[], updateKey: string) => desktop ? invoke<UpdateResult>("UpdateConfirmed", id, files, updateKey) :
    request<UpdateResult>("/api/update", "POST", { id, protected: files, updateKey }),
  previewRemoval: (id: string) => desktop ? invoke<RemovalPreview>("PreviewRemoval", id) :
    request<RemovalPreview>("/api/removal/preview", "POST", { id }),
  preparePermanentRemoval: (id: string, token: string) => desktop ? invoke<string>("PreparePermanentRemoval", id, token) :
    request<string>("/api/removal/permanent-preview", "POST", { id, token }),
  confirmRemoval: (id: string, token: string, retention: Retention) => desktop ? invoke<void>("ConfirmRemoval", id, token, retention) :
    request<void>("/api/removal/confirm", "POST", { id, token, retention }),
  keepRemoved: (id: string) => desktop ? invoke<void>("KeepRemoved", id) : request<void>("/api/removal/keep", "POST", { id }),
  removed: () => desktop ? invoke<RemovedSkill[]>("RemovedSkills") : request<RemovedSkill[]>("/api/removed"),
  previewPurge: (ids: string[]) => desktop ? invoke<PurgePreview>("PreviewPurge", ids) :
    request<PurgePreview>("/api/removal/purge-preview", "POST", { ids }),
  confirmPurge: (token: string) => desktop ? invoke<void>("ConfirmPurge", token) :
    request<void>("/api/removal/purge-confirm", "POST", { token }),
  restore: (id: string) => desktop ? invoke<void>("RestoreRemoved", id) : request<void>("/api/removal/restore", "POST", { id }),
  previewRepair: (id: string, undo: boolean) => desktop ? invoke<RepairPreview>("PreviewRepair", id, undo) :
    request<RepairPreview>("/api/repair/preview", "POST", { id, undo }),
  confirmRepair: (id: string, token: string, undo: boolean) => desktop ? invoke<UpdateResult>("ConfirmRepair", id, token, undo) :
    request<UpdateResult>("/api/repair/confirm", "POST", { id, token, undo }),
  add: (path: string) => invoke<void>("ChangeScan", "add-root", path),
  restoreProject: (path: string) => invoke<void>("ChangeScan", "restore-project", path),
  previewScanRemoval: (action: ScanRemoval, path: string) => invoke<ScanImpact>("PreviewScanRemoval", action, path),
  confirmScanRemoval: (token: string) => invoke<string>("ConfirmScanRemoval", token),
  undoScanRemoval: (token: string) => invoke<void>("UndoScanRemoval", token),
  choose: () => invoke<string>("ChooseRoot"),
  notify: () => desktop ? invoke<boolean>("NotifyEnabled") : Promise.resolve(typeof Notification !== "undefined" && Notification.permission === "granted"),
  navigation: () => invoke<Navigation | null>("TakeNavigation"),
  setNotify: async (enabled: boolean) => {
    if (desktop) {
      await invoke<void>("SetNotify", enabled);
      return enabled;
    }
    if (typeof Notification === "undefined") return false;
    return enabled && await Notification.requestPermission() === "granted";
  },
  listen: async (refresh: () => void, message: (text: string) => void, navigate: () => void, remind: () => void) => {
    if (!desktop) {
      const timer = window.setInterval(refresh, 1800);
      return () => window.clearInterval(timer);
    }
    const { Events } = await import("@wailsio/runtime");
    const stopState = Events.On("skilldock:state", refresh);
    const stopMessage = Events.On("skilldock:message", (event) => message(String(event.data)));
    const stopNavigation = Events.On("skilldock:navigate", navigate);
    const stopReminder = Events.On("skilldock:reminder", remind);
    const resume = () => {
      if (document.hidden) return;
      refresh();
      navigate();
      remind();
    };
    document.addEventListener("visibilitychange", resume);
    window.addEventListener("focus", resume);
    const fallback = window.setInterval(resume, 60000);
    return () => {
      stopState(); stopMessage(); stopNavigation(); stopReminder();
      document.removeEventListener("visibilitychange", resume);
      window.removeEventListener("focus", resume);
      window.clearInterval(fallback);
    };
  },
};

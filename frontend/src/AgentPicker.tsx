import { useEffect, useState } from "react";
import { Search } from "lucide-react";
import { api } from "./transport";
import type { Agent } from "./transport";

type Props = {
  current: Agent[];
  onSave: (agents: Agent[]) => Promise<void>;
  onCancel: () => void;
};

const defaults = ["claude-code", "cursor", "codex"];

export function AgentPicker({ current, onSave, onCancel }: Props) {
  const [agents, setAgents] = useState<Agent[]>([]);
  const [selected, setSelected] = useState(() => new Set(current.map((agent) => agent.id)));
  const [query, setQuery] = useState("");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    void api.agentCatalog().then((items) => {
      const initial = new Set(current.map((item) => item.id));
      setAgents(items.sort((left, right) =>
        Number(initial.has(right.id)) - Number(initial.has(left.id)) || left.name.localeCompare(right.name)));
    }).catch(() => setError("暂时无法读取 Agent 目录，请重新打开。"));
  }, []);

  async function save() {
    setSaving(true);
    try {
      await onSave(agents.filter((item) => selected.has(item.id)));
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
      setSaving(false);
    }
  }

  const filter = query.trim().toLowerCase();
  const visible = agents.filter((agent) =>
    [agent.id, agent.name, agent.id === "codex" ? "ChatGPT" : ""].some((name) => name.toLowerCase().includes(filter)));

  return <>
    <div className="agent-options">
      <p>勾选后会扫描对应目录并加入筛选器。共享目录里的同一份 Skill 只计一次。</p>
      <div className="agent-search">
        <label className="search"><Search size={16} />
          <input autoFocus type="search" value={query} aria-label="搜索 Agent" placeholder="搜索 Agent 名称"
            onChange={(event) => setQuery(event.target.value)} />
        </label>
        <button type="button" className="manage-agents" disabled={saving}
          onClick={() => { setSelected(new Set(defaults)); setQuery(""); }}>恢复默认</button>
      </div>
      <div className="agent-grid">
        {visible.map((agent) => <label key={agent.id} className={selected.has(agent.id) ? "agent-item enabled" : "agent-item"}
          title={[agent.user && "~/" + agent.user, agent.project].filter(Boolean).join(" · ")}>
          <input type="checkbox" aria-label={agent.name} checked={selected.has(agent.id)} disabled={saving}
            onChange={(event) => {
              const next = new Set(selected);
              if (event.target.checked) next.add(agent.id);
              else next.delete(agent.id);
              setSelected(next);
            }} />
          <span>{agent.name}<small>{!agent.user ? "仅项目目录" : agent.shared ? "读取共享目录" : "~/" + agent.user}</small></span>
        </label>)}
        {!visible.length && !!agents.length && <p>没有匹配的 Agent。</p>}
      </div>
      {error && <p className="warning" role="alert">{error}</p>}
    </div>
    <footer className="modal-footer">
      <span className="selected-count">已选 {selected.size} / {agents.length}</span>
      <button type="button" className="button secondary" onClick={onCancel} disabled={saving}>取消</button>
      <button type="button" className="button primary" disabled={saving || !agents.length}
        onClick={() => { void save(); }}>{saving ? "正在保存…" : "保存选择"}</button>
    </footer>
  </>;
}

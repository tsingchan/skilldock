import { useEffect, useState } from "react";
import { ArchiveRestore, ArrowDownToLine, ShieldCheck, Trash2 } from "lucide-react";
import { api } from "./transport";
import { ProgressRing } from "./ProgressRing";
import type { Difference, PurgePreview, RemovalPreview, RemovedSkill, Retention, Skill } from "./transport";

function dateTime(timestamp: string) {
  return new Date(timestamp).toLocaleString("zh-CN", {year:"numeric", month:"2-digit", day:"2-digit", hour:"2-digit", minute:"2-digit",hour12:false});
}

function retentionLabel(item: RemovedSkill) {
  if (!item.expiresAt) return "长期保留";
  const days = Math.ceil((Date.parse(item.expiresAt) - Date.now()) / 86400000);
  return days > 0 ? "剩余 " + days + " 天 · " + dateTime(item.expiresAt) + " 到期" : "已到期，等待清理";
}

function formatBytes(bytes: number) {
  if (bytes < 1024) return bytes + " B";
  if (bytes < 1048576) return (bytes / 1024).toFixed(1) + " KB";
  return (bytes / 1048576).toFixed(1) + " MB";
}

export type Action =
  | { kind: "remove" | "protect" | "update"; skill: Skill; checked?: string }
  | { kind: "removed" };

type Props = {
  action: Action;
  checked?: string;
  running: boolean;
  busy: boolean;
  scope: string;
  close: () => void;
  apply: (skill: Skill) => Promise<void>;
  onBusy: (id?: string) => void;
  done: (message: string) => void;
};

function Files({ files, title }: { files: string[]; title: string }) {
  return <details className="repair-files" open>
    <summary>{title} · {files.length} 个文件</summary>
    <ul aria-label={title} tabIndex={0}>{files.map((file) => <li key={file}><code>{file}</code></li>)}</ul>
  </details>;
}

export function SkillActions({ action, checked, running, busy, scope, close, apply, onBusy, done }: Props) {
  const [plan, setPlan] = useState<RemovalPreview>();
  const [diff, setDiff] = useState<Difference>();
  const [removed, setRemoved] = useState<RemovedSkill[]>();
  const [retention, setRetention] = useState<Retention>("30d");
  const [permanentToken, setPermanentToken] = useState("");
  const permanent = retention === "none";
  const [purge, setPurge] = useState<{ preview: PurgePreview; items: RemovedSkill[] }>();
  const [feedback, setFeedback] = useState("");
  const [error, setError] = useState("");
  const stale = action.kind !== "removed" && action.checked !== checked;
  const skill = action.kind === "removed" ? undefined : action.skill;
  const protectedFiles = skill?.protectedFiles ?? [];
  const agents = [...new Set((skill?.locations ?? []).flatMap((item) => item.agent ? [item.agent] : []))];
  const report = (reason: unknown) => setError(reason instanceof Error ? reason.message : String(reason));

  useEffect(() => {
    let active = true;
    async function load() {
      try {
        if (action.kind === "removed") {
          const result = await api.removed();
          if (active) setRemoved(result);
        } else if (action.kind === "remove") {
          const result = await api.previewRemoval(action.skill.id);
          if (active) setPlan(result);
        } else if (action.kind === "update") {
          const result = await api.diff(action.skill.id);
          if (active) setDiff(result);
        }
      } catch (reason) { if (active) report(reason); }
    }
    void load();
    return () => { active = false; };
  }, [action]);

  async function confirm() {
    if (!skill || busy || running || stale) return;
    if (action.kind === "protect" || action.kind === "update") {
      await apply(skill);
      return;
    }
    if (!plan) return;
    onBusy(skill.id);
    try {
      if (permanent && !permanentToken) {
        setPermanentToken(await api.preparePermanentRemoval(skill.id,plan.token));
        return;
      }
      await api.confirmRemoval(skill.id, permanent ? permanentToken : plan.token, retention);
      done(skill.name + (permanent ? " 已移除，未保留本次备份。" : " 已移除，可在「已移除」中恢复。"));
    } catch (reason) { report(reason); setPlan(undefined); }
    finally { onBusy(); }
  }

  async function restore(item: RemovedSkill) {
    if (busy || running) return;
    onBusy(item.id);
    setError("");
    try {
      await api.restore(item.id);
      done(item.name + " 已恢复到原位置。");
    } catch (reason) { report(reason); }
    finally { onBusy(); }
  }

  async function keep(item: RemovedSkill) {
    if (busy) return;
    onBusy(item.id);
    setError("");
    try {
      await api.keepRemoved(item.id);
      setRemoved(await api.removed());
      setFeedback(item.name + " 已改为长期保留。");
    } catch (reason) { report(reason); }
    finally { onBusy(); }
  }

  async function previewPurge(items: RemovedSkill[]) {
    if (busy || !items.length) return;
    setError("");
    setFeedback("");
    onBusy("purge-preview");
    try {
      const preview = await api.previewPurge(items.map((item) => item.id));
      setPurge({ preview, items });
    } catch (reason) { report(reason); }
    finally { onBusy(); }
  }

  async function confirmPurge() {
    if (!purge || busy) return;
    onBusy("purge");
    setError("");
    try {
      await api.confirmPurge(purge.preview.token);
      setFeedback("已彻底删除 " + purge.preview.count + " 份本机备份。");
    } catch (reason) { report(reason); }
    finally {
      setPurge(undefined);
      await api.removed().then(setRemoved).catch(report);
      onBusy();
    }
  }

  return <>
    <section className="repair-body skill-action">
      {skill && <div className="repair-name">
        {action.kind === "protect" ? <ShieldCheck size={20} /> : action.kind === "update" ? <ArrowDownToLine size={18} /> : <Trash2 size={18} />}
        <h3>{skill.name}</h3><span>{scope}</span>
      </div>}
      {action.kind === "update" && skill && <>
        {!diff && !error && <p role="status">正在核对更新范围…</p>}
        {diff && <>
          <dl className="metadata">
            <div><dt>安装路径</dt><dd>{skill.localPath}</dd></div>
            <div><dt>上游版本</dt><dd><code>{diff.to.slice(0, 12)}</code></dd></div>
          </dl>
          <Files title="本次变动" files={diff.files.map((file) => ({added:"新增",changed:"修改",removed:"删除"})[file.kind] + "  " + file.path)} />
          <p className="repair-impact">将更新此处的文件及对应安装记录。{skill.global && "共用这份安装的 Agent 也会使用新版本。"}更新成功后无法在应用内回退到旧版。</p>
        </>}
      </>}
      {action.kind === "protect" && skill && <>
        <p>发现上游版本之外的本机文件，可能包含你的私有配置。确认后，SkillDock 会按以下步骤保护它们。</p>
        <ol className="protect-steps">
          <li><strong>先备份</strong>将下列文件原样备份到本机，校验成功后才开始更新。</li>
          <li><strong>再更新</strong>在临时目录准备新版本，更新安装目录时跳过这些文件。</li>
          <li><strong>还原并核对</strong>更新后逐个核对原文件。若有缺失，从备份复制回更新后的原路径。校验通过后清理临时备份。</li>
        </ol>
        <Files files={protectedFiles} title="受保护的本机文件" />
        <p className="repair-impact">如果更新期间你又编辑了配置，应用会保留新内容和备份，停止更新并尝试回滚。更新成功后无法在应用内回退到旧版。</p>
      </>}
      {action.kind === "remove" && skill && <>
        {!plan && !error && <p role="status">正在核对移除范围…</p>}
        {plan && permanentToken && <>
          <div className="warning" role="alert">
            <strong>永久移除后，无法从「已移除」恢复</strong>
            <p>{skill.missing ? "将永久删除这条安装记录，不动原目录中的文件。" :
              plan.link ? "将永久移除目录链接，原始文件保留。" :
              "将删除本次安装的 " + plan.files.length + " 个文件，包括其中的个人配置。不会保留本次备份。"}</p>
          </div>
          <dl className="metadata">
            <div><dt>原位置</dt><dd>{skill.localPath}</dd></div>
            {plan.lock && <div><dt>移除 1 条</dt><dd>{plan.lock}</dd></div>}
          </dl>
          <p>这次操作不影响此前已有的备份、同名独立副本或远端仓库。</p>
        </>}
        {plan && !permanentToken && <>
          <p className="warning">{skill.missing ? "仅移除这条安装记录，保留原路径下所有文件。它将从清单中消失，停止检查更新。" :
            plan.link ? "仅移除本机链接，保留链接指向的原始文件。" :
            "移除后，依赖这份安装的 Agent 将无法使用它。操作范围包含该目录下的个人配置。"}
            {skill.kind === "project" && " 项目可能产生 Git 本地变更。"}</p>
          <dl className="metadata">
            <div><dt>{skill.missing ? "记录路径" : "安装路径"}</dt><dd>{skill.localPath}</dd></div>
            {plan.link && <div><dt>保留原目录</dt><dd>{plan.link}</dd></div>}
            {!!agents.length && <div><dt>关联 Agent</dt><dd>{agents.join("、")}</dd></div>}
            {plan.lock && <div><dt>移除 1 条</dt><dd>{plan.lock}</dd></div>}
          </dl>
          {!!plan.files.length && <Files files={plan.files} title="将移除的文件" />}
          <div className={permanent ? "backup-notice no-backup" : "backup-notice"}>
            <div className="backup-picker">
              <label htmlFor="retention"><ShieldCheck size={15} />本机备份</label>
              <select className="check-frequency" id="retention" value={retention} disabled={busy}
                onChange={(event) => setRetention(event.target.value as Retention)}>
                <option value="30d">保留 30 天</option>
                <option value="keep">长期保留</option>
                <option value="none">不留备份</option>
              </select>
            </div>
            {permanent ? <p>移除后无法恢复。下一步仍需确认。</p> : <>
              <p>{retention === "30d" ? dateTime(plan.expiresAt) + " 到期，届时应用会自动清理。" : "保留至恢复或手动清理。"}可从「已移除」恢复。</p>
              <p>{plan.protected ? "备份内容由当前 Windows 账号加密，恢复时需使用同一账号。" : "备份可能含未加密的个人配置，请勿分享。"}</p>
            </>}
          </div>
          <p className="repair-impact">同名独立副本和远端仓库不受影响。{!skill.missing && !plan.link && "其他位置的链接会保留，可能暂时失效。"}</p>
        </>}
      </>}
      {action.kind === "removed" && !purge && <>
        <p>到期备份会自动清理，需要时可提前改为长期保留。恢复不会覆盖现有文件和同名记录。</p>
        {feedback && <p role="status" className="backup-notice">{feedback}</p>}
        {!removed && !error && <p role="status">正在读取…</p>}
        {removed?.length === 0 && <div className="empty"><ArchiveRestore size={25} />没有已移除的 Skill</div>}
        {!!removed?.length && <div className="backup-total">
          <strong>{removed.length} 份备份 · {formatBytes(removed.reduce((sum, row) => sum + row.sizeBytes, 0))}</strong>
          {removed.length > 1 && <button type="button" className="remove-skill" disabled={busy} onClick={() => void previewPurge(removed)}>清空全部</button>}
        </div>}
        {removed?.map((item) => <div key={item.id} className="removed-row">
          <div><strong>{item.name}</strong>
            <span>{item.recordOnly ? "仅安装记录" : item.link ? "目录链接" : "本机安装"} · {formatBytes(item.sizeBytes)} · {item.protected ? "Windows 账号加密" : "未加密"}</span>
            <span>{dateTime(item.removedAt)} 移除</span>
            <span className="archive-deadline">{retentionLabel(item)}</span>
            <code>{item.path}</code>
          </div>
          <div className="archive-actions">
            <button className="button secondary" type="button" disabled={running || busy} onClick={() => void restore(item)}>恢复</button>
            {item.expiresAt && <button className="manage-agents" type="button" disabled={busy} onClick={() => void keep(item)}>长期保留</button>}
            <button className="remove-skill" type="button" disabled={busy} onClick={() => void previewPurge([item])}>彻底删除</button>
          </div>
        </div>)}
      </>}
      {purge && <>
        <div className="repair-name"><Trash2 size={18}/><h3>彻底删除 {purge.preview.count} 份备份？</h3></div>
        <div role="alert" className="warning">备份中的文件、个人配置和安装记录将无法通过 SkillDock 恢复。现有安装和远端仓库不受影响。</div>
        <p>将清理 {formatBytes(purge.preview.sizeBytes)} 本机备份</p>
        {purge.items.map((item) => <div className="removed-row" key={item.id}><div><strong>{item.name}</strong><code>{item.path}</code></div></div>)}
      </>}
      {error && <p className="warning" role="alert">{error}</p>}
      {!busy && stale && <p className="warning" role="alert">清单已刷新，请返回重新核对后再确认。</p>}
    </section>
    <footer className="modal-footer">
      <button type="button" className="button secondary" onClick={purge ? () => setPurge(undefined) : permanentToken ? () => setPermanentToken("") : close} disabled={busy}>{permanentToken ? "返回" : action.kind === "removed" && !purge ? "完成" : "取消"}</button>
      {purge && <button className="button danger" type="button" disabled={busy} onClick={() => void confirmPurge()}>确认彻底删除</button>}
      {action.kind === "update" && <button type="button" className="button primary" onClick={() => void confirm()}
        disabled={busy || running || stale || !diff?.files.length || !!diff.comparisonOnly}>{busy ?
          <><ProgressRing />正在更新…</> : "确认更新"}</button>}
      {action.kind === "protect" && <button type="button" className="button primary" onClick={() => void confirm()} disabled={busy || running || stale}>
        {busy ? <><ProgressRing />正在备份并更新…</> : "确认备份并更新"}
      </button>}
      {action.kind === "remove" && plan && <button type="button" className="button danger" onClick={() => void confirm()} disabled={busy || running || stale}>
        {busy ? "正在处理…" : permanentToken ? "确认永久移除" : permanent ? "下一步" : "确认移除"}
      </button>}
    </footer>
  </>;
}

import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowUpRight, Check, ChevronRight, CircleAlert, Clock3, Folder, History, ListFilter, RefreshCw, Search, Settings2, UserRound, X } from "lucide-react";
import { api } from "./transport";
import type { Activity, ActivityHistory, ActivityItem, Skill } from "./transport";

type Props = {
  revision: number;
  initialSearch: string;
  skills: Skill[];
  locate: (id: string) => void;
};

const categories = [
  ["all", "全部"], ["check", "检查记录"], ["user", "用户操作"], ["issues", "需关注"],
] as const;
type Filter = typeof categories[number][0];

const kindLabel = { check: "检查记录", user: "用户操作", system: "自动维护" };
const clock = new Intl.DateTimeFormat("zh-CN", { hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23" });
const day = (date: Date) => [date.getFullYear(), String(date.getMonth()+1).padStart(2,"0"), String(date.getDate()).padStart(2,"0")].join("-");
const match = (needle: string, ...values: (string | undefined)[]) =>
  values.some((v) => v?.toLowerCase().includes(needle));
const matchesItem = (item: ActivityItem, needle: string) => match(needle, item.name, item.scope, item.state, item.change, item.from, item.to);
const keyFinding = (item: ActivityItem) => item.attention || item.change || item.state === "有更新";

function dateHeading(date: string) {
  const now = new Date();
  if (day(now) === date) return "今天";
  now.setDate(now.getDate() - 1);
  return day(now) === date ? "昨天" : date;
}

function duration(entry: Activity) {
  const ms = Date.parse(entry.at) - Date.parse(entry.started);
  if (ms < 100) return "不到 0.1 秒";
  return ms >= 60000 ? Math.floor(ms / 60000) + " 分 " + Math.floor(ms / 1000 % 60) + " 秒" : (ms / 1000).toFixed(1) + " 秒";
}

function Result({ entry }: { entry: Activity }) {
  const bad = entry.result !== "success";
  const Icon = bad ? CircleAlert : Check;
  return <span className={"event-result " + entry.result}><Icon size={13} />
    {entry.result === "failed" ? "未完成" : bad ? "需关注" : "已完成"}
  </span>;
}

function Detail({ entry, query, current, locate }: {
  entry: Activity; query: string; current: Set<string>; locate: Props["locate"];
}) {
  const [all, setAll] = useState(false);
  const items = entry.items ?? [];
  const hits = query ? items.filter((item) => matchesItem(item, query)) : [];
  const focus = hits.length ? hits : items.filter(keyFinding);
  const check = entry.kind === "check";
  const filtered = !all && check && focus.length > 0 && focus.length < items.length;
  const visible = filtered ? focus : items;
  const time = new Date(entry.at);
  return <section className="event-detail" aria-label="记录详情">
    <div className="event-kicker"><span>{kindLabel[entry.kind]}</span><Result entry={entry} /></div>
    <h3>{entry.title}{entry.target && " · " + entry.target}</h3>
    {entry.scope && <p className="event-scope"><Folder size={13} />{entry.scope}</p>}
    <div className="event-time"><Clock3 size={13} />
      <time dateTime={entry.at} title={"开始时间 " + day(new Date(entry.started)) + " " + clock.format(new Date(entry.started))}>{day(time)} {clock.format(time)}</time>
      {(check || Date.parse(entry.at) - Date.parse(entry.started) >= 100) && <span>耗时 {duration(entry)}</span>}
    </div>
    <div className={"event-summary " + entry.result}>{entry.summary}</div>
    {entry.notes?.map((note) => <p className="event-help" key={note}>{note}</p>)}
    {entry.first && <p className="event-help">这是首次检查的清单，以后会标出与上次检查相比的变化。</p>}
    {items.length > 0 && <>
      <div className="event-section">
        <h4>{check ? (filtered ? (hits.length ? "匹配的记录" : "重点结果") : "检查明细") : "操作明细"} · {visible.length}</h4>
        {check && focus.length > 0 && focus.length < items.length && <button type="button" onClick={() => setAll(!all)}>
          {all ? "收起" : "查看全部 " + items.length + " 项"}
        </button>}
      </div>
      <ul className="event-items">
        {visible.map((item, i) => {
          const id = item.id;
          const canLocate = id && current.has(id);
          return <li key={id || i}>
            <div className="event-item-title">
              <strong>{item.name}</strong>
              {item.state && <span className={item.attention ? "attention" : item.state === "有更新" ? "available" : ""}>{item.state}</span>}
            </div>
            <div className="event-item-info">
              {item.scope && <span>{item.scope}</span>}
              {item.change && <span className="event-change">{item.change}</span>}
              {!!item.files && <span>{item.files} 个变动文件</span>}
              {!!item.protected && <span>保护 {item.protected} 个文件</span>}
            </div>
            {(item.from || item.to || canLocate) && <div className="event-item-end">
              {(item.from || item.to) && <code>{item.from ? "安装 " + item.from : ""}{item.from && item.to && item.from !== item.to && " → "}{item.from !== item.to && item.to && (check ? "上游 " : "更新至 ") + item.to}</code>}
              {canLocate && <button type="button" onClick={() => locate(id)}>查看当前状态 <ArrowUpRight size={13} /></button>}
            </div>}
          </li>;
        })}
      </ul>
    </>}
  </section>;
}

export function ActivityHistoryView({ revision, initialSearch, skills, locate }: Props) {
  const [history, setHistory] = useState<ActivityHistory>();
  const [error, setError] = useState("");
  const [query, setQuery] = useState(initialSearch);
  const [category, setCategory] = useState<Filter>("all");
  const [days, setDays] = useState(0);
  const [selected, setSelected] = useState<string>();
  const [limit, setLimit] = useState(40);
  const [retry, setRetry] = useState(0);
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    let active = true;
    void api.history().then((data) => {
      if (active) { setHistory(data); setError(""); }
    }).catch(() => { if (active) setError("暂时无法读取活动记录。"); });
    return () => { active = false; };
  }, [revision, retry]);
  const needle = query.trim().toLowerCase();
  const current = useMemo(() => new Set(skills.map((skill) => skill.id)), [skills]);
  const results = useMemo(() => {
    const since = new Date();
    since.setHours(0,0,0,0);
    since.setDate(since.getDate() - days + 1);
    return (history?.entries ?? []).filter((e) => {
      if (category === "issues" ? e.result === "success" : category !== "all" && category !== e.kind) return false;
      if (days && Date.parse(e.at) < since.getTime()) return false;
      return !needle || match(needle, e.title, e.target, e.scope, e.summary, kindLabel[e.kind], day(new Date(e.at))) ||
        e.notes?.some((note) => match(needle,note)) ||
        !!e.items?.some((item) => matchesItem(item, needle));
    });
  }, [history, category, needle, days]);
  useEffect(() => {
    setLimit(40);
    setSelected(undefined);
    list.current?.scrollTo(0, 0);
  }, [category, needle, days]);

  const active = results.find((e) => e.id === selected) ?? results[0];
  const filtered = !!needle || !!days || category !== "all";
  return <div className="event-view">
    <div className="event-toolbar">
      <div className="event-tabs" role="group" aria-label="记录类型">
        {categories.map(([id, label]) => <button type="button" key={id} aria-pressed={category === id}
          onClick={() => setCategory(id)}>{label}</button>)}
      </div>
      <select className="check-frequency" aria-label="时间范围" value={days} onChange={(e) => setDays(Number(e.target.value))}>
        <option value={0}>全部时间</option><option value={1}>今天</option><option value={7}>近 7 天</option><option value={30}>近 30 天</option>
      </select>
      <label className="search"><Search size={15} /><input value={query} type="text" aria-label="搜索活动记录"
        placeholder="搜索 Skill、项目或操作" onChange={(e) => setQuery(e.target.value)} />
        {query && <button type="button" aria-label="清空搜索" onClick={() => setQuery("")}><X size={14} /></button>}
      </label>
    </div>
    {(error || history?.warning) && <div className="warning" role="alert">{error || history?.warning}
      <button type="button" className="manage-agents" onClick={() => setRetry(retry + 1)}>重新读取</button></div>}
    {active ? <div className="event-split">
      <div className="event-list" ref={list} role="region" aria-label="活动时间线">
        {results.slice(0, limit).map((entry,index) => {
          const date = new Date(entry.at);
          const group = day(date);
          const Icon = entry.kind === "check" ? RefreshCw : entry.kind === "user" ? UserRound : Settings2;
          return <div key={entry.id}>
            {(index === 0 || group !== day(new Date(results[index-1]!.at))) && <h3>{dateHeading(group)}</h3>}
            <button type="button" className="event-row" aria-pressed={entry.id === active.id} onClick={() => setSelected(entry.id)}>
              <span className={"event-icon event-icon-" + entry.kind}><Icon size={15} /></span>
              <span className="event-line"><strong>{entry.title}{entry.target && " · " + entry.target}</strong>
                <time dateTime={entry.at}>{clock.format(date)}</time></span>
              <span className="event-caption">{entry.result !== "success" && <i className={entry.result} />}{entry.scope && entry.scope + " · "}{entry.summary}</span>
              <ChevronRight className="row-arrow" size={15} />
            </button>
          </div>;
        })}
        {results.length > limit && <button type="button" className="event-more" onClick={() => setLimit(limit+40)}>加载更多</button>}
      </div>
      <Detail key={active.id+"-"+needle} entry={active} current={current} query={needle} locate={locate} />
    </div> : <div className="empty event-empty">
      {filtered ? <ListFilter size={26} /> : <History size={26} />}
      {!history && !error ? "正在读取…" : filtered ? "没有符合条件的记录" : "完成检查或操作后，记录会显示在这里。"}
      {filtered && <button className="button secondary" type="button" onClick={() => { setQuery(""); setDays(0); setCategory("all"); }}>清除筛选</button>}
    </div>}
    <div className="event-footer"><span>共 {results.length} 条{history?.more && " · 仅显示最近 1000 条"}</span>
      <span>仅保存在本机 · 不记录配置内容和命令输出</span></div>
  </div>;
}

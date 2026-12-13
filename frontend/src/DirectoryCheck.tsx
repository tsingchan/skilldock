import { useEffect, useState } from "react";
import { Check, CircleAlert, Folder } from "lucide-react";
import type { RootCheck } from "./transport";

export function DirectoryCheck({ check }: { check: RootCheck }) {
  const [visible, setVisible] = useState(true);

  // The parent keys this component by request. An old timer cannot hide the
  // next directory's progress, and ordinary dashboard refreshes don't reset it.
  useEffect(() => {
    if (!check.done) return;
    const timer = window.setTimeout(() => setVisible(false), 3000);
    return () => window.clearTimeout(timer);
  }, [check.done]);

  if (!visible) return null;
  const folder = check.path.split(/[\\/]/).filter(Boolean).at(-1) || check.path;
  const warning = check.done && (check.warning || check.unverified > 0);
  const Icon = !check.done ? Folder : warning ? CircleAlert : Check;
  const result = check.warning ? "部分内容未能读取" :
    check.unverified ? check.unverified + " 项未能核实" :
    check.records ? "发现 " + check.records + " 条记录" : "未发现 Skill";
  return <div className={"directory-tip" + (warning ? " caution" : "")} title={check.path} role="status" aria-live="polite" aria-atomic="true">
    <Icon size={14} strokeWidth={2} aria-hidden="true" />
    {check.done
      ? <>检查完毕 · <bdi className="checked-folder">{folder}</bdi> · {result}</>
      : <>正在检查「<bdi>{folder}</bdi>」中的 Skill</>}
  </div>;
}

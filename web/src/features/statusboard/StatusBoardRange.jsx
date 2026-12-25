import React, { lazy, Suspense, useEffect, useRef, useState } from "react";
import { CalendarDays, ChevronDown } from "lucide-react";
import { rangePresets } from "./chartData";
import { dateRangeDraft, formatRange } from "./dateRange";
import { Button } from "../../components/ui/Button";
import { Popover, PopoverContent, PopoverTrigger } from "../../components/ui/Popover";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "../../components/ui/Select";

const DateTimeRangePicker = lazy(() => import("./DateTimeRangePicker").then((module) => ({ default: module.DateTimeRangePicker })));

export function StatusBoardRange({ value, onChange, window, children }) {
  const [selection, setSelection] = useState(value.preset || "recent");
  const [open, setOpen] = useState(false);
  const pendingCustom = useRef(false);
  const [draft, setDraft] = useState(() => dateRangeDraft(value, window));
  useEffect(() => { setSelection(value.preset || "recent"); }, [value]);
  const changeOpen = (next) => {
    if (next) setDraft(dateRangeDraft(value, window));
    else if (value.preset !== "custom") setSelection(value.preset || "recent");
    setOpen(next);
  };
  const select = (preset) => {
    setSelection(preset);
    if (preset === "custom") pendingCustom.current = true;
    else { setOpen(false); onChange({ preset }); }
  };
  return <section className="status-time-range" aria-label="看板时间范围">
    <div className="status-range-controls"><span className="status-range-label">时间范围</span><Select value={selection} onValueChange={select}><SelectTrigger aria-label="时间范围"><SelectValue /></SelectTrigger><SelectContent onCloseAutoFocus={(event) => {
      if (pendingCustom.current) {
        event.preventDefault();
        pendingCustom.current = false;
        requestAnimationFrame(() => changeOpen(true));
      }
    }}>{Object.entries(rangePresets).map(([key, label]) => <SelectItem key={key} value={key}>{label}</SelectItem>)}</SelectContent></Select>
      {selection === "custom" && <Popover open={open} onOpenChange={changeOpen}><PopoverTrigger asChild><Button type="button" variant="outline" className="status-range-trigger" aria-label="选择自定义时间范围"><CalendarDays size={15} /><span>{value.preset === "custom" ? formatRange(value) : "选择开始与结束时间"}</span><ChevronDown size={14} /></Button></PopoverTrigger><PopoverContent align="start" className="status-range-popover" aria-label="自定义时间范围"><Suspense fallback={<div className="status-range-loading" role="status">正在加载日期范围…</div>}><DateTimeRangePicker initialDraft={draft} onApply={(range) => { onChange(range); setOpen(false); }} onCancel={() => changeOpen(false)} /></Suspense></PopoverContent></Popover>}
      {children}
    </div>
    <small>{window ? (value.preset !== "custom" ? `${formatRange(window)} · ` : "") : "按每个看板项设置的最近执行次数展示 · "}历史范围受记录保留策略限制</small>
  </section>;
}

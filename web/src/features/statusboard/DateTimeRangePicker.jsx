import React, { useEffect, useState } from "react";
import { DayPicker } from "react-day-picker";
import { zhCN } from "react-day-picker/locale";
import "react-day-picker/style.css";
import { Button } from "../../components/ui/Button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "../../components/ui/Select";
import { formatRangeDate, resolveDateRange } from "./dateRange";

const hours = Array.from({ length: 24 }, (_, index) => String(index).padStart(2, "0"));
const minutes = Array.from({ length: 60 }, (_, index) => String(index).padStart(2, "0"));

function TimeSelect({ label, value, onChange }) {
  const [hour, minute] = value.split(":");
  return <div className="status-range-clock" role="group" aria-label={label}>
    <Select value={hour} onValueChange={(next) => onChange(`${next}:${minute}`)}><SelectTrigger aria-label={`${label}小时`}><SelectValue /></SelectTrigger><SelectContent className="status-range-time-options">{hours.map((time) => <SelectItem key={time} value={time}>{time}</SelectItem>)}</SelectContent></Select>
    <span aria-hidden="true">:</span>
    <Select value={minute} onValueChange={(next) => onChange(`${hour}:${next}`)}><SelectTrigger aria-label={`${label}分钟`}><SelectValue /></SelectTrigger><SelectContent className="status-range-time-options">{minutes.map((time) => <SelectItem key={time} value={time}>{time}</SelectItem>)}</SelectContent></Select>
  </div>;
}

export function DateTimeRangePicker({ initialDraft, onApply, onCancel }) {
  const [draft, setDraft] = useState(initialDraft);
  const [error, setError] = useState("");
  const [compact, setCompact] = useState(() => globalThis.matchMedia?.("(max-width: 640px)").matches ?? false);
  useEffect(() => {
    const media = globalThis.matchMedia?.("(max-width: 640px)");
    if (!media) return undefined;
    const update = () => setCompact(media.matches);
    media.addEventListener("change", update);
    return () => media.removeEventListener("change", update);
  }, []);
  const change = (patch) => { setDraft((current) => ({ ...current, ...patch })); setError(""); };
  const apply = (event) => {
    event.preventDefault();
    const result = resolveDateRange(draft);
    if (result.error) { setError(result.error); return; }
    onApply(result.value);
  };
  return <form onSubmit={apply} className="status-range-picker">
    <header><strong>选择时间范围</strong><span>点击开始、结束日期 · 最长 90 天</span></header>
    <DayPicker mode="range" selected={draft.days} onSelect={(days) => change({ days })} numberOfMonths={compact ? 1 : 2} defaultMonth={draft.days?.from} locale={zhCN} weekStartsOn={1} disabled={{ after: new Date() }} endMonth={new Date()} showOutsideDays={false} fixedWeeks autoFocus navLayout="after" />
    <div className="status-range-endpoints">{[{ key: "from", label: "开始时间" }, { key: "to", label: "结束时间" }].map(({ key, label }) => <div key={key} className="status-range-endpoint"><div><span>{label}</span><strong>{formatRangeDate(draft.days?.[key])}</strong></div><TimeSelect label={label} value={draft[`${key}Time`]} onChange={(time) => change({ [`${key}Time`]: time })} /></div>)}</div>
    <div className="status-range-picker-footer"><span className={error ? "field-error" : ""} role={error ? "alert" : undefined}>{error || `按浏览器本地时区 ${Intl.DateTimeFormat().resolvedOptions().timeZone} 查询`}</span><div><Button type="button" size="sm" variant="ghost" onClick={onCancel}>取消</Button><Button type="submit" size="sm">应用时间范围</Button></div></div>
  </form>;
}

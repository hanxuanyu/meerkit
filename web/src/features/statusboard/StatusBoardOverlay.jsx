import React, { useEffect, useMemo, useState } from "react";
import { Check, Layers3, Plus } from "lucide-react";
import { Button } from "../../components/ui/Button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "../../components/ui/Select";
import { useTheme } from "../../lib/theme";
import { overlayCandidates, overlayColors, overlayLimit, overlayOption, overlayPreferences, overlayTypes, overlayUnits, resolveOverlay, toggleOverlay } from "./overlayData";
import { TimeSeriesChart, useCompactChart } from "./TimeSeriesChart";
import { StatusBoardRange } from "./StatusBoardRange";

const storageKey = "meerkit.status-board.overlay.v1";

function readSaved() {
  try {
    return overlayPreferences(JSON.parse(window.localStorage.getItem(storageKey) || "null"));
  } catch { return overlayPreferences(null); }
}

export function StatusBoardOverlay({ snapshot, range, onRangeChange, readOnly = false, onOpenExecution, onCreate, loading, error, children }) {
  const candidates = useMemo(() => overlayCandidates(snapshot?.groups), [snapshot?.groups]);
  const [saved, setSaved] = useState(() => readOnly ? overlayPreferences(null) : readSaved());
  const [draft, setDraft] = useState(null);
  const [viewing, setViewing] = useState(false);
  const series = resolveOverlay(draft || saved, candidates);
  const available = series.map(({ id, type }) => ({ id, type }));
  const blocked = loading || Boolean(error);

  useEffect(() => {
    if (readOnly) return;
    try { window.localStorage.setItem(storageKey, JSON.stringify(saved)); } catch { /* Storage may be disabled. */ }
  }, [saved, readOnly]);

  const select = () => setDraft({ ...saved, series: available });
  const selection = draft && {
    selected: new Set(series.map(({ id }) => id)),
    eligible: new Set(candidates.map(({ id }) => id)),
    toggle: (id) => setDraft(toggleOverlay({ ...draft, series: available }, id)),
  };
  const confirm = () => {
    setSaved({ series: available, normalized: draft.normalized || overlayUnits(series).length > 2 });
    setDraft(null);
    setViewing(true);
  };

  return <>
    <StatusBoardRange value={range} onChange={onRangeChange} window={snapshot?.window}>
      {!draft && !viewing && <Button type="button" size="sm" variant="outline" onClick={select} disabled={blocked || candidates.length < 2} title={candidates.length < 2 ? "至少需要两张数值卡片" : "勾选卡片进行对比"}><Layers3 size={15} />叠加分析</Button>}
    </StatusBoardRange>
    {draft && <div className="status-overlay-selection">
      <span role="status">已选 {series.length} / {overlayLimit} · 请勾选至少 2 张数值卡片</span>
      <Button size="sm" variant="ghost" onClick={() => setDraft(null)}>取消</Button>
      <Button size="sm" disabled={blocked || series.length < 2} onClick={confirm}><Check size={14} />确认</Button>
    </div>}
    {viewing && !draft && !blocked ? <section className="status-overlay-panel" aria-label="叠加指标分析">
      <header className="status-overlay-header">
        <div><Layers3 size={17} /><strong>叠加分析</strong></div>
        <div>
          <Button size="sm" variant="ghost" onClick={() => setViewing(false)}>返回看板</Button>
          <Button size="sm" variant="outline" onClick={select}>重新选择</Button>
          {!readOnly && onCreate && <Button size="sm" disabled={series.length < 2} onClick={() => { onCreate({
            name: "叠加分析", monitor_id: series[0].monitorID, grid_width: 0,
            visualization: { type: "overlay", ...saved, series: available },
          }); setViewing(false); }}><Plus size={14} />保存为卡片</Button>}
        </div>
      </header>
      <OverlaySettings series={series} value={saved} onChange={setSaved} />
      <OverlayChart series={series} value={saved} window={snapshot.window} readOnly={readOnly} onOpenExecution={onOpenExecution} />
      <div className="status-overlay-footnote">按实际采集时间展示，点击图例可隐藏或显示指标。{readOnly ? "仅分析当前分享范围内的数据。" : "点击数据点可查看执行记录。"}</div>
    </section> : children({ selection, candidates })}
  </>;
}

export function OverlaySettings({ series, value, onChange }) {
  const units = overlayUnits(series);
  const normalized = value.normalized || units.length > 2;
  return <>
    <div className="status-overlay-controls">
      <Select value={normalized ? "normalized" : "raw"} onValueChange={(mode) => onChange({ ...value, normalized: mode === "normalized" })}>
        <SelectTrigger aria-label="对比刻度"><SelectValue /></SelectTrigger>
        <SelectContent><SelectItem value="raw" disabled={units.length > 2}>原始数值 · 按单位分轴</SelectItem><SelectItem value="normalized">范围归一化 · 0–100</SelectItem></SelectContent>
      </Select>
    </div>
    {!normalized && <p className="status-overlay-hint">原始模式保留真实读数。相同单位的指标量级差异明显时，会自动使用独立纵轴，并通过不同线型区分趋势。</p>}
    {normalized && <p className="status-overlay-hint">{units.length > 2 && "超过两种单位，自动使用归一化。"}各指标按当前范围映射到 0–100，恒定值显示为 50。提示框保留原始读数。</p>}
    <div className="status-overlay-series">{series.map((entry, index) => <div className="status-overlay-series-row" key={entry.id}>
      <span className="status-overlay-dot" style={{ "--overlay-color": overlayColors[index] }} />
      <strong title={`${entry.group} · ${entry.item.name}`}>{entry.item.name}<small>{entry.group} · {normalized ? "归一化 0–100" : `${units.indexOf(entry.item.unit || "") === 0 ? "左轴" : "右轴"} · ${entry.item.unit || "无单位"}`}</small></strong>
      <Select value={entry.type} onValueChange={(type) => onChange({ ...value, series: value.series.map((item) => item.id === entry.id ? { ...item, type } : item) })}>
        <SelectTrigger aria-label={`${entry.item.name}图表类型`}><SelectValue /></SelectTrigger>
        <SelectContent>{Object.entries(overlayTypes).map(([type, label]) => <SelectItem key={type} value={type}>{label}</SelectItem>)}</SelectContent>
      </Select>
    </div>)}</div>
  </>;
}

export function OverlayChart({ series, value, window: windowRange, readOnly, onOpenExecution }) {
  const { resolvedTheme } = useTheme();
  const compact = useCompactChart();
  if (series.length < 2) return <div role="status" className="status-overlay-empty">{readOnly ? "分享范围内可用的来源指标不足两个" : "可用指标不足两个，请重新选择来源"}</div>;
  const normalized = value.normalized || overlayUnits(series).length > 2;
  const option = overlayOption(series, windowRange, resolvedTheme === "dark", compact, normalized);
  return <>
    {series.length < value.series.length && <span className="status-overlay-hint" role="status">部分来源已失效，仅显示可用指标。</span>}
    <TimeSeriesChart option={option} label={`叠加分析图，包含${series.map((entry) => entry.item.name).join("、")}`}
      empty={!option.series.some((entry) => entry.data.some((point) => point.value[1] != null))}
      onPointClick={(point) => { if (!readOnly && point?.sample?.record_id) onOpenExecution?.(point.monitorID, point.sample.record_id); }} />
  </>;
}

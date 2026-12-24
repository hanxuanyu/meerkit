import React, { useEffect, useMemo, useState } from "react";
import { Layers3, Plus, RotateCcw, X } from "lucide-react";
import { Button } from "../../components/ui/Button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "../../components/ui/Select";
import { useTheme } from "../../lib/theme";
import { overlayCandidates, overlayColors as colors, overlayLimit, overlayOption, overlayPreferences, overlayTypes as chartChoices, overlayUnits } from "./overlayData";
import { TimeSeriesChart, useCompactChart } from "./TimeSeriesChart";

const storageKey = "meerkit.status-board.overlay.v1";

function readSaved() {
  try {
    const value = JSON.parse(window.localStorage.getItem(storageKey) || "null");
    return overlayPreferences(value);
  } catch { return { series: [], normalized: false }; }
}

export function StatusBoardOverlay({ snapshot, window: windowRange, readOnly = false, onOpenExecution, persist = true, loading = false, error = "" }) {
  const candidates = useMemo(() => overlayCandidates(snapshot.groups), [snapshot.groups]);
  const [saved, setSaved] = useState(() => persist ? readSaved() : overlayPreferences(null));
  const [picker, setPicker] = useState("");
  const { resolvedTheme } = useTheme();
  const compact = useCompactChart();

  useEffect(() => {
    if (!persist) return;
    try { window.localStorage.setItem(storageKey, JSON.stringify(saved)); } catch { /* Private browsing may block local storage. */ }
  }, [saved, persist]);

  const series = saved.series.map((entry) => {
    const candidate = candidates.find((value) => value.id === entry.id);
    return candidate ? { ...candidate, type: entry.type } : null;
  }).filter(Boolean);
  const units = overlayUnits(series);
  const unitCount = units.length;
  const unavailable = saved.series.filter((entry) => !candidates.some((candidate) => candidate.id === entry.id));
  const remaining = candidates.filter((candidate) => !saved.series.some((entry) => entry.id === candidate.id));
  const option = overlayOption(series, windowRange, resolvedTheme === "dark", compact, saved.normalized);

  const add = () => {
    if (!picker || saved.series.length >= overlayLimit || !remaining.some((entry) => entry.id === picker)) return;
    setSaved((current) => ({ ...current, series: [...current.series, { id: picker, type: "line" }] }));
    setPicker("");
  };

  if (!candidates.length && !saved.series.length) return null;

  return <section className="status-overlay-panel" aria-label="叠加指标分析" aria-busy={loading}>
    <header className="status-overlay-header"><div><span className="status-overlay-icon"><Layers3 size={17} /></span><span><strong>叠加指标分析</strong><small>把多个数值放在同一时间轴，观察关联变化 · {persist ? "选择仅保存在此浏览器" : "仅分析当前分享范围"}</small></span></div><span>{series.length} / 6 指标</span></header>
    <div className="status-overlay-controls">
      <label className="sr-only" htmlFor="status-overlay-add">选择要叠加的数值指标</label>
      <Select value={picker} onValueChange={setPicker} disabled={!remaining.length || saved.series.length >= overlayLimit}><SelectTrigger id="status-overlay-add" aria-label="选择要叠加的数值指标"><SelectValue placeholder="添加数值指标" /></SelectTrigger><SelectContent>{remaining.map((candidate) => <SelectItem key={candidate.id} value={candidate.id}>{candidate.group} · {candidate.item.name}{candidate.item.unit ? ` (${candidate.item.unit})` : ""}</SelectItem>)}</SelectContent></Select>
      <Button size="sm" variant="outline" disabled={!picker || saved.series.length >= overlayLimit} onClick={add}><Plus size={14} />添加指标</Button>
      <Select value={saved.normalized ? "normalized" : "raw"} onValueChange={(value) => setSaved((current) => ({ ...current, normalized: value === "normalized" }))}><SelectTrigger aria-label="对比刻度"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="raw">原始数值 · 按单位分轴</SelectItem><SelectItem value="normalized">范围归一化 · 0–100</SelectItem></SelectContent></Select>
      {saved.series.length > 0 && <Button size="sm" variant="ghost" onClick={() => setSaved({ series: [], normalized: false })}><RotateCcw size={14} />清空</Button>}
    </div>
    {series.length > 0 && <div className="status-overlay-series">{series.map((entry, index) => <div className="status-overlay-series-row" key={entry.id}><span className="status-overlay-dot" style={{ "--overlay-color": colors[index % colors.length] }} /><strong title={`${entry.group} · ${entry.item.name}`}>{entry.item.name}<small>{entry.group} · {saved.normalized ? "归一化 0–100" : `${units.indexOf(entry.item.unit || "") === 0 ? "左轴" : "右轴"} · ${entry.item.unit || "无单位"}`}</small></strong><Select value={entry.type} onValueChange={(type) => setSaved((current) => ({ ...current, series: current.series.map((value) => value.id === entry.id ? { ...value, type } : value) }))}><SelectTrigger aria-label={`${entry.item.name}图表类型`}><SelectValue /></SelectTrigger><SelectContent>{Object.entries(chartChoices).map(([type, label]) => <SelectItem key={type} value={type}>{label}</SelectItem>)}</SelectContent></Select><Button size="sm" variant="ghost" aria-label={`移除${entry.item.name}`} onClick={() => setSaved((current) => ({ ...current, series: current.series.filter((value) => value.id !== entry.id) }))}><X size={14} /></Button></div>)}</div>}
    {unavailable.length > 0 && !loading && !error && <p className="status-overlay-hint" role="status">{unavailable.length} 个已选指标已删除、类型已变更或不在当前分享范围内。<Button size="sm" variant="ghost" onClick={() => setSaved((current) => ({ ...current, series: current.series.filter((entry) => candidates.some((candidate) => candidate.id === entry.id)) }))}>移除不可用指标</Button></p>}
    {unitCount > 2 && !saved.normalized && <div className="status-overlay-warning" role="status">已选指标包含 {unitCount} 种单位，原始数值最多支持两种单位。<Button size="sm" variant="outline" onClick={() => setSaved((current) => ({ ...current, normalized: true }))}>切换范围归一化</Button></div>}
    {saved.normalized && <p className="status-overlay-hint">每个指标按所选范围内的最小值和最大值映射到 0–100，恒定值显示为 50。此刻度用于比较变化形态，不代表增长率或相关系数。提示框保留原始读数。</p>}
    {series.length === 1 && <div className="status-overlay-empty">至少选择两个指标后显示叠加图表。</div>}
    {!series.length && <div className="status-overlay-empty">{candidates.length ? "选择多个数值看板项。每个指标可单独设置折线、柱状或面积，并可在图例中点击隐藏或显示。" : "当前范围没有可对比的数值指标，可先添加数值看板项。"}</div>}
    {series.length >= 2 && (loading || error) ? <div className="status-overlay-empty" role="status">{loading ? "正在获取所选时间范围的数据…" : "数据加载失败，叠加分析暂不可用"}</div> : series.length >= 2 && option && <><TimeSeriesChart option={option} label={`叠加分析图，包含${series.map((entry) => entry.item.name).join("、")}`} empty={!option.series.some((entry) => entry.data.some((point) => point.value[1] != null))} onPointClick={(point) => { if (!readOnly && point?.sample?.record_id) onOpenExecution?.(point.monitorID, point.sample.record_id); }} /><div className="status-overlay-footnote">点击图例可隐藏或显示指标。按实际采集时间展示，不对齐补点或填补缺失值。各指标独立抽样，提示框标明实际采样时间。{!readOnly && "点击数据点可查看执行记录。"}视觉同步不代表因果关系。</div></>}
  </section>;
}

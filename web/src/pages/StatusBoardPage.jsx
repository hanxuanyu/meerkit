import React, { useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import { Activity, ChevronDown, Copy, Edit3, Plus, RadioTower, Share2, Trash2, ArrowUp, ArrowDown, Info } from "lucide-react";
import { api } from "../lib/api";
import { duplicateStatusBoardDraft } from "../lib/duplicates";
import { PageHeader } from "../components/layout/PageHeader";
import { ActionMenu } from "../components/ui/ActionMenu";
import { Badge } from "../components/ui/Badge";
import { Button } from "../components/ui/Button";
import { Card } from "../components/ui/Card";
import { DeleteConfirmDialog } from "../components/ui/DeleteConfirmDialog";
import { EmptyState } from "../components/ui/EmptyState";
import { IconButton } from "../components/ui/IconButton";
import { StatusBoardDialog } from "../features/statusboard/StatusBoardDialog";
import { StatusBoardShareDialog } from "../features/statusboard/StatusBoardShareDialog";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "../components/ui/Tooltip";

import { StatusHistoryChart } from "../features/statusboard/StatusHistoryChart";
import { StatusBoardRange } from "../features/statusboard/StatusBoardRange";
import { StatusBoardOverlay } from "../features/statusboard/StatusBoardOverlay";
import { formatChartDate, numericSummary, statusBoardQuery } from "../features/statusboard/chartData";

const levelLabels = { success: "正常", warning: "警告", failure: "失败", unknown: "未知" };
const STATUS_BAR_WIDTH = 5;
const STATUS_BAR_GAP = 3;
const STATUS_BAR_MIN_HEIGHT = 10;
const STATUS_BAR_HEADROOM = 1.08;

export function StatusBoardPage({ monitors, channels, refreshVersion = 0, onOpenExecution, notify }) {
  const [range, setRange] = useState({ preset: "recent" });
  const requestSequence = useRef(0);
  const [snapshot, setSnapshot] = useState({ groups: [] });
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [editing, setEditing] = useState(undefined);
  const [deleteTarget, setDeleteTarget] = useState(null);
  const [deleting, setDeleting] = useState(false);
  const [shareDialogOpen, setShareDialogOpen] = useState(false);

  const load = useCallback(async ({ quiet = false } = {}) => {
    const sequence = ++requestSequence.current;
    if (!quiet) setLoading(true);
    setError("");
    try {
      const result = await api(`/api/v1/status-board${statusBoardQuery(range)}`);
      if (sequence === requestSequence.current) setSnapshot(result);
    }
    catch (loadError) { if (sequence === requestSequence.current) setError(loadError.message); }
    finally { if (sequence === requestSequence.current) setLoading(false); }
  }, [range]);

  useEffect(() => {
    void load();
    const timer = window.setInterval(() => { if (document.visibilityState === "visible") void load({ quiet: true }); }, 30000);
    return () => { window.clearInterval(timer); requestSequence.current += 1; };
  }, [load, refreshVersion]);
  const reportError = useCallback((message) => notify?.(message, "error"), [notify]);
  useEffect(() => {
    let active = true;
    let socket;
    let retryTimer;
    let reloadTimer;
    let delay = 1000;
    const connect = () => {
      if (!active) return;
      const protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
      socket = new WebSocket(`${protocol}//${window.location.host}/api/v1/status-board/ws`);
      socket.onopen = () => { delay = 1000; void load({ quiet: true }); };
      socket.onmessage = (message) => {
        try {
          const event = JSON.parse(message.data);
          if (event.type !== "connected") {
            window.clearTimeout(reloadTimer);
            reloadTimer = window.setTimeout(() => void load({ quiet: true }), 200);
          }
        } catch { void load({ quiet: true }); }
      };
      socket.onerror = () => socket?.close();
      socket.onclose = () => {
        if (!active) return;
        retryTimer = window.setTimeout(connect, delay);
        delay = Math.min(delay * 2, 15000);
      };
    };
    connect();
    return () => { active = false; window.clearTimeout(retryTimer); window.clearTimeout(reloadTimer); socket?.close(); };
  }, [load]);

  const saved = () => {
    const message = editing?.id ? "看板项已更新" : editing?.__duplicate ? "看板项副本已创建" : "看板项已创建";
    setEditing(undefined);
    notify?.(message);
    void load({ quiet: true });
  };
  const moveItem = async (group, index, direction) => {
    const items = group.items;
    const target = index + direction;
    if (target < 0 || target >= items.length) return;
    const reordered = [...items];
    [reordered[index], reordered[target]] = [reordered[target], reordered[index]];
    try {
      await Promise.all(reordered.map((item, order) => api(`/api/v1/status-board/items/${item.id}`, { method: "PATCH", body: JSON.stringify({ sort_order: order }) })));
      void load({ quiet: true });
    } catch (moveError) { notify?.(moveError.message, "error"); }
  };
  const confirmDelete = async (event) => {
    event.preventDefault();
    if (!deleteTarget || deleting) return;
    setDeleting(true);
    try {
      await api(`/api/v1/status-board/items/${deleteTarget.id}`, { method: "DELETE" });
      setDeleteTarget(null);
      notify?.("看板项已删除");
      void load({ quiet: true });
    } catch (deleteError) { notify?.(deleteError.message, "error"); }
    finally { setDeleting(false); }
  };

  const itemCount = snapshot.groups.reduce((total, group) => total + group.items.length, 0);
  return <div className="page-stack status-board-page"><PageHeader eyebrow="STATUS BOARD" title="状态看板" description={`${snapshot.groups.length} 个监控分组 · ${itemCount} 个看板项`} /><div className="status-board-toolbar"><span><Activity size={15} />{snapshot.groups.length} 个分组 · {itemCount} 个看板项</span><div><Button size="sm" variant="outline" onClick={() => setShareDialogOpen(true)} disabled={!snapshot.groups.length}><Share2 size={14} />分享</Button><Button size="sm" onClick={() => setEditing(null)} disabled={!monitors.length}><Plus size={14} />添加看板项</Button></div></div>
    <StatusBoardRange value={range} onChange={setRange} window={snapshot.window} />
    <StatusBoardOverlay snapshot={snapshot} window={snapshot.window} onOpenExecution={onOpenExecution} loading={loading} error={error} />
    {loading ? <div className="records-empty">正在加载状态看板...</div> : error ? <div className="records-empty field-error">{error}</div> : !snapshot.groups.length ? <Card className="section-card"><EmptyState icon={RadioTower} title="暂无看板项" description="添加一个监控结果或条件状态。" action={<Button onClick={() => setEditing(null)} disabled={!monitors.length}><Plus size={15} />添加看板项</Button>} /></Card> : <StatusBoardSnapshotView key={statusBoardQuery(range)} snapshot={snapshot} onEdit={setEditing} onDuplicate={(item) => setEditing(duplicateStatusBoardDraft(item))} onDelete={setDeleteTarget} onMove={moveItem} onOpenExecution={onOpenExecution} />}
    {editing !== undefined && <StatusBoardDialog item={editing || null} monitors={monitors} channels={channels} onClose={() => setEditing(undefined)} onSaved={saved} onError={reportError} />}
    <StatusBoardShareDialog open={shareDialogOpen} snapshot={snapshot} onOpenChange={setShareDialogOpen} notify={notify} />
    <DeleteConfirmDialog open={Boolean(deleteTarget)} onOpenChange={(open) => !open && !deleting && setDeleteTarget(null)} title="删除看板项" description={deleteTarget ? `将删除“${deleteTarget.name}”的看板配置和趋势状态，现有执行记录不会被删除。` : ""} busy={deleting} onConfirm={confirmDelete} />
  </div>;
}

export function StatusBoardSnapshotView({ snapshot, readOnly = false, onEdit, onDuplicate, onDelete, onMove, onOpenExecution }) {
  return <TooltipProvider delayDuration={220}><div className="status-board-groups">{(snapshot.groups || []).map((group) => <StatusBoardGroup key={group.monitor.id} group={group} window={snapshot.window} readOnly={readOnly} onEdit={onEdit} onDuplicate={onDuplicate} onDelete={onDelete} onMove={onMove} onOpenExecution={onOpenExecution} />)}</div></TooltipProvider>;
}

function StatusBoardGroup({ group, window, readOnly, onEdit, onDuplicate, onDelete, onMove, onOpenExecution }) {
  const [expanded, setExpanded] = useState(true);
  const contentID = useId();
  return <section className="status-board-group" data-state={expanded ? "open" : "closed"}>
    <header className="status-group-header">
      <div className="status-group-identity"><span className="status-group-icon"><Activity size={15} /></span><span><strong>{group.monitor.name}</strong><small>{group.monitor.module_type} · {group.items.length} 个看板项</small></span></div>
      <div className="status-group-controls"><Badge tone={group.monitor.enabled ? "success" : "muted"}>{group.monitor.enabled ? "监控中" : "已停用"}</Badge><IconButton className="status-group-trigger" size="sm" title={expanded ? "收起分组" : "展开分组"} aria-label={`${expanded ? "收起" : "展开"}${group.monitor.name}`} aria-controls={contentID} aria-expanded={expanded} onClick={() => setExpanded((current) => !current)}><ChevronDown className="status-group-chevron" size={16} /></IconButton></div>
    </header>
    <div id={contentID} className="status-group-content" aria-hidden={!expanded} inert={expanded ? undefined : ""}>
      <div className="status-group-content-inner"><div className="status-item-list">{group.items.map((item, index) => <StatusItemRow key={item.id} item={item} monitor={group.monitor} window={window} readOnly={readOnly} onEdit={() => onEdit?.(item)} onDuplicate={() => onDuplicate?.(item)} onDelete={() => onDelete?.(item)} onMoveUp={() => onMove?.(group, index, -1)} onMoveDown={() => onMove?.(group, index, 1)} onOpenExecution={onOpenExecution} />)}</div></div>
    </div>
  </section>;
}

function StatusItemRow({ item, monitor, window, readOnly, onEdit, onDuplicate, onDelete, onMoveUp, onMoveDown, onOpenExecution }) {
  const current = item.current;
  const chartType = item.visualization?.type || "status";
  const stats = numericSummary(item.samples);
  const activeRules = item.active_trend_rules ?? Object.values(item.runtime_state?.rules || {}).filter((rule) => rule.active).length;
  return <article className={`status-item-row${chartType !== "status" ? " has-chart" : ""}${readOnly ? " is-read-only" : ""}`} style={{ "--status-item-span": Math.max(1, Math.min(12, item.grid_width || 6)) }}>
    <div className="status-item-identity"><span className={`status-current-indicator ${sampleColorClass(current)}`} /><span><span className="status-item-title"><strong>{item.name}</strong><Tooltip><TooltipTrigger asChild><button type="button" className="status-item-info" aria-label={`${item.name}说明`}><Info size={14} /></button></TooltipTrigger><TooltipContent className="status-item-tooltip"><strong>{item.name}</strong><span>数据来源 · {item.source_label || "未指定"}</span><span>呈现方式 · {chartTypeLabel(chartType)}</span><span>展示数据 · {item.samples.length}{item.sampled ? ` / ${item.sample_count} 次执行（已抽样）` : ` / ${item.sample_count} 次执行`}</span>{window && <span>查询范围 · {formatChartDate(window.from)} 至 {formatChartDate(window.to)}</span>}{stats && <span>数值范围 · 最小 {stats.min.toFixed(2)}，最大 {stats.max.toFixed(2)}，均值 {stats.average.toFixed(2)}</span>}{item.samples.some((sample) => sample.approximate) && <span>包含页面缩略换算值，相关数值为近似值</span>}{item.sampled && <span>按时间抽样可能遗漏峰值，缩小时间范围可查看细节</span>}{chartType !== "status" && !readOnly && <span>图表支持触控缩放和拖动，点击数据点查看执行记录</span>}</TooltipContent></Tooltip></span><span className="status-item-subline">{!item.enabled && <Badge tone="muted">已停用</Badge>}{activeRules > 0 && <Badge tone="warning">趋势告警 {activeRules}</Badge>}</span></span></div>
    <div className="status-item-current"><span>{window ? "范围末值" : "当前值"}</span><div><strong title={current?.display || "未知"}>{current?.display || "未知"}{current?.numeric != null && item.unit ? ` ${item.unit}` : ""}</strong><Badge tone={toneForLevel(current?.level)}>{current?.label || levelLabels[current?.level] || "未知"}</Badge></div></div>
    {chartType === "status" ? <StatusBars ranged={Boolean(window)} item={item} monitorID={monitor.id} readOnly={readOnly} onOpenExecution={onOpenExecution} /> : <StatusHistoryChart item={item} window={window} monitorID={monitor.id} readOnly={readOnly} onOpenExecution={onOpenExecution} />}
    {!readOnly && <div className="status-item-actions"><IconButton size="sm" title="上移" aria-label={`${item.name}上移`} onClick={onMoveUp}><ArrowUp size={13} /></IconButton><IconButton size="sm" title="下移" aria-label={`${item.name}下移`} onClick={onMoveDown}><ArrowDown size={13} /></IconButton><ActionMenu label={`${item.name} 操作`} items={[{ label: "编辑", icon: Edit3, onSelect: onEdit }, { label: "复制", icon: Copy, onSelect: onDuplicate }, { label: "删除", icon: Trash2, destructive: true, onSelect: onDelete }]} /></div>}
  </article>;
}

function chartTypeLabel(type) {
  return { status: "状态条", stat: "指标卡", line: "折线图", smooth: "平滑曲线", step: "阶梯折线", area: "面积图", bar: "数值柱状图", scatter: "散点图" }[type] || type;
}

function StatusBars({ ranged, item, monitorID, readOnly, onOpenExecution }) {
  const viewportRef = useRef(null);
  const knownSampleIDsRef = useRef(null);
  const [activeSample, setActiveSample] = useState(null);
  const [viewportWidth, setViewportWidth] = useState(0);
  const activeSampleIndex = activeSample ? item.samples.findIndex((sample) => sample.record_id === activeSample.record_id) : -1;
  const layout = statusBarLayout(viewportWidth, item.samples.length);
  const displaySamples = ranged ? item.samples : scaleVisibleNumericSamples(item.samples, viewportWidth, layout);

  if (knownSampleIDsRef.current === null) {
    knownSampleIDsRef.current = new Set(item.samples.map((sample) => sample.record_id));
  }
  const enteringSampleIDs = new Set(item.samples.filter((sample) => !knownSampleIDsRef.current.has(sample.record_id)).map((sample) => sample.record_id));
  const previousSampleCount = knownSampleIDsRef.current.size;
  const previousLayout = statusBarLayout(viewportWidth, previousSampleCount);
  const removedSampleCount = Math.max(0, previousSampleCount + enteringSampleIDs.size - item.samples.length);
  const shiftOffset = removedSampleCount * (layout.barWidth + layout.gap) + Math.max(0, layout.shift - previousLayout.shift);
  const isShifting = !ranged && enteringSampleIDs.size === 1 && shiftOffset > 0;
  const latestSampleID = item.samples.at(-1)?.record_id || "empty";

  useEffect(() => {
    knownSampleIDsRef.current = new Set(item.samples.map((sample) => sample.record_id));
  }, [item.samples]);

  useLayoutEffect(() => {
    const viewport = viewportRef.current;
    if (!viewport) return undefined;
    const updateWidth = () => setViewportWidth((current) => current === viewport.clientWidth ? current : viewport.clientWidth);
    updateWidth();
    if (typeof ResizeObserver === "undefined") {
      window.addEventListener("resize", updateWidth);
      return () => window.removeEventListener("resize", updateWidth);
    }
    const observer = new ResizeObserver(updateWidth);
    observer.observe(viewport);
    return () => observer.disconnect();
  }, []);

  const followLatest = useRef(true);
  useLayoutEffect(() => {
    const viewport = viewportRef.current;
    if (ranged && viewport && followLatest.current) viewport.scrollLeft = viewport.scrollWidth;
  }, [ranged, latestSampleID, viewportWidth, item.samples.length]);

  const hideSummary = () => setActiveSample(null);
  return <div className="status-bars-panel" onPointerLeave={hideSummary}>
    {activeSample && <div className="status-bar-summary">
      <span className={`status-bar-summary-dot ${sampleColorClass(activeSample)}`} />
      <strong title={activeSample.display}>{activeSample.display || "未知"}</strong>
      <span>{activeSample.label || levelLabels[activeSample.level] || "未知"} · {formatChartDate(activeSample.started_at)}</span>
    </div>}
    <div className={`status-bars-viewport${ranged ? " is-ranged" : ""}`} ref={viewportRef} onScroll={(event) => {
      const viewport = event.currentTarget;
      followLatest.current = viewport.scrollWidth - viewport.clientWidth - viewport.scrollLeft < 2;
      hideSummary();
    }}>
      <div key={ranged ? "history" : `bars-${latestSampleID}`} className={`status-bars${isShifting ? " is-shifting" : ""}`} style={{ "--status-bar-width": `${layout.barWidth}px`, "--status-bar-gap": `${layout.gap}px`, "--status-bars-shift": `${layout.shift}px`, "--status-bars-enter-offset": `${shiftOffset}px` }}>
        {displaySamples.length ? displaySamples.map((sample, index) => <span className={`status-bar-slot${barProximityClass(index, activeSampleIndex)}${enteringSampleIDs.has(sample.record_id) ? " is-entering" : ""}`} key={sample.record_id} onPointerEnter={() => setActiveSample(sample)} onFocus={() => setActiveSample(sample)} onBlur={hideSummary}>
          {readOnly ? <span role="img" className={`status-bar ${sampleColorClass(sample)}`} style={{ height: `${sample.height}%` }} title={`${formatChartDate(sample.started_at)} · ${sample.display} · ${sample.label || levelLabels[sample.level]}`} aria-label={`${formatChartDate(sample.started_at)}，${sample.display}，${sample.label || levelLabels[sample.level]}`} /> : <button type="button" className={`status-bar ${sampleColorClass(sample)}`} style={{ height: `${sample.height}%` }} title={`${formatChartDate(sample.started_at)} · ${sample.display} · ${sample.label || levelLabels[sample.level]}`} aria-label={`${formatChartDate(sample.started_at)}，${sample.display}，${sample.label || levelLabels[sample.level]}`} onClick={() => onOpenExecution?.(monitorID, sample.record_id)} />}
        </span>) : <span className="status-no-samples">暂无执行数据</span>}
      </div>
    </div>
  </div>;
}

function barProximityClass(index, activeIndex) {
  if (activeIndex < 0) return "";
  const distance = Math.abs(index - activeIndex);
  if (distance === 0) return " is-active";
  return distance <= 3 ? ` is-near-${distance}` : "";
}

function statusBarLayout(viewportWidth, sampleCount) {
  const barWidth = STATUS_BAR_WIDTH;
  const gap = STATUS_BAR_GAP;
  const contentWidth = sampleCount > 0 ? sampleCount * barWidth + Math.max(0, sampleCount - 1) * gap + 4 : 0;
  return { barWidth, gap, shift: viewportWidth ? Math.max(0, contentWidth - viewportWidth) : 0 };
}

function scaleVisibleNumericSamples(samples, viewportWidth, layout) {
  if (!samples.length || !viewportWidth) return samples;
  const slotWidth = layout.barWidth + layout.gap;
  const visibleCount = Math.max(1, Math.ceil((viewportWidth - 4 + layout.gap) / slotWidth));
  const visibleStart = Math.max(0, samples.length - visibleCount);
  const visibleValues = samples.slice(visibleStart).filter((sample) => typeof sample.numeric === "number" && Number.isFinite(sample.numeric)).map((sample) => sample.numeric);
  if (!visibleValues.length) return samples;
  const minimum = Math.min(...visibleValues);
  const maximum = Math.max(...visibleValues);
  if (minimum === maximum) return samples.map((sample) => typeof sample.numeric === "number" ? { ...sample, height: 100 } : sample);

  let lower = minimum;
  let upper = maximum;
  if (minimum >= 0) {
    lower = 0;
    upper = maximum * STATUS_BAR_HEADROOM;
  } else {
    upper = maximum + (maximum - minimum) * (STATUS_BAR_HEADROOM - 1);
  }
  const range = upper - lower;
  return samples.map((sample) => {
    if (typeof sample.numeric !== "number" || !Number.isFinite(sample.numeric)) return sample;
    const ratio = Math.max(0, Math.min(1, (sample.numeric - lower) / range));
    return { ...sample, height: STATUS_BAR_MIN_HEIGHT + ratio * (100 - STATUS_BAR_MIN_HEIGHT) };
  });
}

function toneForLevel(level) {
  return level === "success" ? "success" : level === "warning" ? "warning" : level === "failure" ? "danger" : "muted";
}

function sampleColorClass(sample) {
  return sample?.color ? `color-${sample.color}` : `level-${sample?.level || "unknown"}`;
}

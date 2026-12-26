import React, { useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import { Activity, ChevronDown, Copy, Edit3, Plus, RadioTower, Share2, Trash2, ArrowUp, ArrowDown, GripVertical, Layers3, Info, MoveHorizontal } from "lucide-react";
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
import { moveCard, resizedGridWidth, startCardDrag, startGroupDrag } from "../features/statusboard/statusBoardLayout";
import { overlayLimit, resolveOverlay } from "../features/statusboard/overlayData";
import { OverlayChart, StatusBoardOverlay } from "../features/statusboard/StatusBoardOverlay";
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
  const [layoutSaving, setLayoutSaving] = useState(false);
  const saveLayout = async (path, method, payload) => {
    if (layoutSaving) return false;
    setLayoutSaving(true);
    try {
      await api(`/api/v1/status-board/${path}`, { method, body: JSON.stringify(payload) });
      await load({ quiet: true });
      return true;
    } catch (layoutError) {
      notify?.(layoutError.message, "error");
      return false;
    } finally {
      setLayoutSaving(false);
    }
  };
  const moveItem = (group, from, to) => saveLayout("order", "PUT", {
    monitor_id: group.monitor.id, item_ids: moveCard(group.items, from, to).map((item) => item.id),
  });
  const moveGroup = (from, to) => saveLayout("groups/order", "PUT", {
    monitor_ids: moveCard(snapshot.groups, from, to).map((group) => group.monitor.id),
  });
  const resizeItem = (item, width) => saveLayout(`items/${item.id}`, "PATCH", { grid_width: width });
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
    <StatusBoardOverlay snapshot={snapshot} range={range} onRangeChange={setRange} onOpenExecution={onOpenExecution} onCreate={setEditing} loading={loading} error={error}>
      {({ selection, candidates }) => loading ? <div className="records-empty">正在加载状态看板...</div> : error ? <div className="records-empty field-error">{error}</div> : !snapshot.groups.length ? <Card className="section-card"><EmptyState icon={RadioTower} title="暂无看板项" description="添加一个监控结果或条件状态。" action={<Button onClick={() => setEditing(null)} disabled={!monitors.length}><Plus size={15} />添加看板项</Button>} /></Card> : <StatusBoardSnapshotView key={statusBoardQuery(range)} snapshot={snapshot} selection={selection} candidates={candidates} onEdit={setEditing} onDuplicate={(item) => setEditing(duplicateStatusBoardDraft(item))} onDelete={setDeleteTarget} onMove={moveItem} onMoveGroup={moveGroup} layoutSaving={layoutSaving} onResize={resizeItem} onOpenExecution={onOpenExecution} />}
    </StatusBoardOverlay>
    {editing !== undefined && <StatusBoardDialog snapshot={snapshot} item={editing || null} monitors={monitors} channels={channels} onClose={() => setEditing(undefined)} onSaved={saved} onError={reportError} />}
    <StatusBoardShareDialog open={shareDialogOpen} snapshot={snapshot} onOpenChange={setShareDialogOpen} notify={notify} />
    <DeleteConfirmDialog open={Boolean(deleteTarget)} onOpenChange={(open) => !open && !deleting && setDeleteTarget(null)} title="删除看板项" description={deleteTarget ? `将删除“${deleteTarget.name}”的看板配置和趋势状态，现有执行记录不会被删除。` : ""} busy={deleting} onConfirm={confirmDelete} />
  </div>;
}

export function StatusBoardSnapshotView({ snapshot, selection, candidates, readOnly = false, onEdit, onDuplicate, onDelete, onMove, onMoveGroup, layoutSaving, onResize, onOpenExecution }) {
  const groups = snapshot.groups || [];
  const cancelDrag = useRef(null);
  const layoutKey = JSON.stringify(groups.map(({ monitor, items }) => [monitor.id, items.map(({ id, grid_width }) => [id, grid_width])]));
  // New samples can arrive mid-drag. Cancel only when the layout or editing mode changes.
  useEffect(() => () => cancelDrag.current?.(), [layoutKey, readOnly, !!selection, layoutSaving]);
  const sortable = groups.length > 1 && onMoveGroup && !selection && !readOnly;
  const startGroupOrder = (event, index) => {
    if (!event.isPrimary || event.button !== 0 || cancelDrag.current || layoutSaving) return;
    cancelDrag.current = startGroupDrag(event, target => onMoveGroup(index, target), () => { cancelDrag.current = null; });
  };
  const groupKey = (event, index) => {
    if (!["ArrowUp", "ArrowDown"].includes(event.key)) return;
    event.preventDefault();
    const target = index + (event.key === "ArrowUp" ? -1 : 1);
    if (!event.repeat && !cancelDrag.current && !layoutSaving && target >= 0 && target < groups.length) onMoveGroup(index, target);
  };
  return <TooltipProvider delayDuration={220}><div className="status-board-groups" aria-busy={layoutSaving}>
    {groups.map((group, index) => <StatusBoardGroup key={group.monitor.id} group={group} selection={selection} candidates={candidates}
      window={snapshot.window} readOnly={readOnly} onEdit={onEdit} onDuplicate={onDuplicate} onDelete={onDelete} onMove={onMove}
      cancelDrag={cancelDrag} layoutSaving={layoutSaving} onResize={onResize} onOpenExecution={onOpenExecution}
      groupHandle={sortable && <button type="button" className="status-drag-handle status-group-drag" disabled={layoutSaving}
        title="上下拖拽调整分组顺序" aria-label={`调整分组「${group.monitor.name}」顺序，可拖拽或使用上下方向键`}
        onPointerDown={event => startGroupOrder(event, index)} onKeyDown={event => groupKey(event, index)}><GripVertical size={16} /></button>} />)}
  </div></TooltipProvider>;
}

function StatusBoardGroup({ group, groupHandle, cancelDrag, selection, candidates, window, readOnly, onEdit, onDuplicate, onDelete, onMove, layoutSaving, onResize, onOpenExecution }) {
  const [expanded, setExpanded] = useState(true);
  const contentID = useId();
  useEffect(() => () => cancelDrag.current?.(), [cancelDrag, expanded]);

  const startDrag = (event, index, resize) => {
    if (!event.isPrimary || event.button !== 0 || cancelDrag.current || layoutSaving || selection || readOnly) return;
    cancelDrag.current = startCardDrag(event, resize,
      (target) => resize ? onResize(group.items[index], target) : onMove(group, index, target),
      () => { cancelDrag.current = null; });
  };
  return <section className="status-board-group" data-group-id={group.monitor.id} data-state={expanded ? "open" : "closed"}>
    <header className="status-group-header">
      <div className="status-group-identity">{groupHandle || <span className="status-group-icon"><Activity size={15} /></span>}<span><strong>{group.monitor.name}</strong><small>{group.monitor.module_type} · {group.items.length} 个看板项</small></span></div>
      <div className="status-group-controls"><Badge tone={group.monitor.enabled ? "success" : "muted"}>{group.monitor.enabled ? "监控中" : "已停用"}</Badge><IconButton className="status-group-trigger" size="sm" title={expanded ? "收起分组" : "展开分组"} aria-label={`${expanded ? "收起" : "展开"}${group.monitor.name}`} aria-controls={contentID} aria-expanded={expanded} onClick={() => setExpanded((current) => !current)}><ChevronDown className="status-group-chevron" size={16} /></IconButton></div>
    </header>
    <div id={contentID} className="status-group-content" aria-hidden={!expanded} inert={expanded ? undefined : ""}>
      <div className="status-group-content-inner">
        <div className="status-item-list" aria-busy={layoutSaving}>
          {group.items.map((item, index) => <StatusItemRow key={item.id} item={item} monitor={group.monitor}
            selection={selection} candidates={candidates} window={window} readOnly={readOnly}
            layoutSaving={layoutSaving} onResize={onResize}
            onOrderStart={group.items.length > 1 ? (event) => startDrag(event, index, false) : null}
            onResizeStart={(event) => startDrag(event, index, true)}
            onEdit={() => onEdit?.(item)} onDuplicate={() => onDuplicate?.(item)} onDelete={() => onDelete?.(item)}
            onMoveUp={index > 0 ? () => onMove?.(group, index, index - 1) : null}
            onMoveDown={index < group.items.length - 1 ? () => onMove?.(group, index, index + 1) : null}
            onOpenExecution={onOpenExecution} />)}
        </div>
      </div>
    </div>
  </section>;
}

function StatusItemRow({ item, selection, candidates, layoutSaving, onOrderStart, onResizeStart, onResize, monitor, window, readOnly, onEdit, onDuplicate, onDelete, onMoveUp, onMoveDown, onOpenExecution }) {
  const current = item.current;
  const chartType = item.visualization?.type || "status";
  const overlay = chartType === "overlay";
  const series = overlay ? resolveOverlay(item.visualization, candidates) : [];
  const selected = selection?.selected.has(item.id);
  const disabled = selection && (!selection.eligible.has(item.id) || (!selected && selection.selected.size >= overlayLimit));
  const stats = numericSummary(item.samples);
  const activeRules = item.active_trend_rules ?? Object.values(item.runtime_state?.rules || {}).filter((rule) => rule.active).length;
  const gridWidth = item.grid_width;
  const resizeKey = (event) => {
    if (event.repeat || !["ArrowLeft", "ArrowRight", "Home"].includes(event.key)) return;
    event.preventDefault();
    const next = event.key === "Home" ? 0 : resizedGridWidth(gridWidth || 6, event.key === "ArrowLeft" ? -1 : 1, 1);
    if (next !== gridWidth) onResize(item, next);
  };
  const widthStyle = gridWidth > 0 ? { "--status-item-span": Math.max(1, Math.min(12, gridWidth)) } : undefined;
  return <article data-card-id={item.id}
    onPointerMove={(event) => {
      if (event.pointerType !== "mouse") return;
      const bounds = event.currentTarget.getBoundingClientRect();
      event.currentTarget.dataset.resizeNear = bounds.right - event.clientX <= 52 ? "true" : "false";
    }}
    onPointerLeave={(event) => { delete event.currentTarget.dataset.resizeNear; }}
    data-select={selection ? (disabled ? "disabled" : selected ? "checked" : "available") : undefined}
    className={`status-item-row${chartType !== "status" ? " has-chart" : ""}${readOnly || selection ? " is-read-only" : ""}`} style={widthStyle}>
    {selection && <label className="status-card-select">
      <input type="checkbox" aria-label={`选择${monitor.name} · ${item.name}`} checked={selected} disabled={disabled} onChange={() => selection.toggle(item.id)} />
    </label>}
    <div className="status-item-identity">{overlay ? <Layers3 size={16} /> : <span className={`status-current-indicator ${sampleColorClass(current)}`} />}<span><span className="status-item-title"><strong>{item.name}</strong><Tooltip><TooltipTrigger asChild><button type="button" className="status-item-info" aria-label={`${item.name}说明`}><Info size={14} /></button></TooltipTrigger><TooltipContent className="status-item-tooltip"><strong>{item.name}</strong><span>数据来源 · {item.source_label || "未指定"}</span><span>呈现方式 · {chartTypeLabel(chartType)}</span>{overlay ? <span>可用指标 · {series.length}</span> : <span>展示数据 · {item.samples.length}{item.sampled ? ` / ${item.sample_count} 次执行（已抽样）` : ` / ${item.sample_count} 次执行`}</span>}{window && <span>查询范围 · {formatChartDate(window.from)} 至 {formatChartDate(window.to)}</span>}{stats && <span>数值范围 · 最小 {stats.min.toFixed(2)}，最大 {stats.max.toFixed(2)}，均值 {stats.average.toFixed(2)}</span>}{item.samples.some((sample) => sample.approximate) && <span>包含页面缩略换算值，相关数值为近似值</span>}{item.sampled && <span>按时间抽样可能遗漏峰值，缩小时间范围可查看细节</span>}{chartType !== "status" && !readOnly && <span>图表支持触控缩放和拖动，点击数据点查看执行记录</span>}</TooltipContent></Tooltip></span><span className="status-item-subline">{!item.enabled && <Badge tone="muted">已停用</Badge>}{activeRules > 0 && <Badge tone="warning">趋势告警 {activeRules}</Badge>}</span></span></div>
    {!overlay && <div className="status-item-current"><span>{window ? "范围末值" : "当前值"}</span><div><strong title={current?.display || "未知"}>{current?.display || "未知"}{current?.numeric != null && item.unit ? ` ${item.unit}` : ""}</strong><Badge tone={toneForLevel(current?.level)}>{current?.label || levelLabels[current?.level] || "未知"}</Badge></div></div>}
    {overlay ? <div className="status-history-panel"><OverlayChart series={series} value={item.visualization} window={window} readOnly={readOnly} onOpenExecution={onOpenExecution} /></div>
      : chartType === "status" ? <StatusBars ranged={Boolean(window)} item={item} monitorID={monitor.id} readOnly={readOnly || !!selection} onOpenExecution={onOpenExecution} /> : <StatusHistoryChart item={item} window={window} monitorID={monitor.id} readOnly={readOnly || !!selection} onOpenExecution={onOpenExecution} />}
    {!readOnly && !selection && <div className="status-item-actions">
      <button type="button" className="status-resize-handle" disabled={layoutSaving}
        title="拖拽调整宽度，双击恢复自动" aria-label={`调整${item.name}宽度，当前${gridWidth ? gridWidth + " 列" : "自动"}，左右键调整，Home 恢复自动`}
        onPointerDown={onResizeStart} onKeyDown={resizeKey}
        onDoubleClick={() => gridWidth > 0 && onResize(item, 0)}><MoveHorizontal size={14} /></button>
      {onOrderStart && <button type="button" className="status-drag-handle" title="拖拽排序" disabled={layoutSaving}
        aria-label={`拖拽调整${item.name}顺序`} onPointerDown={onOrderStart}
        onKeyDown={(event) => {
          if (event.key === "ArrowUp" || event.key === "ArrowDown") {
            event.preventDefault();
            if (!event.repeat) (event.key === "ArrowUp" ? onMoveUp : onMoveDown)?.();
          }
        }}><GripVertical size={15} /></button>}
      <IconButton size="sm" disabled={layoutSaving || !onMoveUp} title="上移" aria-label={`${item.name}上移`} onClick={onMoveUp}><ArrowUp size={13} /></IconButton><IconButton size="sm" disabled={layoutSaving || !onMoveDown} title="下移" aria-label={`${item.name}下移`} onClick={onMoveDown}><ArrowDown size={13} /></IconButton><ActionMenu label={`${item.name} 操作`} items={[{ label: "编辑", icon: Edit3, onSelect: onEdit }, { label: "复制", icon: Copy, onSelect: onDuplicate }, { label: "删除", icon: Trash2, destructive: true, onSelect: onDelete }]} /></div>}
  </article>;
}

function chartTypeLabel(type) {
  return { overlay: "叠加分析", status: "状态条", stat: "指标卡", line: "折线图", smooth: "平滑曲线", step: "阶梯折线", area: "面积图", bar: "数值柱状图", scatter: "散点图" }[type] || type;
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

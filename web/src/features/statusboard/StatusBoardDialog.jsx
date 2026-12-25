import React, { useEffect, useMemo, useState } from "react";
import { Bell, Check, Plus, Trash2 } from "lucide-react";
import { api } from "../../lib/api";
import { Button } from "../../components/ui/Button";
import { Checkbox } from "../../components/ui/Checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "../../components/ui/Dialog";
import { IconButton } from "../../components/ui/IconButton";
import { Input, Label } from "../../components/ui/Input";
import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectTrigger, SelectValue } from "../../components/ui/Select";
import { Switch } from "../../components/ui/Switch";
import { NumericThresholdEditor } from "./NumericThresholdEditor";
import { ValueColorRulesEditor } from "./ValueColorRulesEditor";

import { OverlaySettings } from "./StatusBoardOverlay";
import { overlayCandidates, overlayLimit, overlayPreferences, overlayUnits, resolveOverlay, toggleOverlay } from "./overlayData";
import { chartTypes } from "./chartData";

const valueTypes = { boolean: "布尔", number: "数值", text: "文本" };
const ruleTypes = { consecutive: "连续异常", count: "窗口异常次数", average: "窗口平均值", delta: "首尾变化", slope: "线性斜率" };
const operators = { gt: ">", gte: "≥", lt: "<", lte: "≤" };

const defaultSource = { kind: "condition_overall", value_type: "boolean" };
const defaultThresholds = [{ maximum: null, level: "success", label: "正常", color: "green" }];

function valueStyle(valueType) {
  if (valueType === "text") return { value_mappings: [{ value: "", match_type: "exact", level: "failure", label: "失败", color: "red" }], default_level: "success", default_label: "正常", default_color: "green" };
  if (valueType === "number") return { value_mappings: [], default_level: "success", default_label: "正常", default_color: "green" };
  return {};
}

export function StatusBoardDialog({ item, snapshot, monitors, channels, onClose, onSaved, onError }) {
  const isEditing = Boolean(item?.id);
  const isDuplicate = Boolean(item?.__duplicate);
  const [overlay, setOverlay] = useState(item?.visualization?.type === "overlay");
  const [settings, setSettings] = useState(() => overlayPreferences(item?.visualization));
  const candidates = useMemo(() => overlayCandidates(snapshot?.groups), [snapshot?.groups]);
  const series = resolveOverlay(settings, candidates);
  const missing = series.length !== settings.series.length;
  const [name, setName] = useState(item?.name || "");
  const [monitorID, setMonitorID] = useState(item?.monitor_id || monitors[0]?.id || "");
  const [enabled, setEnabled] = useState(item?.enabled ?? true);
  const [source, setSource] = useState(item?.source || defaultSource);
  const [invert, setInvert] = useState(item?.invert || false);
  const [thresholds, setThresholds] = useState(item?.thresholds?.length ? item.thresholds : defaultThresholds);
  const [chartType, setChartType] = useState(item?.visualization?.type || "status");
  const [historyLimit, setHistoryLimit] = useState(item?.history_limit || 60);
  const [gridWidth, setGridWidth] = useState(item?.grid_width ?? 0);
  const [trendRules, setTrendRules] = useState(item?.trend_rules || []);
  const [channelIDs, setChannelIDs] = useState(item?.notification_channel_ids || []);
  const [sources, setSources] = useState({ conditions: [], results: [] });
  const [loadingSources, setLoadingSources] = useState(true);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!monitorID || overlay) return;
    let cancelled = false;
    setLoadingSources(true);
    api(`/api/v1/status-board/sources?monitor_id=${encodeURIComponent(monitorID)}`)
      .then((response) => { if (!cancelled) setSources(response || { conditions: [], results: [] }); })
      .catch((error) => { if (!cancelled) onError(error.message); })
      .finally(() => { if (!cancelled) setLoadingSources(false); });
    return () => { cancelled = true; };
  }, [monitorID, overlay, onError]);

  const selectedResult = useMemo(() => sources.results.find((candidate) => candidate.result_set === source.result_set && candidate.field === source.field), [source.field, source.result_set, sources.results]);
  const effectiveType = source.value_type || primitiveType(selectedResult?.type);
  const sourceSelection = source.result_set && source.field ? `${source.result_set}::${source.field}` : "";

  const changeMonitor = (value) => {
    setMonitorID(value);
    setSource(defaultSource);
    setChartType("status");
    setInvert(false);
    setThresholds(defaultThresholds);
    setTrendRules([]);
  };
  const changeSourceKind = (kind) => {
    setChartType("status");
    if (kind === "condition_overall") setSource(defaultSource);
    else if (kind === "condition_rule") setSource({ kind, rule_id: "", value_type: "boolean" });
    else setSource({ kind, result_set: "", field: "", path: "", value_type: "" });
    setInvert(false);
    setTrendRules([]);
  };
  const selectResult = (selection) => {
    const [result_set, field] = selection.split("::");
    const descriptor = sources.results.find((candidate) => candidate.result_set === result_set && candidate.field === field);
    const value_type = primitiveType(descriptor?.type);
    setSource({ kind: "result_field", result_set, field, path: "", value_type, ...valueStyle(value_type) });
    if (value_type !== "number") setChartType("status");
    setThresholds(value_type === "number" ? defaultThresholds : []);
    setInvert(false);
    setTrendRules([]);
  };
  const changeValueType = (value_type) => {
    setSource((current) => {
      const { value_mappings: _, default_level: __, default_label: ___, default_color: ____, ...base } = current;
      return { ...base, value_type, ...valueStyle(value_type) };
    });
    if (value_type !== "number") setChartType("status");
    setThresholds(value_type === "number" ? defaultThresholds : []);
    setTrendRules((current) => value_type === "number" ? current : current.filter((rule) => rule.type === "consecutive" || rule.type === "count"));
  };
  const addTrendRule = () => setTrendRules((current) => [...current, { id: crypto.randomUUID(), name: `趋势规则 ${current.length + 1}`, type: "consecutive", window: 3, minimum: 2, operator: "gt", threshold: 0, delta_mode: "absolute" }]);
  const updateTrendRule = (index, patch) => setTrendRules((current) => current.map((rule, itemIndex) => itemIndex === index ? { ...rule, ...patch } : rule));
  const removeTrendRule = (index) => setTrendRules((current) => current.filter((_, itemIndex) => itemIndex !== index));

  const submit = async (event) => {
    event.preventDefault();
    if (!monitorID || (overlay ? series.length < 2 || missing : loadingSources)) return;
    setSaving(true);
    try {
      const payload = overlay ? {
        name, monitor_id: monitorID, enabled, source: { kind: "overlay" }, grid_width: Number(gridWidth),
        visualization: { type: "overlay", series: settings.series, normalized: settings.normalized || overlayUnits(series).length > 2 },
      } : { name, monitor_id: monitorID, enabled, source, invert, thresholds: effectiveType === "number" ? thresholds : [], history_limit: Number(historyLimit), grid_width: Number(gridWidth), visualization: { type: chartType }, trend_rules: trendRules, notification_channel_ids: channelIDs };
      await api(isEditing ? `/api/v1/status-board/items/${item.id}` : "/api/v1/status-board/items", { method: isEditing ? "PATCH" : "POST", body: JSON.stringify(payload) });
      onSaved();
    } catch (error) {
      onError(error.message);
    } finally {
      setSaving(false);
    }
  };

  const widthControl = <label className="field status-history-field"><Label>网格宽度</Label><Select value={String(gridWidth)} onValueChange={(value) => setGridWidth(Number(value))}><SelectTrigger><SelectValue /></SelectTrigger><SelectContent><SelectItem value="0">自动 · 由网格布局决定</SelectItem>{Array.from({ length: 12 }, (_, index) => index + 1).map((width) => <SelectItem key={width} value={String(width)}>{width} / 12 列</SelectItem>)}</SelectContent></Select></label>;

  return <Dialog open onOpenChange={(open) => !open && onClose()}><DialogContent className="modal-wide status-board-dialog"><DialogHeader><div><span className="eyebrow">{isDuplicate ? "DUPLICATE BOARD ITEM" : "STATUS BOARD ITEM"}</span><DialogTitle>{isEditing ? "编辑看板项" : isDuplicate ? "复制看板项" : "添加看板项"}</DialogTitle><DialogDescription>{isDuplicate ? "基于现有配置创建新的看板项，可在保存前调整差异。" : "选择状态或数值来源，配置图表并按时间范围观察变化。"}</DialogDescription></div></DialogHeader><form onSubmit={submit}><div className="modal-body">
    {!item && <div className="status-card-types" role="group" aria-label="卡片类型">
      <Button type="button" size="sm" variant={overlay ? "outline" : "default"} aria-pressed={!overlay} onClick={() => setOverlay(false)}>普通卡片</Button>
      <Button type="button" size="sm" variant={overlay ? "default" : "outline"} aria-pressed={overlay} onClick={() => setOverlay(true)}>叠加卡片</Button>
    </div>}
    <div className="form-grid"><label className="field"><Label>名称</Label><Input required value={name} onChange={(event) => setName(event.target.value)} placeholder="例如：API 响应耗时" /></label><label className="field"><Label>{overlay ? "所属监控分组" : "监控项"}</Label><Select value={monitorID} onValueChange={changeMonitor} disabled={isEditing}><SelectTrigger><SelectValue placeholder="选择监控项" /></SelectTrigger><SelectContent className="status-board-select-content">{monitors.map((monitor) => <SelectItem key={monitor.id} value={monitor.id}>{monitor.name}</SelectItem>)}</SelectContent></Select></label></div>
    {overlay ? <div className="form-section">
      <div className="form-section-title"><div><h3>叠加指标 · {series.length} / {overlayLimit}</h3><p>跨分组选择 2 至 6 张数值卡片，沿用各自的采样和通知设置。</p></div>
        <label className="status-dialog-enabled"><Switch checked={enabled} onCheckedChange={setEnabled} /><span>{enabled ? "已启用" : "已停用"}</span></label>
      </div>
      {missing && <div role="status" className="status-overlay-warning">部分来源已删除或类型已变更。<Button type="button" size="sm" variant="outline" onClick={() => setSettings({ ...settings, series: series.map(({ id, type }) => ({ id, type })) })}>移除失效来源</Button></div>}
      {candidates.length < 2 && <p className="status-overlay-hint">请先添加至少两张数值卡片。</p>}
      <div className="status-overlay-picker">{candidates.map(({ id, group, item: sourceItem }) => {
        const checked = settings.series.some((entry) => entry.id === id);
        return <label key={id} className="check-card">
          <Checkbox checked={checked} disabled={!checked && settings.series.length >= overlayLimit} onCheckedChange={() => setSettings(toggleOverlay(settings, id))} />
          <span><strong>{sourceItem.name}</strong><small>{group}{sourceItem.unit && ` · ${sourceItem.unit}`}</small></span>
        </label>;
      })}</div>
      {widthControl}
      <OverlaySettings series={series} value={settings} onChange={setSettings} />
    </div> : <>
    <div className="form-section"><div className="form-section-title"><div><h3>显示来源</h3><p>条件按布尔状态展示，结果字段按声明或选定类型展示。</p></div><label className="status-dialog-enabled"><Switch checked={enabled} onCheckedChange={setEnabled} /><span>{enabled ? "已启用" : "已停用"}</span></label></div><div className="status-source-grid"><label className="field"><Label>来源类型</Label><Select value={source.kind} onValueChange={changeSourceKind}><SelectTrigger><SelectValue /></SelectTrigger><SelectContent className="status-board-select-content"><SelectItem value="condition_overall">整体条件</SelectItem><SelectItem value="condition_rule">单条条件规则</SelectItem><SelectItem value="result_field">结果集字段</SelectItem></SelectContent></Select></label>
      {source.kind === "condition_rule" && <label className="field"><Label>条件规则</Label><Select value={source.rule_id || ""} onValueChange={(rule_id) => setSource((current) => ({ ...current, rule_id }))} disabled={loadingSources}><SelectTrigger><SelectValue placeholder="选择条件规则" /></SelectTrigger><SelectContent className="status-board-select-content">{sources.conditions.filter((condition) => condition.id).map((condition) => <SelectItem key={condition.id} value={condition.id}>{condition.label}</SelectItem>)}</SelectContent></Select></label>}
      {source.kind === "result_field" && <><label className="field"><Label>结果字段</Label><Select value={sourceSelection} onValueChange={selectResult} disabled={loadingSources}><SelectTrigger><SelectValue placeholder="选择结果字段" /></SelectTrigger><SelectContent className="status-board-select-content">{groupResults(sources.results).map((group) => <SelectGroup key={group.key}><SelectLabel className="status-board-select-label">{group.label}</SelectLabel>{group.items.map((result) => <SelectItem key={`${result.result_set}::${result.field}`} value={`${result.result_set}::${result.field}`}>{result.label}{result.unit ? ` (${result.unit})` : ""}</SelectItem>)}</SelectGroup>)}</SelectContent></Select></label>{selectedResult?.path && <label className="field"><Label>JSON 路径</Label><Input required value={source.path || ""} onChange={(event) => setSource((current) => ({ ...current, path: event.target.value }))} placeholder="例如 data.latency" /></label>}{(!primitiveType(selectedResult?.type) || selectedResult?.path) && <label className="field"><Label>显示类型</Label><Select value={source.value_type || "auto"} onValueChange={(value) => changeValueType(value === "auto" ? "" : value)}><SelectTrigger><SelectValue /></SelectTrigger><SelectContent className="status-board-select-content"><SelectItem value="auto">自动识别</SelectItem>{Object.entries(valueTypes).map(([value, label]) => <SelectItem key={value} value={value}>{label}</SelectItem>)}</SelectContent></Select></label>}</>}
    </div>{effectiveType === "boolean" && <label className="status-invert-row"><Switch checked={invert} onCheckedChange={setInvert} /><span><strong>反转成功与失败</strong><small>启用后，条件满足或布尔值为 true 时显示为失败。</small></span></label>}</div>
    <div className="form-section"><div className="form-section-title"><div><h3>数据呈现</h3><p>数值支持时间序列图表，状态和文本可使用状态条或指标卡。</p></div></div><div className="form-grid"><label className="field"><Label>图表类型</Label><Select value={chartType} onValueChange={setChartType}><SelectTrigger><SelectValue /></SelectTrigger><SelectContent>{Object.entries(chartTypes).filter(([type]) => effectiveType === "number" || type === "status" || type === "stat").map(([type, label]) => <SelectItem key={type} value={type}>{label}</SelectItem>)}</SelectContent></Select></label><label className="field status-history-field"><Label>最近执行模式的展示次数</Label><Input type="number" min="20" max="200" value={historyLimit} onChange={(event) => setHistoryLimit(event.target.value)} /></label>{widthControl}</div><p className="status-chart-note">时间范围可在看板顶部切换，时间模式每项最多展示 500 个实际采样点，密集数据按时间抽样。</p></div>
    {effectiveType === "number" && <div className="form-section"><div className="form-section-title"><div><h3>数值区间</h3><p>按递增上界匹配状态，最右侧分段同时覆盖超过可视上限的数值。</p></div></div><NumericThresholdEditor key={`${source.result_set || source.kind}:${source.field || ""}:${source.path || ""}`} thresholds={thresholds} onChange={setThresholds} /><ValueColorRulesEditor type="number" source={source} onChange={setSource} /></div>}
    {effectiveType === "text" && <div className="form-section"><div className="form-section-title"><div><h3>文本颜色</h3><p>可按精确文本或正则表达式指定状态，其余内容使用默认状态。</p></div></div><ValueColorRulesEditor type="text" source={source} onChange={setSource} /></div>}
    <div className="form-section"><div className="form-section-title"><div><h3>趋势通知</h3><p>规则进入异常和恢复正常时各发送一次。</p></div><IconButton className="section-add" size="sm" title="添加趋势规则" aria-label="添加趋势规则" onClick={addTrendRule}><Plus size={14} /></IconButton></div><div className="trend-rule-list">{trendRules.length ? trendRules.map((rule, index) => <TrendRuleRow key={rule.id} rule={rule} index={index} numeric={effectiveType === "number"} onChange={(patch) => updateTrendRule(index, patch)} onRemove={() => removeTrendRule(index)} />) : <div className="condition-empty">点击右上角 + 添加趋势规则</div>}</div></div>
    <div className="form-section"><div className="form-section-title"><div><h3>通知渠道</h3><p>仅用于该看板项的趋势触发和恢复。</p></div><Bell size={17} /></div><div className="channel-checks">{channels.map((channel) => <label key={channel.id} className="check-card"><Checkbox checked={channelIDs.includes(channel.id)} onCheckedChange={(checked) => setChannelIDs((current) => checked ? [...new Set([...current, channel.id])] : current.filter((id) => id !== channel.id))} /><span><strong>{channel.name}</strong><small>{channel.notifier_type.toUpperCase()}</small></span></label>)}</div></div>
    </>}
  </div><DialogFooter><Button type="button" variant="ghost" onClick={onClose}>取消</Button><Button type="submit" disabled={saving || !monitorID || (overlay ? series.length < 2 || missing : loadingSources)}>{saving ? "保存中..." : <><Check size={15} />{isDuplicate ? "创建副本" : "保存看板项"}</>}</Button></DialogFooter></form></DialogContent></Dialog>;
}

function TrendRuleRow({ rule, index, numeric, onChange, onRemove }) {
  const numericType = rule.type === "average" || rule.type === "delta" || rule.type === "slope";
  return <div className="trend-rule-row"><div className="trend-rule-heading"><span className="trend-rule-index">规则 {index + 1}</span><Input value={rule.name} onChange={(event) => onChange({ name: event.target.value })} aria-label={`趋势规则 ${index + 1} 名称`} /><IconButton className="repeat-row-remove" size="sm" title="删除趋势规则" aria-label={`删除趋势规则 ${index + 1}`} onClick={onRemove}><Trash2 size={14} /></IconButton></div><div className="trend-rule-fields"><label className="field"><Label>规则类型</Label><Select value={rule.type} onValueChange={(type) => onChange({ type })}><SelectTrigger><SelectValue /></SelectTrigger><SelectContent className="status-board-select-content">{Object.entries(ruleTypes).filter(([type]) => numeric || type === "consecutive" || type === "count").map(([value, label]) => <SelectItem key={value} value={value}>{label}</SelectItem>)}</SelectContent></Select></label><label className="field"><Label>窗口次数</Label><Input type="number" min={numericType ? 2 : 1} max="200" value={rule.window} onChange={(event) => onChange({ window: Number(event.target.value) })} /></label>{rule.type === "count" && <label className="field"><Label>至少异常</Label><Input type="number" min="1" max={rule.window} value={rule.minimum} onChange={(event) => onChange({ minimum: Number(event.target.value) })} /></label>}{numericType && <><label className="field"><Label>比较</Label><Select value={rule.operator} onValueChange={(operator) => onChange({ operator })}><SelectTrigger><SelectValue /></SelectTrigger><SelectContent className="status-board-select-content">{Object.entries(operators).map(([value, label]) => <SelectItem key={value} value={value}>{label}</SelectItem>)}</SelectContent></Select></label><label className="field"><Label>阈值</Label><Input type="number" step="any" value={rule.threshold} onChange={(event) => onChange({ threshold: Number(event.target.value) })} /></label></>}{rule.type === "delta" && <label className="field"><Label>变化方式</Label><Select value={rule.delta_mode} onValueChange={(delta_mode) => onChange({ delta_mode })}><SelectTrigger><SelectValue /></SelectTrigger><SelectContent className="status-board-select-content"><SelectItem value="absolute">绝对变化</SelectItem><SelectItem value="percent">百分比变化</SelectItem></SelectContent></Select></label>}</div></div>;
}

function primitiveType(type) {
  if (type === "boolean") return "boolean";
  if (type === "number" || type === "integer") return "number";
  if (type === "string" || type === "text") return "text";
  return "";
}

function groupResults(results) {
  const groups = new Map();
  for (const result of results || []) {
    if (!groups.has(result.result_set)) groups.set(result.result_set, { key: result.result_set, label: result.result_label, items: [] });
    groups.get(result.result_set).items.push(result);
  }
  return [...groups.values()];
}

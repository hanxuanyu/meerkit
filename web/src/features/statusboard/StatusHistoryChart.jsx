import React from "react";
import { Info } from "lucide-react";
import { useTheme } from "../../lib/theme";
import { chartOption, chartTypes, formatChartDate, numericSummary } from "./chartData";
import { TimeSeriesChart, useCompactChart } from "./TimeSeriesChart";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "../../components/ui/Tooltip";

const number = (value) => new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 2 }).format(value);

export function StatusHistoryChart({ item, window, readOnly, monitorID, onOpenExecution }) {
  const { resolvedTheme } = useTheme();
  const compact = useCompactChart();
  const type = item.visualization?.type || "status";
  const isStat = type === "stat";
  const summary = numericSummary(item.samples);

  return <TooltipProvider delayDuration={220}><div className={`status-history-panel${isStat ? " is-stat" : ""}`}>
    <div className="status-chart-meta"><Tooltip><TooltipTrigger asChild><button type="button" className="status-chart-info" aria-label={`${item.name}图表信息`}><Info size={14} /></button></TooltipTrigger><TooltipContent className="status-item-tooltip"><strong>{chartTypes[type]}</strong><span>展示 {item.samples.length} / {item.sample_count} 次执行{item.sampled ? "，已按时间抽样" : ""}</span><span>{window ? "所选时间范围" : "最近执行记录"}</span>{summary && <span>最小 {number(summary.min)} · 最大 {number(summary.max)} · 均值 {number(summary.average)}</span>}{item.samples.some((sample) => sample.approximate) && <span>包含页面缩略换算值，读数为近似值</span>}{item.sampled && <span>抽样可能遗漏短时峰值，可缩小时间范围查看细节</span>}</TooltipContent></Tooltip></div>
    {isStat ? <div className="status-stat-value"><strong>{item.current?.display || "暂无数据"}</strong>{item.current?.numeric != null && item.unit && <span>{item.unit}</span>}<small>{item.current ? formatChartDate(item.current.started_at) : "等待监控执行"}</small></div> : <TimeSeriesChart option={chartOption(item, window, resolvedTheme === "dark", compact)} label={`${item.name}的${chartTypes[type]}，${item.samples.length} 个采样点`} empty={!summary} onPointClick={(point) => { if (!readOnly && point?.sample?.record_id) onOpenExecution?.(monitorID, point.sample.record_id); }} />}
    {summary && <div className="status-chart-summary"><span>最小 <strong>{number(summary.min)}</strong></span><span>最大 <strong>{number(summary.max)}</strong></span>{type !== "line" && !compact && <span>均值 <strong>{number(summary.average)}</strong></span>}<span>首尾变化 <strong>{summary.delta > 0 ? "+" : ""}{number(summary.delta)}</strong></span></div>}
    {!readOnly && !isStat && <span className="sr-only">拖动时间轴或双指缩放，点击数据点查看执行记录。</span>}
  </div></TooltipProvider>;
}

import React, { useEffect, useRef, useState } from "react";
import { Info } from "lucide-react";
import { useTheme } from "../../lib/theme";
import { chartOption, chartTypes, numericSummary } from "./chartData";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "../../components/ui/Tooltip";

const number = (value) => new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 2 }).format(value);

export function StatusHistoryChart({ item, window, readOnly, monitorID, onOpenExecution }) {
  const container = useRef(null);
  const chart = useRef(null);
  const latest = useRef(null);
  const { resolvedTheme } = useTheme();
  const [error, setError] = useState("");
  const [ready, setReady] = useState(false);
  const [compact, setCompact] = useState(() => typeof globalThis.window !== "undefined" && globalThis.window.innerWidth <= 640);
  const type = item.visualization?.type || "status";
  const isStat = type === "stat";
  const summary = numericSummary(item.samples);
  latest.current = { item, window, dark: resolvedTheme === "dark", readOnly, monitorID, onOpenExecution };

  useEffect(() => {
    const update = () => setCompact(globalThis.window.innerWidth <= 640);
    update();
    globalThis.window.addEventListener("resize", update);
    return () => globalThis.window.removeEventListener("resize", update);
  }, []);

  useEffect(() => {
    if (isStat) return undefined;
    let disposed = false;
    let observer;
    let resize;
    setReady(false);
    setError("");
    import("./echarts").then(({ init }) => {
      if (disposed || !container.current) return;
      const instance = init(container.current);
      chart.current = instance;
      const current = latest.current;
      instance.setOption(chartOption(current.item, current.window, current.dark, compact), { notMerge: true });
      instance.on("click", (event) => {
        const props = latest.current;
        if (!props.readOnly && event.data?.sample?.record_id) props.onOpenExecution?.(props.monitorID, event.data.sample.record_id);
      });
      resize = () => instance.resize();
      if (typeof ResizeObserver !== "undefined") {
        observer = new ResizeObserver(resize);
        observer.observe(container.current);
      } else globalThis.window.addEventListener("resize", resize);
      setReady(true);
    }).catch(() => { if (!disposed) setError("图表加载失败，请刷新页面重试"); });
    return () => {
      disposed = true;
      observer?.disconnect();
      if (resize) globalThis.window.removeEventListener("resize", resize);
      chart.current?.dispose();
      chart.current = null;
    };
  }, [isStat, compact]);

  useEffect(() => {
    if (!chart.current) return;
    const option = chartOption(item, window, resolvedTheme === "dark", compact);
    const zoom = chart.current.getOption().dataZoom?.[0];
    if (zoom) option.dataZoom = option.dataZoom.map((entry) => ({ ...entry, start: zoom.start, end: zoom.end }));
    chart.current.setOption(option, { notMerge: true });
  }, [item, window, resolvedTheme, compact]);

  return <TooltipProvider delayDuration={220}><div className={`status-history-panel${isStat ? " is-stat" : ""}`}>
    <div className="status-chart-meta"><Tooltip><TooltipTrigger asChild><button type="button" className="status-chart-info" aria-label={`${item.name}图表信息`}><Info size={14} /></button></TooltipTrigger><TooltipContent className="status-item-tooltip"><strong>{chartTypes[type]}</strong><span>展示 {item.samples.length} / {item.sample_count} 次执行{item.sampled ? "，已按时间抽样" : ""}</span><span>{window ? "所选时间范围" : "最近执行记录"}</span>{summary && <span>最小 {number(summary.min)} · 最大 {number(summary.max)} · 均值 {number(summary.average)}</span>}{item.samples.some((sample) => sample.approximate) && <span>包含页面缩略换算值，读数为近似值</span>}{item.sampled && <span>抽样可能遗漏短时峰值，可缩小时间范围查看细节</span>}</TooltipContent></Tooltip></div>
    {isStat ? <div className="status-stat-value"><strong>{item.current?.display || "暂无数据"}</strong>{item.current?.numeric != null && item.unit && <span>{item.unit}</span>}<small>{item.current ? new Date(item.current.started_at).toLocaleString("zh-CN", { hour12: false }) : "等待监控执行"}</small></div> : <div className="status-chart-shell"><div ref={container} className="status-history-chart" role="img" aria-label={`${item.name}的${chartTypes[type]}，${item.samples.length} 个采样点`} />{(!ready || error || !summary) && <div className="status-chart-message">{error || (!ready ? "正在加载图表…" : "所选范围内暂无有效数值")}</div>}</div>}
    {summary && <div className="status-chart-summary"><span>最小 <strong>{number(summary.min)}</strong></span><span>最大 <strong>{number(summary.max)}</strong></span>{type !== "line" && !compact && <span>均值 <strong>{number(summary.average)}</strong></span>}<span>首尾变化 <strong>{summary.delta > 0 ? "+" : ""}{number(summary.delta)}</strong></span></div>}
    {!readOnly && !isStat && <span className="sr-only">拖动时间轴或双指缩放，点击数据点查看执行记录。</span>}
  </div></TooltipProvider>;
}

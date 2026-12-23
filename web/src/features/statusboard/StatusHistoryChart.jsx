import React, { useEffect, useRef, useState } from "react";
import { useTheme } from "../../lib/theme";
import { chartOption, chartTypes, numericSummary } from "./chartData";

const number = (value) => new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 2 }).format(value);

export function StatusHistoryChart({ item, window, readOnly, monitorID, onOpenExecution }) {
  const container = useRef(null);
  const chart = useRef(null);
  const latest = useRef(null);
  const { resolvedTheme } = useTheme();
  const [error, setError] = useState("");
  const [ready, setReady] = useState(false);
  const type = item.visualization?.type || "status";
  const isStat = type === "stat";
  const summary = numericSummary(item.samples);
  latest.current = { item, window, dark: resolvedTheme === "dark", readOnly, monitorID, onOpenExecution };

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
      instance.setOption(chartOption(current.item, current.window, current.dark), { notMerge: true });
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
  }, [isStat]);

  useEffect(() => {
    if (!chart.current) return;
    const option = chartOption(item, window, resolvedTheme === "dark");
    const zoom = chart.current.getOption().dataZoom?.[0];
    if (zoom) option.dataZoom = option.dataZoom.map((entry) => ({ ...entry, start: zoom.start, end: zoom.end }));
    chart.current.setOption(option, { notMerge: true });
  }, [item, window, resolvedTheme]);

  return <div className={`status-history-panel${isStat ? " is-stat" : ""}`}>
    <div className="status-chart-meta"><span>{chartTypes[type]} · {item.samples.length} 个展示点{item.sampled ? ` / ${item.sample_count} 次执行 · 已按时间抽样` : ""}</span><span>{window ? "所选时间范围" : "最近执行记录"}</span></div>
    {isStat ? <div className="status-stat-value"><strong>{item.current?.display || "暂无数据"}</strong>{item.current?.numeric != null && item.unit && <span>{item.unit}</span>}<small>{item.current ? new Date(item.current.started_at).toLocaleString("zh-CN", { hour12: false }) : "等待监控执行"}</small></div> : <div className="status-chart-shell"><div ref={container} className="status-history-chart" role="img" aria-label={`${item.name}的${chartTypes[type]}，${item.samples.length} 个采样点`} />{(!ready || error || !summary) && <div className="status-chart-message">{error || (!ready ? "正在加载图表…" : "所选范围内暂无有效数值")}</div>}</div>}
    {summary && <div className="status-chart-summary"><span>最小 <strong>{number(summary.min)}</strong></span><span>最大 <strong>{number(summary.max)}</strong></span>{type !== "line" && <span>均值 <strong>{number(summary.average)}</strong></span>}<span>首尾变化 <strong>{summary.delta > 0 ? "+" : ""}{number(summary.delta)}</strong></span></div>}
    {item.samples.some((sample) => sample.approximate) && <p className="status-chart-note">含页面缩略约数，换算值及变化量仅供参考。</p>}
    {item.sampled && <p className="status-chart-note">统计基于展示点，抽样可能遗漏峰值和短暂异常。缩小时间范围可查看更多细节。</p>}
    {!readOnly && !isStat && <p className="status-chart-note">滚轮缩放或拖动底部时间轴，点击数据点查看执行记录。</p>}
  </div>;
}

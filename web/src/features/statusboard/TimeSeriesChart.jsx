import React, { useEffect, useRef, useState } from "react";

export function useCompactChart() {
  const [compact, setCompact] = useState(() => typeof window !== "undefined" && window.innerWidth <= 640);
  useEffect(() => {
    const update = () => setCompact(window.innerWidth <= 640);
    update();
    window.addEventListener("resize", update);
    return () => window.removeEventListener("resize", update);
  }, []);
  return compact;
}

// Both single-metric and comparison charts share loading, cleanup, and zoom handling.
export function TimeSeriesChart({ option, label, empty = false, onPointClick, className = "" }) {
  const container = useRef(null);
  const chart = useRef(null);
  const latest = useRef({ option, onPointClick });
  latest.current = { option, onPointClick };
  const [ready, setReady] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    let disposed = false;
    let observer;
    let resize;
    import("./echarts").then(({ init }) => {
      if (disposed || !container.current) return;
      const instance = init(container.current);
      chart.current = instance;
      instance.setOption(latest.current.option, { notMerge: true });
      instance.on("click", (event) => latest.current.onPointClick?.(event.data));
      resize = () => instance.resize();
      if (typeof ResizeObserver !== "undefined") {
        observer = new ResizeObserver(resize);
        observer.observe(container.current);
      } else window.addEventListener("resize", resize);
      setReady(true);
    }).catch(() => { if (!disposed) setError("图表加载失败，请刷新页面重试"); });
    return () => {
      disposed = true;
      observer?.disconnect();
      if (resize) window.removeEventListener("resize", resize);
      chart.current?.dispose();
      chart.current = null;
    };
  }, []);

  useEffect(() => {
    if (!chart.current) return;
    const previous = chart.current.getOption();
    const zoom = previous.dataZoom?.[0];
    const next = { ...option };
    if (zoom) next.dataZoom = option.dataZoom.map((entry) => ({ ...entry, start: zoom.start, end: zoom.end }));
    if (next.legend && previous.legend?.[0]?.selected) next.legend = { ...next.legend, selected: previous.legend[0].selected };
    chart.current.setOption(next, { notMerge: true });
  }, [option]);

  return <div className={`status-chart-shell ${className}`}>
    <div ref={container} className="status-history-chart" role="img" aria-label={label} />
    {(!ready || error || empty) && <div className="status-chart-message" role="status">{error || (!ready ? "正在加载图表…" : "所选范围内暂无有效数值")}</div>}
  </div>;
}

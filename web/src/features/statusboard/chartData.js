export const chartTypes = { status: "状态条", line: "折线图", smooth: "平滑曲线", step: "阶梯折线", area: "面积图", bar: "数值柱状图", scatter: "散点图", stat: "指标卡" };
export const rangePresets = { recent: "最近执行", "1h": "最近 1 小时", "6h": "最近 6 小时", "12h": "最近 12 小时", "24h": "最近一天", "3d": "最近三天", "7d": "最近一周", "14d": "最近两周", "30d": "最近 30 天", "90d": "最近 90 天", custom: "自定义时间" };
export const sampleColors = { green: "#22a06b", lime: "#84a824", yellow: "#d4a017", amber: "#d99321", orange: "#e5702a", red: "#e05260", success: "#22a06b", warning: "#d99321", failure: "#e05260", unknown: "#94a3b8" };

export function formatChartDate(timestamp, { axis = false } = {}) {
  const date = new Date(timestamp);
  if (!Number.isFinite(date.getTime())) return "未知时间";
  const day = date.toLocaleDateString("zh-CN", { ...(axis ? {} : { year: "numeric" }), month: "2-digit", day: "2-digit", weekday: "short" });
  const time = date.toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit", ...(axis ? {} : { second: "2-digit" }), hour12: false });
  return `${day}${axis ? "\n" : " "}${time}`;
}

export function statusBoardQuery(range) {
  const query = new URLSearchParams({ range: range.preset || "recent" });
  if (range.preset === "custom") {
    query.set("from", new Date(range.from).toISOString());
    query.set("to", new Date(range.to).toISOString());
  }
  return `?${query}`;
}

export function numericPoints(samples = []) {
  return samples.filter((sample) => Number.isFinite(Date.parse(sample.started_at))).map((sample) => ({
    value: [Date.parse(sample.started_at), typeof sample.numeric === "number" && Number.isFinite(sample.numeric) ? sample.numeric : null],
    sample,
    itemStyle: { color: sampleColors[sample.color || sample.level] || sampleColors.unknown },
  })).sort((a, b) => a.value[0] - b.value[0]);
}

export function numericSummary(samples = []) {
  const values = samples.filter((sample) => typeof sample.numeric === "number" && Number.isFinite(sample.numeric)).map((sample) => sample.numeric);
  if (!values.length) return null;
  return { min: Math.min(...values), max: Math.max(...values), average: values.reduce((sum, value) => sum + value, 0) / values.length, delta: values.at(-1) - values[0], count: values.length };
}

// Rich-text tooltips keep page-derived labels out of HTML rendering.
export function chartOption(item, window, dark = false, compact = false) {
  const type = item.visualization?.type || "line";
  const color = dark ? "#a5b4fc" : "#6366f1";
  const muted = dark ? "#a1a1aa" : "#71717a";
  const border = dark ? "#34343c" : "#e8e8ed";
  const date = formatChartDate;
  return {
    animation: false,
    aria: { enabled: true, description: `${item.name}的历史数值图表` },
    grid: { left: compact ? 42 : 62, right: compact ? 10 : 24, top: compact ? 12 : 22, bottom: compact ? 64 : 72 },
    tooltip: {
      trigger: "item", renderMode: "richText", confine: true,
      formatter: (params) => {
        const sample = params.data?.sample;
        return sample ? `${date(sample.started_at)}\n${item.name}  ${sample.display || "未知"}${item.unit ? ` ${item.unit}` : ""}\n${sample.label || "未知"}${sample.approximate ? " · 页面缩略约数" : ""}` : "";
      },
    },
    xAxis: { type: "time", min: window ? Date.parse(window.from) : undefined, max: window ? Date.parse(window.to) : undefined, splitNumber: compact ? 3 : 5, axisLabel: { color: muted, hideOverlap: true, fontSize: compact ? 9 : 11, margin: compact ? 8 : 12, formatter: (value) => formatChartDate(value, { axis: true }) }, axisLine: { lineStyle: { color: border } }, splitLine: { show: false } },
    yAxis: { type: "value", scale: type !== "bar" && type !== "area", name: compact ? "" : item.unit || "", nameTextStyle: { color: muted }, axisLabel: { color: muted, fontSize: compact ? 9 : 11, formatter: compact ? (value) => new Intl.NumberFormat("zh-CN", { notation: "compact", maximumFractionDigits: 1 }).format(value) : undefined }, splitLine: { lineStyle: { color: border, type: "dashed" } } },
    dataZoom: [{ type: "inside", filterMode: "none", zoomOnMouseWheel: !compact, moveOnMouseMove: !compact, moveOnMouseWheel: false, preventDefaultMouseMove: false }, { type: "slider", height: compact ? 20 : 16, bottom: 2, borderColor: border, textStyle: { color: muted }, showDetail: false, brushSelect: false }],
    series: [{
      name: item.name, type: type === "scatter" ? "scatter" : type === "bar" ? "bar" : "line",
      data: numericPoints(item.samples), connectNulls: false,
      showSymbol: !compact || type === "scatter", symbolSize: type === "scatter" ? (compact ? 6 : 7) : compact ? 3 : 5,
      lineStyle: { width: compact ? 2.5 : 2, color }, itemStyle: { color },
      ...(type === "smooth" ? { smooth: 0.35, smoothMonotone: "x" } : {}),
      ...(type === "step" ? { step: "middle" } : {}),
      ...(type === "bar" ? { barMaxWidth: 22 } : {}),
      ...(type === "area" ? { areaStyle: { color, opacity: 0.12 } } : {}),
      emphasis: { focus: "series", scale: 1.5 },
    }],
  };
}

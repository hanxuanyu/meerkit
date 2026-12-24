import { chartOption, formatChartDate, numericPoints } from "./chartData.js";

export const overlayTypes = { line: "折线", bar: "柱状", area: "面积" };
export const overlayColors = ["#6366f1", "#0891b2", "#ea7c34", "#22a06b", "#d9468f", "#8b5cf6"];
export const overlayLimit = 6;

export function overlayPreferences(value) {
  const seen = new Set();
  const series = (Array.isArray(value?.series) ? value.series : []).filter((entry) => {
    if (!entry || typeof entry.id !== "string" || !entry.id || seen.has(entry.id) || !Object.hasOwn(overlayTypes, entry.type)) return false;
    seen.add(entry.id);
    return true;
  }).slice(0, overlayLimit).map(({ id, type }) => ({ id, type }));
  return { series, normalized: value?.normalized === true };
}

export function overlayCandidates(groups = []) {
  return groups.flatMap((group) => (group.items || []).filter((item) => {
    const valueType = item.source?.value_type || item.value_type;
    if (valueType) return valueType === "number";
    // Public snapshots omit source configuration. Infer only from visible data
    // or the numeric chart type without making additional authenticated queries.
    return ["line", "smooth", "step", "area", "bar", "scatter"].includes(item.visualization?.type) || (item.samples || []).some((sample) => typeof sample.numeric === "number" && Number.isFinite(sample.numeric));
  }).map((item) => ({ id: item.id, item, monitorID: group.monitor.id, group: group.monitor.name })));
}

export function overlayUnits(series) {
  return [...new Set(series.map((entry) => entry.item.unit || ""))];
}

// Each series keeps its own actual timestamps. No interpolation or forward fill
// is performed across monitors with different collection schedules.
export function overlayOption(series, windowRange, dark = false, compact = false, normalized = false) {
  const units = overlayUnits(series);
  if (!normalized && units.length > 2) return null;
  const base = chartOption({ name: "叠加分析", visualization: { type: "line" }, samples: [] }, windowRange, dark, compact);
  const muted = dark ? "#a1a1aa" : "#71717a";
  const border = dark ? "#34343c" : "#e8e8ed";
  const axis = (name, index) => ({
    type: "value", name, position: index === 0 ? "left" : "right", scale: false,
    axisLabel: { color: muted, fontSize: compact ? 9 : 11, formatter: (value) => new Intl.NumberFormat("zh-CN", { notation: "compact", maximumFractionDigits: 1 }).format(value) },
    nameTextStyle: { color: muted, fontSize: 11 },
    splitLine: { show: index === 0, lineStyle: { color: border, type: "dashed" } },
  });
  const labels = series.map((entry, index) => `${index + 1}. ${entry.group} · ${entry.item.name}`);
  const seriesOptions = series.map((entry, index) => {
    const color = overlayColors[index];
    const points = numericPoints(entry.item.samples);
    const values = points.map((point) => point.value[1]).filter((value) => value != null);
    const min = values.length ? Math.min(...values) : 0;
    const max = values.length ? Math.max(...values) : 0;
    return {
      id: entry.id, name: labels[index], type: entry.type === "bar" ? "bar" : "line",
      yAxisIndex: normalized ? 0 : units.indexOf(entry.item.unit || ""),
      data: points.map((point) => {
        const value = point.value[1];
        return { value: [point.value[0], normalized && value != null ? (max === min ? 50 : ((value - min) / (max - min)) * 100) : value], sample: point.sample, monitorID: entry.monitorID };
      }),
      connectNulls: false, showSymbol: !compact, symbolSize: 5,
      lineStyle: { color, width: 2 }, itemStyle: { color },
      ...(entry.type === "area" ? { areaStyle: { color, opacity: 0.12 } } : {}),
      ...(entry.type === "bar" ? { barMaxWidth: compact ? 12 : 22 } : {}),
      emphasis: { focus: "series" },
    };
  });
  return {
    ...base,
    aria: { enabled: true, description: `叠加分析，${series.length} 个指标，${normalized ? "各指标范围归一化为 0 至 100，恒定值为 50" : "按单位划分纵轴"}` },
    legend: { type: "scroll", top: 2, textStyle: { color: muted, fontSize: 11 }, pageTextStyle: { color: muted }, data: labels },
    grid: { ...base.grid, top: 60, right: units.length === 2 && !normalized ? (compact ? 46 : 68) : 20 },
    yAxis: normalized ? [{ ...axis("范围归一化 · %", 0), min: 0, max: 100 }] : units.map((unit, index) => axis(`${index === 0 ? "左轴" : "右轴"} · ${unit || "无单位"}`, index)),
    tooltip: {
      trigger: "axis", renderMode: "richText", confine: true, axisPointer: { type: "line", snap: false },
      formatter: (params) => (Array.isArray(params) ? params : [params]).filter((point) => point.data?.sample).map((point) => {
        const entry = series.find((candidate) => candidate.id === point.seriesId) || series[point.seriesIndex];
        if (!entry) return "";
        const sample = point.data.sample;
        const raw = sample.display || (sample.numeric == null ? "未知" : String(sample.numeric));
        const relative = normalized && point.value[1] != null ? ` · 归一化 ${point.value[1].toFixed(1)}%` : "";
        return `${entry.group} · ${entry.item.name}\n${formatChartDate(sample.started_at)}\n${raw}${entry.item.unit ? ` ${entry.item.unit}` : ""}${sample.approximate ? " · 近似值" : ""}${relative}`;
      }).join("\n\n"),
    },
    series: seriesOptions,
  };
}

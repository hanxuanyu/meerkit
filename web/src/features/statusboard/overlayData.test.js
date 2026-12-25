import assert from "node:assert/strict";
import test from "node:test";
import * as echarts from "echarts/core";
import { SVGRenderer } from "echarts/renderers";
import "./echarts.js";
import { toggleOverlay, resolveOverlay, overlayAxisLayout, overlayCandidates, overlayOption, overlayPreferences, overlayUnits } from "./overlayData.js";
import { formatChartDate } from "./chartData.js";

const at = (hour) => new Date(2026, 11, 20, hour).toISOString();
const samples = [
  { record_id: "a", started_at: at(0), numeric: 0, display: "0" },
  { record_id: "b", started_at: at(1), display: "未知" },
  { record_id: "c", started_at: at(2), numeric: 100, display: "≈100", approximate: true },
];
const entry = (id, unit = "人", type = "line") => ({ id, group: "监控", monitorID: "monitor-" + id, type, item: { id, name: "同名指标", unit, source: { value_type: "number" }, samples } });

test("saved overlay settings discard malformed entries and cap the series count", () => {
  assert.deepEqual(overlayPreferences(null), { series: [], normalized: false });
  const value = overlayPreferences({ normalized: true, series: [null, {}, { id: "", type: "line" }, { id: "a", type: "__proto__" }, { id: "a", type: "line", privateData: true }, { id: "a", type: "bar" }, ...Array.from({ length: 9 }, (_, i) => ({ id: `b${i}`, type: "area" }))] });
  assert.equal(value.series.length, 6);
  assert.equal(value.normalized, true);
  assert.deepEqual(value.series[0], { id: "a", type: "line" });
});

test("candidates span groups and exclude boolean and text values", () => {
  const groups = [{ monitor: { id: "first", name: "first" }, items: [entry("a").item, { id: "boolean", source: { value_type: "boolean" }, samples }, { id: "text", source: { value_type: "text" }, samples }, { id: "empty-numeric", source: { value_type: "number" }, samples: [] }] }, { monitor: { id: "public", name: "public" }, items: [{ id: "visible", samples }, { id: "empty-chart", samples: [], visualization: { type: "line" } }] }];
  const candidates = overlayCandidates(groups);
  assert.deepEqual(candidates.map((candidate) => candidate.id), ["a", "empty-numeric", "visible", "empty-chart"]);
  assert.equal(candidates[2].monitorID, "public");
});

test("public numeric selections remain available when a time range has no samples", () => {
  const groups = [{ monitor: { id: "public", name: "public" }, items: [{ id: "number", value_type: "number", samples: [], visualization: { type: "status" } }, { id: "boolean", value_type: "boolean", samples }] }];
  assert.deepEqual(overlayCandidates(groups).map((candidate) => candidate.id), ["number"]);
});

test("mixed charts keep real timestamps, missing values, colors, and record navigation", () => {
  const series = [entry("a"), entry("b", "ms", "bar"), entry("c", "人", "area")];
  series[1].item = { ...series[1].item, samples: samples.map((sample) => ({ ...sample, started_at: new Date(Date.parse(sample.started_at) + 30000).toISOString() })) };
  const option = overlayOption(series);
  assert.deepEqual(overlayUnits(series), ["人", "ms"]);
  assert.equal(option.yAxis.length, 2);
  assert.equal(option.yAxis[1].position, "right");
  assert.equal(option.yAxis[0].scale, false);
  assert.deepEqual(option.series.map((value) => value.type), ["line", "bar", "line"]);
  assert.ok(option.series[2].areaStyle);
  assert.equal(option.series[2].yAxisIndex, 0);
  assert.equal(new Set(option.series.map((value) => value.name)).size, 3);
  assert.equal(new Set(option.series.map((value) => value.itemStyle.color)).size, 3);
  assert.equal(option.series[1].data[0].value[0] - option.series[0].data[0].value[0], 30000);
  assert.equal(option.series[0].data[1].value[1], null);
  assert.equal(option.series[0].data[0].value[1], 0);
  assert.equal(option.series[1].data[2].sample.record_id, "c");
  assert.equal(option.series[1].data[2].monitorID, "monitor-b");
  assert.equal(option.series[0].connectNulls, false);
});

test("raw mode rejects more than two units and normalization handles constant and negative values", () => {
  const series = [entry("a"), entry("b", "ms"), entry("c", "%")];
  assert.equal(overlayOption(series), null);
  series[1].item = { ...series[1].item, samples: samples.map((sample) => ({ ...sample, numeric: 7 })) };
  series[2].item = { ...series[2].item, samples: samples.map((sample, index) => ({ ...sample, numeric: -10 + index * 5 })) };
  const option = overlayOption(series, undefined, false, true, true);
  assert.equal(option.yAxis.length, 1);
  assert.equal(option.yAxis[0].max, 100);
  assert.deepEqual(option.series[0].data.map((point) => point.value[1]), [0, null, 100]);
  assert.deepEqual(option.series[1].data.map((point) => point.value[1]), [50, 50, 50]);
  assert.deepEqual(option.series[2].data.map((point) => point.value[1]), [0, 50, 100]);
  assert.equal(option.series[2].data[0].sample.numeric, -10);
});

test("raw mode separates same-unit series with very different magnitudes", () => {
  const large = entry("large", "人");
  large.item = { ...large.item, samples: samples.map((sample) => ({ ...sample, numeric: sample.numeric == null ? null : sample.numeric * 1000 })) };
  const series = [entry("small", "人"), large];
  assert.deepEqual(overlayAxisLayout(series), ["series:small", "series:large"]);
  const option = overlayOption(series);
  assert.equal(option.yAxis.length, 2);
  assert.notEqual(option.series[0].yAxisIndex, option.series[1].yAxisIndex);
  assert.match(option.aria.description, /独立纵轴/);
  assert.equal(option.series[0].lineStyle.type, "solid");
  assert.equal(option.series[1].lineStyle.type, "dashed");
});

test("rich-text overlay tooltips include weekday, true per-series sample time and original values", () => {
  const series = [entry("a"), entry("b", "ms", "bar")];
  const option = overlayOption(series, undefined, true, false, true);
  const params = option.series.map((value, index) => ({ seriesId: value.id, seriesIndex: index, value: value.data[2].value, data: value.data[2] }));
  const tooltip = option.tooltip.formatter(params);
  assert.equal(option.tooltip.renderMode, "richText");
  assert.match(tooltip, /周日/);
  assert.match(tooltip, /≈100 人/);
  assert.match(tooltip, /≈100 ms/);
  assert.match(tooltip, /归一化 100.0%/);
  assert.match(tooltip, /近似值/);
  assert.ok(tooltip.includes(formatChartDate(at(2))));
  assert.equal(option.tooltip.formatter([]), "");
});

echarts.use(SVGRenderer);
for (const normalized of [false, true]) {
  test(`ECharts renders mixed overlay with ${normalized ? "normalized" : "dual"} axes`, () => {
    const series = [entry("a"), entry("b", "ms", "bar"), entry("c", "人", "area")];
    const chart = echarts.init(null, null, { renderer: "svg", ssr: true, width: 1000, height: 380 });
    try {
      chart.setOption(overlayOption(series, { from: at(0), to: at(3) }, false, false, normalized));
      const svg = chart.renderToSVGString();
      assert.match(svg, /<svg/);
      assert.match(svg, /周日/);
      assert.match(svg, /同名指标/);
      assert.match(svg, normalized ? /归一化/ : /右轴/);
    } finally { chart.dispose(); }
  });
}

test("selection preserves order and styles, excludes nested overlays, and caps at six", () => {
  const candidates = overlayCandidates([{ monitor: { id: "m" }, items: [entry("a").item, entry("b").item, { ...entry("combo").item, visualization: { type: "overlay" } }] }]);
  assert.deepEqual(candidates.map(({ id }) => id), ["a", "b"]);
  const initial = { series: [{ id: "b", type: "area" }], normalized: true };
  let value = toggleOverlay(initial, "a");
  assert.deepEqual(resolveOverlay(value, candidates).map(({ id, type }) => [id, type]), [["b","area"],["a","line"]]);
  assert.deepEqual(toggleOverlay(value,"a"), initial);
  for (const id of ["c","d","e","f","g"]) value = toggleOverlay(value, id);
  assert.equal(value.series.length, 6);
  assert.equal(resolveOverlay(value, []).length, 0);
});

import assert from "node:assert/strict";
import test from "node:test";
import * as echarts from "echarts/core";
import { SVGRenderer } from "echarts/renderers";
import "./echarts.js";
import { chartOption, formatChartDate, numericPoints, numericSummary, rangePresets, statusBoardQuery } from "./chartData.js";

const samples = [
  { record_id: "one", started_at: "2026-12-21T00:00:00Z", display: "0", numeric: 0, level: "success" },
  { record_id: "two", started_at: "2026-12-21T01:00:00Z", display: "未知", level: "unknown" },
  { record_id: "three", started_at: "2026-12-21T02:00:00Z", display: "≈ 12000", numeric: 12000, approximate: true, level: "warning" },
];

test("range queries carry presets and exact custom timestamps", () => {
  for (const preset of ["12h", "24h", "3d", "7d", "14d"]) {
    assert.ok(rangePresets[preset]);
    assert.equal(statusBoardQuery({ preset }), `?range=${preset}`);
  }
  assert.equal(statusBoardQuery({ preset: "7d" }), "?range=7d");
  const query = new URLSearchParams(statusBoardQuery({ preset: "custom", from: "2026-12-20T08:00:00+08:00", to: "2026-12-21T08:00:00+08:00" }).slice(1));
  assert.equal(query.get("from"), "2026-12-20T00:00:00.000Z");
  assert.equal(query.get("to"), "2026-12-21T00:00:00.000Z");
  assert.throws(() => statusBoardQuery({ preset: "custom", from: "bad", to: "bad" }));
});

test("chart dates show local weekdays on axes and tooltips", () => {
  const monday = new Date(2026, 11, 21, 12, 34, 56);
  assert.match(formatChartDate(monday), /周一/);
  assert.match(formatChartDate(monday), /12:34:56/);
  assert.match(formatChartDate(monday, { axis: true }), /周一\n12:34/);
  assert.equal(formatChartDate("bad"), "未知时间");
  const option = chartOption({ name: "测试", samples: [] });
  assert.match(option.xAxis.axisLabel.formatter(monday.getTime()), /周一/);
});

test("points preserve zero and missing data gaps, then sort by actual time", () => {
  const points = numericPoints([...samples].reverse().concat({ started_at: "bad", numeric: 5 }));
  assert.equal(points.length, 3);
  assert.equal(points[0].value[1], 0);
  assert.equal(points[1].value[1], null);
  assert.equal(points[2].sample.record_id, "three");
  assert.equal(points[2].value[0], Date.parse(samples[2].started_at));
});

test("numeric summaries exclude missing, non-numeric and infinite values", () => {
  assert.deepEqual(numericSummary(samples.concat({ numeric: Infinity }, { numeric: "1" }, { numeric: NaN })), { min: 0, max: 12000, average: 6000, delta: 12000, count: 2 });
  assert.equal(numericSummary([]), null);
});

test("tooltips use rich text and preserve approximate display", () => {
  const item = { name: "<img src=x onerror=alert(1)>", samples, visualization: { type: "line" }, unit: "人" };
  const option = chartOption(item);
  assert.equal(option.tooltip.renderMode, "richText");
  const tooltip = option.tooltip.formatter({ data: option.series[0].data[2] });
  assert.match(tooltip, /≈ 12000 人/);
  assert.match(tooltip, /页面缩略约数/);
  assert.equal(option.series[0].connectNulls, false);
});

test("chart types have correct baselines, bounded point sizes and time axes", () => {
  for (const type of ["line", "area", "bar", "scatter"]) {
    const option = chartOption({ name: "粉丝数", samples, visualization: { type } }, { from: samples[0].started_at, to: samples.at(-1).started_at }, true);
    assert.equal(option.xAxis.type, "time");
    assert.equal(option.xAxis.min, Date.parse(samples[0].started_at));
    assert.equal(option.yAxis.scale, type === "line" || type === "scatter");
    assert.equal(option.series[0].type, type === "area" ? "line" : type);
    assert.equal(option.dataZoom.length, 2);
  }
});

echarts.use(SVGRenderer);
for (const type of ["line", "area", "bar", "scatter"]) {
  test(`ECharts renders ${type} as real SVG`, () => {
    const chart = echarts.init(null, null, { renderer: "svg", ssr: true, width: 900, height: 300 });
    try {
      chart.setOption(chartOption({ name: "粉丝数", samples, visualization: { type }, unit: "人" }));
      const svg = chart.renderToSVGString();
      assert.match(svg, /<svg/);
      assert.match(svg, /<path/);
      assert.match(svg, /人/);
    } finally { chart.dispose(); }
  });
}

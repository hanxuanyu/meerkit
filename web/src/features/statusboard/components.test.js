import assert from "node:assert/strict";
import test from "node:test";
import { createRequire } from "node:module";
import { build } from "esbuild";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";

// Compile JSX for component-level assertions without starting a browser server.
const entry = `export { StatusHistoryChart } from './src/features/statusboard/StatusHistoryChart.jsx';
export { ThemeContext } from './src/lib/theme.js';
export { StatusBoardOverlay } from './src/features/statusboard/StatusBoardOverlay.jsx';
export { DateTimeRangePicker } from './src/features/statusboard/DateTimeRangePicker.jsx';`;
const compiled = await build({ stdin: { contents: entry, resolveDir: process.cwd(), loader: "jsx" }, bundle: true, platform: "node", format: "cjs", packages: "external", write: false, plugins: [{ name: "omit-css", setup(api) { api.onResolve({ filter: /\.css$/ }, (args) => ({ path: args.path, namespace: "empty-css" })); api.onLoad({ filter: /.*/, namespace: "empty-css" }, () => ({ contents: "", loader: "js" })); } }], logLevel: "silent" });
const module = { exports: {} };
new Function("require", "module", "exports", compiled.outputFiles[0].text)(createRequire(import.meta.url), module, module.exports);
const { StatusHistoryChart, StatusBoardOverlay, ThemeContext, DateTimeRangePicker } = module.exports;

const samples = [{ record_id: "a", started_at: "2026-12-20T00:00:00Z", numeric: 5000, display: "5000" }, { record_id: "b", started_at: "2026-12-21T00:00:00Z", numeric: 5023, display: "5023" }];
function renderChart(type) {
  return renderToStaticMarkup(React.createElement(ThemeContext.Provider, { value: { resolvedTheme: "light" } }, React.createElement(StatusHistoryChart, { item: { name: "粉丝数", visualization: { type }, samples }, readOnly: true })));
}

test("line summary keeps bounds and delta while omitting average", () => {
  const html = renderChart("line");
  assert.doesNotMatch(html, /均值/);
  for (const text of ["最小", "最大", "首尾变化", "+23"]) assert.ok(html.includes(text));
});

test("other numeric charts retain their existing summaries", () => {
  for (const type of ["area", "bar", "scatter", "stat"]) assert.match(renderChart(type), /均值/);
});

test("range picker renders localized two month calendar and separate hour minute controls", () => {
  const html = renderToStaticMarkup(React.createElement(DateTimeRangePicker, { initialDraft: { days: { from: new Date(2026, 10, 20), to: new Date(2026, 11, 20) }, fromTime: "16:34", toTime: "17:35" } }));
  assert.equal((html.match(/class="rdp-month"/g) || []).length, 2);
  for (const label of ["开始时间小时", "开始时间分钟", "结束时间小时", "结束时间分钟", "取消", "应用时间范围"]) assert.ok(html.includes(label));
  assert.doesNotMatch(html, /datetime-local/);
});

const overlaySnapshot = { groups: [{ monitor: { id: "monitor", name: "账号数据" }, items: ["a", "b"].map((id) => ({ id, name: `指标${id}`, unit: "人", source: { value_type: "number" }, samples })) }] };
function renderOverlay(props) {
  return renderToStaticMarkup(React.createElement(ThemeContext.Provider, { value: { resolvedTheme: "light" } }, React.createElement(StatusBoardOverlay, { snapshot: overlaySnapshot, ...props })));
}

test("overlay controls render as an independent analysis area", () => {
  const html = renderOverlay({ persist: false });
  for (const text of ["叠加指标分析", "选择要叠加的数值指标", "对比刻度", "添加指标", "仅分析当前分享范围"]) assert.ok(html.includes(text));
  assert.equal(renderOverlay({ snapshot: { groups: [] }, persist: false }), "");
});

test("public overlay does not read private browser preferences", () => {
  const previous = globalThis.window;
  globalThis.window = { innerWidth: 390, localStorage: { getItem() { throw new Error("public views must not read preferences"); } } };
  try {
    const html = renderOverlay({ readOnly: true, persist: false });
    assert.match(html, /仅分析当前分享范围/);
    assert.doesNotMatch(html, /点击数据点可查看执行记录/);
  } finally {
    if (previous === undefined) delete globalThis.window;
    else globalThis.window = previous;
  }
});

test("saved series render types, axes, and a mixed chart after refresh", () => {
  const previous = globalThis.window;
  globalThis.window = { innerWidth: 1024, localStorage: { getItem() { return JSON.stringify({ series: [{ id: "a", type: "line" }, { id: "b", type: "bar" }, { id: "removed", type: "area" }] }); } } };
  try {
    const html = renderOverlay({});
    for (const text of ["指标a图表类型", "指标b图表类型", "移除不可用指标", "左轴", "叠加分析图", "此浏览器"]) assert.ok(html.includes(text));
    assert.doesNotMatch(renderOverlay({ loading: true }), /aria-label="叠加分析图/);
    assert.match(renderOverlay({ loading: true }), /正在获取所选时间范围/);
  } finally {
    if (previous === undefined) delete globalThis.window;
    else globalThis.window = previous;
  }
});

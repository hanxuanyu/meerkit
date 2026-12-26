import assert from "node:assert/strict";
import test from "node:test";
import { createRequire } from "node:module";
import { build } from "esbuild";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";

// Compile JSX for component-level assertions without starting a browser server.
const entry = `export { StatusHistoryChart } from './src/features/statusboard/StatusHistoryChart.jsx';
export { ThemeContext } from './src/lib/theme.js';
export { StatusBoardSnapshotView } from './src/pages/StatusBoardPage.jsx';
export { overlayCandidates, resolveOverlay } from './src/features/statusboard/overlayData.js';
export { StatusBoardOverlay, OverlaySettings, OverlayChart } from './src/features/statusboard/StatusBoardOverlay.jsx';
export { DateTimeRangePicker } from './src/features/statusboard/DateTimeRangePicker.jsx';`;
const compiled = await build({ stdin: { contents: entry, resolveDir: process.cwd(), loader: "jsx" }, bundle: true, platform: "node", format: "cjs", packages: "external", write: false, plugins: [{ name: "omit-css", setup(api) { api.onResolve({ filter: /\.css$/ }, (args) => ({ path: args.path, namespace: "empty-css" })); api.onLoad({ filter: /.*/, namespace: "empty-css" }, () => ({ contents: "", loader: "js" })); } }], logLevel: "silent" });
const module = { exports: {} };
new Function("require", "module", "exports", compiled.outputFiles[0].text)(createRequire(import.meta.url), module, module.exports);
const { StatusHistoryChart, StatusBoardSnapshotView, overlayCandidates, resolveOverlay, OverlayChart, OverlaySettings, StatusBoardOverlay, ThemeContext, DateTimeRangePicker } = module.exports;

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
const candidates = overlayCandidates(overlaySnapshot.groups);
const value = { type: "overlay", series: [{ id: "a", type: "line" }, { id: "b", type: "bar" }] };
const series = resolveOverlay(value, candidates);
function render(Component, props) {
  return renderToStaticMarkup(React.createElement(ThemeContext.Provider, { value: { resolvedTheme: "light" } }, React.createElement(Component, props)));
}

test("board starts with just the overlay button, even with private preferences", () => {
  const previous = globalThis.window;
  let reads = 0;
  globalThis.window = { innerWidth: 390, localStorage: { getItem() { reads++; return JSON.stringify(value); } } };
  try {
    for (const readOnly of [true, false]) {
      const html = render(StatusBoardOverlay, { range: { preset: "recent" }, snapshot: overlaySnapshot, readOnly, children: ({ selection }) => selection ? "选择中" : "看板" });
      assert.match(html, /叠加分析/);
      assert.doesNotMatch(html, /添加指标|选择中|叠加分析图|对比刻度/);
      assert.equal(reads, readOnly ? 0 : 1);
    }
  } finally {
    if (previous === undefined) delete globalThis.window;
    else globalThis.window = previous;
  }
});

test("overlay cards share the grid, handles and selection mode with numeric cards", () => {
  const group = overlaySnapshot.groups[0];
  const items = group.items.map((item) => ({ ...item, visualization: { type: "line" } }));
  items.push({ id: "combo", name: "组合", visualization: value, grid_width: 9, samples: [] });
  const snapshot = { groups: [{ ...group, items }] };
  const normal = render(StatusBoardSnapshotView, { snapshot, candidates });
  for (const text of ["拖拽排序", "调整组合宽度", "调整指标a宽度", "组合上移", "--status-item-span:9", "叠加分析图，包含指标a、指标b"]) assert.ok(normal.includes(text), text);
  assert.doesNotMatch(normal, /type="checkbox"/);
  const selecting = render(StatusBoardSnapshotView, { snapshot, candidates, selection: { selected: new Set(["b"]), eligible: new Set(["a", "b"]) } });
  for (const state of ["available", "checked", "disabled"]) assert.ok(selecting.includes(`data-select="${state}"`));
  assert.doesNotMatch(selecting, /拖拽排序|组合上移|status-resize-handle/);
  assert.doesNotMatch(render(StatusBoardSnapshotView, { snapshot, candidates, readOnly: true }), /拖拽排序|组合上移|status-resize-handle/);
});

test("monitor groups can be reordered even with one card each, only in the editable board", () => {
  const snapshot = { groups: overlaySnapshot.groups[0].items.map(item => ({
    monitor: { id: item.id, name: item.name }, items: [item],
  })) };
  const props = { snapshot, candidates, onMoveGroup() {} };
  const normal = render(StatusBoardSnapshotView, props);
  assert.equal((normal.match(/status-group-drag/g) || []).length, 2);
  assert.match(normal, /调整分组「指标a」顺序/);
  assert.doesNotMatch(normal, /拖拽调整指标a顺序/);
  for (const extra of [{ readOnly: true }, { selection: { selected: new Set(), eligible: new Set() } }, { snapshot: overlaySnapshot }]) {
    assert.doesNotMatch(render(StatusBoardSnapshotView, { ...props, ...extra }), /status-group-drag/);
  }
});

test("overlay view and editor share types, scales and unavailable source feedback", () => {
  const html = render(OverlaySettings, { series, value });
  for (const text of ["指标a图表类型", "指标b图表类型", "对比刻度", "左轴"]) assert.ok(html.includes(text));
  assert.match(render(OverlayChart, { series, value }), /叠加分析图/);
  assert.match(render(OverlayChart, { series: [], value, readOnly: true }), /分享范围内可用的来源指标不足/);
});

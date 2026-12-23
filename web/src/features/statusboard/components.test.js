import assert from "node:assert/strict";
import test from "node:test";
import { createRequire } from "node:module";
import { build } from "esbuild";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";

// Compile JSX for component-level assertions without starting a browser server.
const entry = `export { StatusHistoryChart } from './src/features/statusboard/StatusHistoryChart.jsx';
export { ThemeContext } from './src/lib/theme.js';
export { DateTimeRangePicker } from './src/features/statusboard/DateTimeRangePicker.jsx';`;
const compiled = await build({ stdin: { contents: entry, resolveDir: process.cwd(), loader: "jsx" }, bundle: true, platform: "node", format: "cjs", packages: "external", write: false, plugins: [{ name: "omit-css", setup(api) { api.onResolve({ filter: /\.css$/ }, (args) => ({ path: args.path, namespace: "empty-css" })); api.onLoad({ filter: /.*/, namespace: "empty-css" }, () => ({ contents: "", loader: "js" })); } }], logLevel: "silent" });
const module = { exports: {} };
new Function("require", "module", "exports", compiled.outputFiles[0].text)(createRequire(import.meta.url), module, module.exports);
const { StatusHistoryChart, ThemeContext, DateTimeRangePicker } = module.exports;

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

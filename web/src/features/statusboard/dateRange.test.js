import assert from "node:assert/strict";
import test from "node:test";
import { dateRangeDraft, resolveDateRange, formatRange } from "./dateRange.js";

const today = new Date(2026, 11, 21, 17, 30);
const now = today.getTime();
const day = (date) => new Date(2026, 11, date);
const draft = (patch = {}) => ({ days: { from: day(20), to: day(21) }, fromTime: "16:34", toTime: "16:34", ...patch });

test("custom range preserves browser local minutes and serializes to UTC", () => {
  const result = resolveDateRange(draft(), now);
  assert.equal(result.error, undefined);
  assert.equal(result.value.preset, "custom");
  assert.equal(result.value.from, new Date(2026, 11, 20, 16, 34).toISOString());
  assert.equal(result.value.to, new Date(2026, 11, 21, 16, 34).toISOString());
  assert.deepEqual(resolveDateRange(dateRangeDraft(result.value), now), result);
  assert.match(formatRange(result.value), /16:34.*16:34/);
});

test("opening a range uses the applied window or the previous 24 hours", () => {
  const initial = dateRangeDraft({ preset: "recent" }, undefined, now);
  assert.equal(initial.days.to.getTime() - initial.days.from.getTime(), 86400000);
  const applied = { from: new Date(2026, 11, 15, 10, 23).toISOString(), to: today.toISOString() };
  const fromWindow = dateRangeDraft({ preset: "7d" }, applied, now);
  assert.equal(fromWindow.days.from.getTime(), Date.parse(applied.from));
  assert.equal(fromWindow.fromTime, "10:23");
});

test("allows different minutes within one day and rejects reversed times", () => {
  const sameDay = draft({ days: { from: day(21), to: day(21) }, fromTime: "00:00", toTime: "00:01" });
  assert.equal(resolveDateRange(sameDay, now).error, undefined);
  assert.match(resolveDateRange({ ...sameDay, fromTime: "00:02" }, now).error, /晚于/);
  assert.match(resolveDateRange({ ...sameDay, fromTime: "00:01" }, now).error, /晚于/);
});

test("validates incomplete ranges, precise 90 day limit, future and invalid minutes", () => {
  assert.match(resolveDateRange(draft({ days: { from: day(20) } }), now).error, /结束日期/);
  assert.match(resolveDateRange(draft({ toTime: "24:00" }), now).error, /无效/);
  assert.match(resolveDateRange(draft({ toTime: "17:32" }), now).error, /当前时间/);
  const to = new Date(now - 60000);
  const from = new Date(to.getTime() - 90 * 86400000);
  const valid = dateRangeDraft({ preset: "custom", from: from.toISOString(), to: to.toISOString() });
  assert.equal(resolveDateRange(valid, now).error, undefined);
  valid.days.from = new Date(from.getTime() - 60000);
  valid.fromTime = `${String(valid.days.from.getHours()).padStart(2, "0")}:${String(valid.days.from.getMinutes()).padStart(2, "0")}`;
  assert.match(resolveDateRange(valid, now).error, /90 天/);
});

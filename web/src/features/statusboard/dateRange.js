const minute = 60000;

export function dateRangeDraft(value, window, now = Date.now()) {
  const from = new Date(value.preset === "custom" ? value.from : window?.from || now - 86400000);
  const to = new Date(value.preset === "custom" ? value.to : window?.to || now);
  const time = (date) => `${String(date.getHours()).padStart(2, "0")}:${String(date.getMinutes()).padStart(2, "0")}`;
  return { days: { from, to }, fromTime: time(from), toTime: time(to) };
}

export function resolveDateRange({ days, fromTime, toTime }, now = Date.now()) {
  if (!days?.from || !days?.to) return { error: "请选择开始和结束日期，可在同一天内选择不同时刻" };
  const atTime = (day, time) => {
    if (!/^(?:[01]\d|2[0-3]):[0-5]\d$/.test(time)) return NaN;
    const [hour, minute] = time.split(":").map(Number);
    const date = new Date(day.getFullYear(), day.getMonth(), day.getDate(), hour, minute);
    // Reject local times skipped by daylight saving changes.
    return date.getHours() === hour && date.getMinutes() === minute ? date.getTime() : NaN;
  };
  const start = atTime(days.from, fromTime), end = atTime(days.to, toTime);
  if (!Number.isFinite(start) || !Number.isFinite(end)) return { error: "所选时刻无效，请重新选择" };
  if (end <= start) return { error: "结束时间须晚于开始时间" };
  if (end - start > 90 * 86400000) return { error: "时间跨度不能超过 90 天" };
  if (end > now + minute) return { error: "结束时间不能晚于当前时间" };
  return { value: { preset: "custom", from: new Date(start).toISOString(), to: new Date(end).toISOString() } };
}

export function formatRangeDate(value) {
  return value ? new Date(value).toLocaleDateString("zh-CN", { year: "numeric", month: "2-digit", day: "2-digit", weekday: "short" }) : "未选择";
}

export function formatRange(value) {
  const time = (date) => new Date(date).toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit", hour12: false });
  return `${formatRangeDate(value.from)} ${time(value.from)} — ${formatRangeDate(value.to)} ${time(value.to)}`;
}

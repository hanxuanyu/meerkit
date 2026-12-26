import assert from "node:assert/strict";
import test from "node:test";
import { moveCard, nearestSlot, resizedGridWidth, startCardDrag, startGroupDrag } from "./statusBoardLayout.js";

test("sort by the original slots across rows, gaps and unequal column spans", () => {
  const slots = [
    { left: 0, top: 10, width: 390, height: 190 },
    { left: 400, top: 10, width: 790, height: 190 },
    { left: 0, top: 210, width: 1190, height: 80 },
  ];
  assert.equal(nearestSlot(slots, 398, 150), 1);
  assert.equal(nearestSlot(slots, 800, 206), 2);
  assert.equal(nearestSlot(slots, 100, 15), 0);
  const ids = ["a", "b", "c"];
  assert.deepEqual(moveCard(ids, 0, 2), ["b", "c", "a"]);
  assert.deepEqual(moveCard(ids, 2, 0), ["c", "a", "b"]);
  assert.deepEqual(ids, ["a", "b", "c"]);
});

test("width follows column pitch and snaps within 1 to 12", () => {
  assert.equal(resizedGridWidth(6, 49, 100), 6);
  assert.equal(resizedGridWidth(6, 51, 100), 7);
  assert.equal(resizedGridWidth(6, -224, 100), 4);
  assert.equal(resizedGridWidth(6, 900, 100), 12);
  assert.equal(resizedGridWidth(6, -900, 100), 1);
});

// Exercise capture, preview and commit with a deterministic two-card grid.
function grid(t, saved = true) {
  const frames = new Map();
  let frame = 0;
  const globals = {
    window: Object.assign(new EventTarget(), { matchMedia: () => ({ matches: false }) }),
    document: { scrollingElement: null },
    getComputedStyle: () => ({ columnGap: "10px" }),
    requestAnimationFrame(fn) { frames.set(++frame, fn); return frame; },
    cancelAnimationFrame(id) { frames.delete(id); },
  };
  for (const [key, value] of Object.entries(globals)) {
    const original = globalThis[key];
    globalThis[key] = value;
    t.after(() => { if (original === undefined) delete globalThis[key]; else globalThis[key] = original; });
  }
  const style = () => ({ setProperty(key, val) { this[key] = val; }, removeProperty(key) { delete this[key]; } });
  const list = Object.assign(new EventTarget(), {
    clientWidth: 1190, style: style(), dataset: {}, closest: () => null,
    getBoundingClientRect: () => ({ top: 10, left: 10, bottom: 220, right: 1200, height: 210 }),
  });
  const animations = [];
  const [card, neighbour] = list.children = [0, 1].map(index => ({
    style: style(), dataset: {}, parentElement: list,
    get offsetLeft() { return Number(this.style.order || index) * 600; },
    offsetTop: 10, offsetWidth: 590, offsetHeight: 200,
    getBoundingClientRect() { return { top: this.offsetTop, left: this.offsetLeft }; },
    animate() { animations.push(index); return { cancel() {} }; },
  }));
  const handle = {
    closest: () => card, setPointerCapture() { this.captured = true; },
    hasPointerCapture() { return this.captured; }, releasePointerCapture() { this.captured = false; },
  };
  const commits = [];
  const start = (resize) => startCardDrag({
    currentTarget: handle, clientX: 530, clientY: 90, pointerId: 7, preventDefault() {},
  }, resize, async target => { commits.push(target); return saved; }, () => {});
  const send = (type, x, pointerId = 7) => list.dispatchEvent(Object.assign(new Event(type), { pointerId, clientX: x, clientY: 90 }));
  const paint = () => { const callbacks = [...frames.values()]; frames.clear(); callbacks.forEach(fn => fn()); };
  return { start, send, paint, card, neighbour, handle, list, commits, animations };
}

test("group drag stays vertical, previews unequal heights and rolls back a rejected save", async t => {
  const g = grid(t);
  const { card, neighbour, handle, list } = g;
  card.offsetHeight = 50;
  neighbour.offsetHeight = 140;
  for (const node of list.children) {
    Object.defineProperty(node, "offsetLeft", { value: 0 });
    node.offsetWidth = list.clientWidth;
  }
  Object.defineProperty(card, "offsetTop", { get: () => card.style.order === "1" ? 150 : 0 });
  Object.defineProperty(neighbour, "offsetTop", { get: () => neighbour.style.order === "0" ? 0 : 60 });
  handle.closest = selector => selector === "[data-group-id]" ? card : null;
  startGroupDrag({ currentTarget: handle, clientX: 30, clientY: 30, pointerId: 7, preventDefault() {} },
    async target => { g.commits.push(target); return false; }, () => {});
  g.send("pointermove", 100);
  g.paint();
  assert.equal(card.style.transform, "translate(0px, -90px)");
  assert.equal(list.style["--slot-top"], "150px");
  assert.equal(neighbour.style.order, "0");
  assert.ok(g.animations.includes(1));
  g.send("pointerup", 100);
  await Promise.resolve();
  g.paint();
  assert.deepEqual(g.commits, [1]);
  assert.equal(neighbour.style.order, "");
  assert.equal(card.style.transform, "");
});

test("reorder previews displaced neighbours before committing once on release", async t => {
  const g = grid(t);
  g.start(false);
  g.send("pointermove", 860);
  g.paint();
  assert.deepEqual(g.commits, []);
  assert.equal(g.neighbour.style.order, "0");
  assert.ok(g.animations.includes(1));
  assert.equal(g.list.style["--slot-left"], "600px");
  g.send("pointerup", 860);
  g.send("lostpointercapture", 860);
  assert.deepEqual(g.commits, [1]);
  assert.equal(g.handle.captured, false);
  await Promise.resolve();
  g.paint();
  assert.equal(g.neighbour.style.order, "");
  assert.equal(g.card.style.transform, "");
});

test("no movement keeps automatic width and a failed save clears the width override", async t => {
  const g = grid(t, false);
  g.start(true);
  g.send("pointerup", 530);
  assert.deepEqual(g.commits, []);
  g.start(true);
  g.send("pointermove", 730);
  g.paint();
  assert.equal(g.card.style["--preview-span"], "8");
  assert.deepEqual(g.commits, []);
  g.send("pointerup", 730);
  assert.deepEqual(g.commits, [8]);
  await Promise.resolve();
  g.paint();
  assert.equal(g.card.style["--preview-span"], undefined);
});

test("escape, lost capture, outside drop and pointer cancellation restore the layout", t => {
  const g = grid(t);
  for (const type of ["keydown", "lostpointercapture", "pointerup", "pointercancel"]) {
    g.start(false);
    g.send("pointermove", 900);
    g.paint();
    g.send("pointerup", 900, 8);
    assert.equal(g.card.style.order, "1");
    if (type === "keydown") window.dispatchEvent(Object.assign(new Event(type), { key: "Escape" }));
    else g.send(type, 1400);
    assert.equal(g.card.style.order, "");
    assert.equal(g.list.dataset.layout, undefined);
  }
  assert.deepEqual(g.commits, []);
});

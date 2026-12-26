// Use the original slots throughout a gesture. Measuring animated cards under
// the pointer would make the insertion point flip as the neighbours move.
export function nearestSlot(slots, x, y) {
  let closest = 0;
  let distance = Infinity;
  slots.forEach(({ left, top, width, height }, index) => {
    const dx = Math.max(left - x, x - left - width, 0);
    const dy = Math.max(top - y, y - top - height, 0);
    const score = dx * dx + dy * dy;
    if (score < distance) {
      closest = index;
      distance = score;
    }
  });
  return closest;
}

export function moveCard(items, from, to) {
  if (from === to || from < 0 || to < 0 || from >= items.length || to >= items.length) return items;
  const next = [...items];
  next.splice(to, 0, next.splice(from, 1)[0]);
  return next;
}

export function resizedGridWidth(startWidth, deltaX, step) {
  return Math.min(12, Math.max(1, startWidth + Math.round(deltaX / step)));
}

const animations = new WeakMap();

// Measure before and after changing the CSS grid. Animate the displacement
// only, leaving chart canvases at their actual size for ResizeObserver.
function animateLayout(cards, update, floating) {
  const before = cards.map((card) => card.getBoundingClientRect());
  cards.forEach((card) => animations.get(card)?.cancel());
  update();
  if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
  const after = cards.map((card) => card.getBoundingClientRect());
  cards.forEach((card, i) => {
    if (card === floating || !card.animate) return;
    const dx = before[i].left - after[i].left;
    const dy = before[i].top - after[i].top;
    if (Math.abs(dx) < 1 && Math.abs(dy) < 1) return;
    animations.set(card, card.animate([
      { transform: `translate(${dx}px, ${dy}px)` }, { transform: "translate(0, 0)" },
    ], { duration: 190, easing: "cubic-bezier(.2,.8,.2,1)" }));
  });
}

function slot(card) {
  return { left: card.offsetLeft, top: card.offsetTop, width: card.offsetWidth, height: card.offsetHeight };
}

function edgeScroll(list, y) {
  const page = list.closest(".page-content");
  const scroller = page && getComputedStyle(page).overflowY === "auto" ? page : document.scrollingElement;
  if (!scroller) return false;
  const bounds = scroller === page ? page.getBoundingClientRect() : { top: 0, bottom: window.innerHeight };
  const delta = Math.min(0, y - bounds.top - 48) + Math.max(0, y - bounds.bottom + 48);
  if (!delta) return false;
  const previous = scroller.scrollTop;
  scroller.scrollTop += Math.max(-16, Math.min(16, Math.round(delta / 3)));
  return previous !== scroller.scrollTop;
}

// Preview with CSS order and span so React keeps the mounted charts, focus
// and pointer capture intact. Persist a single change when the gesture ends.
export function startCardDrag(event, resize, commit, onEnd) {
  return startLayoutDrag(event, resize, false, commit, onEnd);
}

export function startGroupDrag(event, commit, onEnd) {
  return startLayoutDrag(event, false, true, commit, onEnd);
}

function startLayoutDrag(event, resize, vertical, commit, onEnd) {
  const handle = event.currentTarget;
  const card = handle.closest(vertical ? "[data-group-id]" : "[data-card-id]");
  const list = card.parentElement;
  const cards = Array.from(list.children);
  const from = cards.indexOf(card);
  const slots = cards.map(slot);
  const start = slots[from];
  const gap = parseFloat(getComputedStyle(list).columnGap) || 0;
  const step = (list.clientWidth + gap) / 12;
  const startWidth = Math.round((start.width + gap) / step);
  const { pointerId, clientX: startX, clientY: startY } = event;
  const initial = list.getBoundingClientRect();
  const offsetX = startX - initial.left - start.left;
  const offsetY = startY - initial.top - start.top;
  const controller = new AbortController();
  const options = { signal: controller.signal };
  let x = startX, y = startY, frame = 0;
  let target = resize ? startWidth : from;
  let active = false;

  function preview() {
    if (!active) return;
    if (resize) {
      const width = resizedGridWidth(startWidth, x - startX, step);
      if (target !== width) {
        target = width;
        animateLayout(cards, () => {
          card.style.setProperty("--preview-span", String(width));
          card.dataset.resizing = String(width);
        });
      }
      return;
    }
    const bounds = list.getBoundingClientRect();
    const localX = x - bounds.left;
    const localY = y - bounds.top;
    const next = nearestSlot(slots, localX, localY);
    if (target !== next) {
      target = next;
      animateLayout(cards, () => {
        moveCard(cards, from, target).forEach((node, index) => { node.style.order = String(index); });
      }, card);
    }
    const position = slot(card);
    for (const [key, value] of Object.entries(position)) list.style.setProperty(`--slot-${key}`, `${value}px`);
    const dx = vertical ? 0 : localX - offsetX - position.left;
    card.style.transform = `translate(${dx}px, ${localY - offsetY - position.top}px)`;
  }

  function tick() {
    frame = 0;
    const scrolled = !resize && edgeScroll(list, y);
    preview();
    if (scrolled) frame = requestAnimationFrame(tick);
  }

  function move(e) {
    if (e.pointerId !== pointerId) return;
    x = e.clientX;
    y = e.clientY;
    if (!active) {
      if (Math.hypot(vertical ? 0 : x - startX, y - startY) < 4) return;
      active = true;
      list.dataset.layout = resize ? "resize" : "order";
      if (resize) card.dataset.resizing = String(startWidth);
      else {
        list.style.minHeight = `${initial.height}px`;
        card.dataset.dragging = "true";
      }
    }
    if (!frame) frame = requestAnimationFrame(tick);
  }

  function clearPreview() {
    cards.forEach((node) => { node.style.order = ""; });
    card.style.removeProperty("--preview-span");
    list.style.minHeight = "";
  }

  function finish(cancelled) {
    if (controller.signal.aborted) return;
    controller.abort();
    cancelAnimationFrame(frame);
    if (handle.hasPointerCapture(pointerId)) handle.releasePointerCapture(pointerId);
    const changed = active && !cancelled && target !== (resize ? startWidth : from);
    if (active) {
      animateLayout(changed ? [card] : cards, () => {
        delete list.dataset.layout;
        delete card.dataset.dragging;
        delete card.dataset.resizing;
        card.style.transform = "";
        for (const key of Object.keys(start)) list.style.removeProperty(`--slot-${key}`);
        if (!changed) clearPreview();
      });
    }
    onEnd();
    if (changed) {
      // Retain the preview until the refreshed snapshot is rendered.
      commit(target).then((saved) => {
        requestAnimationFrame(() => {
          if (saved) clearPreview();
          else animateLayout(cards, clearPreview);
        });
      });
    }
  }

  const cancel = () => finish(true);
  event.preventDefault();
  handle.setPointerCapture(pointerId);
  list.addEventListener("pointermove", move, options);
  list.addEventListener("pointerup", (e) => {
    if (e.pointerId !== pointerId) return;
    move(e);
    preview();
    const bounds = list.getBoundingClientRect();
    finish(!resize && (y < bounds.top - 24 || y > bounds.bottom + 24 || x < bounds.left - 24 || x > bounds.right + 24));
  }, options);
  for (const type of ["pointercancel", "lostpointercapture"]) {
    list.addEventListener(type, (e) => { if (e.pointerId === pointerId) cancel(); }, options);
  }
  window.addEventListener("blur", cancel, options);
  window.addEventListener("resize", cancel, options);
  window.addEventListener("keydown", (e) => { if (e.key === "Escape") cancel(); }, options);
  return cancel;
}

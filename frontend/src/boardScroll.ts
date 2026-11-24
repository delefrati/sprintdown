// The board's columns scroll in a box of their own that fills the window below
// the toolbar, so a column's header can stay in view and a drag can reach any
// column without the page scrolling (see design.md, Placing a card).
import { onBeforeUnmount, onMounted, type Ref } from "vue";
import { dragging } from "./moves";

// EDGE is how near an edge of the box, in pixels, a drag starts to scroll it,
// and STEP the most it scrolls in one frame, right at the edge.
export const EDGE = 48;
export const STEP = 20;

// MIN_HEIGHT is the least the box is, so a short window still shows some of
// each column, and the page scrolls to the rest.
export const MIN_HEIGHT = 240;

// edgeStep is how far to scroll a box that spans start to end, along one axis,
// for a drag at pos: back near start, on near end, faster nearer the edge, and
// 0 elsewhere. A drag outside the box, such as over the sprint strip above it,
// doesn't scroll it.
export function edgeStep(pos: number, start: number, end: number): number {
  if (pos < start || pos > end) return 0;
  const edge = Math.min(EDGE, (end - start) / 3);
  if (pos < start + edge) return -Math.ceil(STEP * (1 - (pos - start) / edge));
  if (pos > end - edge) return Math.ceil(STEP * (1 - (end - pos) / edge));
  return 0;
}

// fitHeight is the box's height: from its top, at top in the page, to the
// bottom of a window inner tall, less the gap kept below it.
export function fitHeight(top: number, inner: number, gap: number): number {
  return Math.max(MIN_HEIGHT, Math.floor(inner - top - gap));
}

// useBoardScroll sizes the box el to the window, and scrolls it while a card is
// dragged near one of its edges.
export function useBoardScroll(el: Ref<HTMLElement | null>): void {
  const fit = () => {
    const box = el.value;
    if (!box) return;
    const main = box.closest("main");
    const gap = main ? parseFloat(getComputedStyle(main).paddingBottom) || 0 : 0;
    const top = box.getBoundingClientRect().top + window.scrollY;
    box.style.setProperty("--fit-height", fitHeight(top, window.innerHeight, gap) + "px");
  };

  // The pointer during a drag, from the page's dragover events, which keep
  // coming while it's held still. Each frame scrolls by where it is.
  let x = -1, y = -1, frame = 0;
  const onDragOver = (e: DragEvent) => {
    x = e.clientX;
    y = e.clientY;
    if (!frame && dragging.value) frame = requestAnimationFrame(tick);
  };
  const tick = () => {
    frame = 0;
    const box = el.value;
    if (!box || !dragging.value) return;
    const r = box.getBoundingClientRect();
    const dy = edgeStep(y, r.top, r.bottom), dx = edgeStep(x, r.left, r.right);
    if (dx || dy) box.scrollBy(dx, dy);
    frame = requestAnimationFrame(tick);
  };
  const stop = () => {
    if (frame) cancelAnimationFrame(frame);
    frame = 0;
  };

  // Anything above the box can change its top: a notice, a banner, a toolbar
  // that wraps.
  let observer: ResizeObserver | null = null;
  onMounted(() => {
    fit();
    window.addEventListener("resize", fit);
    document.addEventListener("dragover", onDragOver);
    document.addEventListener("dragend", stop);
    document.addEventListener("drop", stop);
    if (typeof ResizeObserver !== "undefined") {
      observer = new ResizeObserver(fit);
      observer.observe(document.body);
    }
  });
  onBeforeUnmount(() => {
    stop();
    window.removeEventListener("resize", fit);
    document.removeEventListener("dragover", onDragOver);
    document.removeEventListener("dragend", stop);
    document.removeEventListener("drop", stop);
    observer?.disconnect();
  });
}

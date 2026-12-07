import { describe, expect, it } from "vitest";
import type { RouteLocationNormalized } from "vue-router";
import { pageScroll } from "./router";

// at is a route, with only what pageScroll reads.
const at = (path: string, hash = "") => ({ path, hash }) as RouteLocationNormalized;
const saved = { left: 0, top: 640 };

describe("pageScroll", () => {
  it("opens a new page at the top", () => {
    expect(pageScroll(at("/ticket/SPD-2"), at("/ticket/SPD-1"), null)).toEqual({ top: 0 });
    expect(pageScroll(at("/board"), at("/ticket/SPD-1", "#decision"), saved)).toEqual({ top: 0 });
  });

  it("leaves the page where it is within a page, such as with the List's filters", () => {
    expect(pageScroll(at("/list"), at("/list"), null)).toBe(false);
    expect(pageScroll(at("/list"), at("/list"), saved)).toBe(false);
  });

  it("leaves a link to a part to the ticket page, which scrolls to it", () => {
    expect(pageScroll(at("/ticket/SPD-1", "#decision"), at("/ticket/SPD-1"), null)).toBe(false);
    expect(pageScroll(at("/ticket/SPD-1", "#decision"), at("/ticket/SPD-1", "#notes"), saved)).toBe(false);
  });

  it("goes back from a part to where the ticket's own address was", () => {
    expect(pageScroll(at("/ticket/SPD-1"), at("/ticket/SPD-1", "#decision"), saved)).toEqual(saved);
    // A new entry, not Back, has no saved place, and stays put.
    expect(pageScroll(at("/ticket/SPD-1"), at("/ticket/SPD-1", "#decision"), null)).toBe(false);
  });
});

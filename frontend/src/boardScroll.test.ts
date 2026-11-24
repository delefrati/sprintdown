import { describe, expect, it } from "vitest";
import { EDGE, edgeStep, fitHeight, MIN_HEIGHT, STEP } from "./boardScroll";

describe("edgeStep", () => {
  it("scrolls back near the start and on near the end, fastest at the edge", () => {
    expect(edgeStep(100, 100, 700)).toBe(-STEP);
    expect(edgeStep(100 + EDGE / 2, 100, 700)).toBe(-STEP / 2);
    expect(edgeStep(700, 100, 700)).toBe(STEP);
    expect(edgeStep(700 - EDGE / 2, 100, 700)).toBe(STEP / 2);
  });

  it("doesn't scroll in the middle, or outside the box", () => {
    expect(edgeStep(400, 100, 700)).toBe(0);
    expect(edgeStep(100 + EDGE, 100, 700)).toBe(0);
    expect(edgeStep(50, 100, 700), "over the strip above the box").toBe(0);
    expect(edgeStep(750, 100, 700)).toBe(0);
  });

  it("keeps a middle on a small box, where the edges would meet", () => {
    expect(edgeStep(150, 100, 220)).toBe(0);
    expect(edgeStep(101, 100, 220)).toBeLessThan(0);
    expect(edgeStep(219, 100, 220)).toBeGreaterThan(0);
  });
});

describe("fitHeight", () => {
  it("reaches from the box's top to the window's bottom, less the gap", () => {
    expect(fitHeight(180, 900, 40)).toBe(680);
  });

  it("is never less than the least height, on a short window", () => {
    expect(fitHeight(180, 300, 40)).toBe(MIN_HEIGHT);
  });
});

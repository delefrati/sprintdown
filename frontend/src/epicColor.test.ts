import { describe, expect, it } from "vitest";
import { contrast, epicColors, hashColor, luminance, PALETTE, textOn, validColor } from "./epicColor";
import { testBoard, ticket } from "./testdata";

describe("hashColor", () => {
  it("only depends on the text", () => {
    expect(hashColor("filters")).toBe(hashColor("filters"));
    expect(hashColor("filters")).toBe("#2f9e7a"); // color_test.go pins the same
    expect(hashColor("")).toBe(PALETTE[hashOfEmpty()]);
  });

  it("is always in the palette, and spreads labels over it", () => {
    const seen = new Set(Array.from({ length: 200 }, (_, i) => hashColor("label " + i)));
    for (const c of seen) expect(PALETTE).toContain(c);
    expect(seen.size).toBe(PALETTE.length);
  });
});

function hashOfEmpty() {
  return 0x811c9dc5 % PALETTE.length;
}

describe("the palette", () => {
  it("is valid colors, all different", () => {
    expect(PALETTE.every(validColor)).toBe(true);
    expect(new Set(PALETTE).size).toBe(PALETTE.length);
  });

  // The light theme's --panel and --bg, then the dark theme's.
  for (const page of ["#ffffff", "#f6f7f9", "#1e222a", "#15181e"]) {
    it(`stands out on ${page}`, () => {
      for (const c of PALETTE) expect(contrast(c, page), c).toBeGreaterThanOrEqual(3);
    });
  }
});

describe("validColor", () => {
  it.each(["#5ec59f", "#ABCDEF", "#000000"])("takes %s", (v) => expect(validColor(v)).toBe(true));
  it.each(["red", "#abc", "#12345g", "5ec59f", "#5ec59f0", "", 123456, null, undefined])("refuses %s", (v) => expect(validColor(v)).toBe(false));
});

describe("epicColors", () => {
  const epic = (id: string, title: string, color?: unknown) => ticket({ id, title, extra: color === undefined ? { type: "epic" } : { type: "epic", color } });

  it("maps an epic's title to its stored color", () => {
    const b = { ...testBoard(), tickets: [epic("SPD-1", "filters", "#d9775f")] };
    expect(epicColors(b).get("filters")).toBe("#d9775f");
  });

  it("leaves out an epic with no color or a bad one, and any other ticket", () => {
    const b = { ...testBoard(), tickets: [
      epic("SPD-1", "none"), epic("SPD-2", "bad", "red"),
      ticket({ id: "SPD-3", title: "story", extra: { color: "#d9775f" } }),
    ] };
    expect(epicColors(b).size).toBe(0);
  });

  it("gives two epics of one title the first one's color", () => {
    const b = { ...testBoard(), tickets: [epic("SPD-1", "x", "#111111"), epic("SPD-2", "x", "#222222")] };
    expect(epicColors(b).get("x")).toBe("#111111");
  });
});

describe("textOn", () => {
  it("is dark on a light color and light on a dark one", () => {
    expect(textOn("#ffffff")).toBe("#000000");
    expect(textOn("#ffee88")).toBe("#000000");
    expect(textOn("#000000")).toBe("#ffffff");
    expect(textOn("#223366")).toBe("#ffffff");
  });

  it("always reads at 4.5:1 or better, whatever the color", () => {
    for (let r = 0; r < 256; r += 15) for (let g = 0; g < 256; g += 15) for (let b = 0; b < 256; b += 15) {
      const hex = (n: number) => n.toString(16).padStart(2, "0");
      const color = "#" + hex(r) + hex(g) + hex(b);
      expect(contrast(textOn(color), color), color).toBeGreaterThanOrEqual(4.5);
    }
  });

  it("uses WCAG's luminance", () => {
    expect(luminance("#000000")).toBe(0);
    expect(luminance("#ffffff")).toBeCloseTo(1);
    expect(contrast("#000000", "#ffffff")).toBeCloseTo(21);
  });
});

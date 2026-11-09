// The colors of epic labels: a stored one on the label's epic ticket, or else one
// from a hash of the text, so a label is the same color on every page and after a
// reload. A value that isn't # and six hex digits is treated as no color, so a bad
// file can't break a page; the checker reports it.
import { isEpic } from "./tickets";
import type { Board } from "./types";

// PALETTE is mid-toned, so each color stands out from the page in the light and
// the dark themes alike (see epicColor.test.ts).
export const PALETTE = [
  "#2f9e7a", "#c8603f", "#4a86c5", "#a569c9", "#ab8019", "#5f9a3f",
  "#cf5a8c", "#2a9aa8", "#8f8a2c", "#a9744a", "#7373d6", "#d06f22",
];

export const validColor = (v: unknown): v is string => typeof v === "string" && /^#[0-9a-fA-F]{6}$/.test(v);

// hashColor is the palette's color for a label. It only depends on the text.
export function hashColor(label: string): string {
  let h = 0x811c9dc5; // FNV-1a over the UTF-16 code units
  for (let i = 0; i < label.length; i++) h = Math.imul(h ^ label.charCodeAt(i), 0x01000193) >>> 0;
  return PALETTE[h % PALETTE.length]!;
}

// epicColors maps the title of each epic ticket with a good color to that color.
// With two of one title, which the checker reports, the first has it.
export function epicColors(b: Board): Map<string, string> {
  const out = new Map<string, string>();
  for (const t of b.tickets) {
    if (isEpic(t) && validColor(t.extra.color) && !out.has(t.title)) out.set(t.title, t.extra.color);
  }
  return out;
}

// luminance is a color's relative luminance, as WCAG defines it.
export function luminance(color: string): number {
  const [r, g, b] = [1, 3, 5].map((i) => {
    const c = parseInt(color.slice(i, i + 2), 16) / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r! + 0.7152 * g! + 0.0722 * b!;
}

// contrast is the WCAG contrast ratio of two colors, from 1 to 21.
export function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi! + 0.05) / (lo! + 0.05);
}

// textOn is the text color with the most contrast on color, since a stored color
// can be anything. One of them always has at least 4.5:1.
export const textOn = (color: string) => (contrast("#000000", color) >= contrast("#ffffff", color) ? "#000000" : "#ffffff");

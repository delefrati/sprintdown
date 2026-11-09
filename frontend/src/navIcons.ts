// The built-in pages' icons in the navigation: SVG path data, drawn as a line
// in a 24 by 24 box (see Nav.icon in pages.ts).
export const navIcons = {
  // Three columns of cards.
  board: "M4 4h4v16H4z M10 4h4v10h-4z M16 4h4v13h-4z",
  // Rows, each with a dot.
  list: "M9 6h11 M9 12h11 M9 18h11 M4 6h.01 M4 12h.01 M4 18h.01",
  // Bars on two axes.
  charts: "M4 4v16h16 M8 16v-5 M12 16V8 M16 16v-3",
  // A page with lines of text.
  sprintReport: "M6 3h9l4 4v14H6z M14 3v5h5 M9 13h7 M9 17h5",
  // Stacked layers, for the tickets an epic groups.
  epicReport: "M12 3l9 5-9 5-9-5z M3 13l9 5 9-5",
  // A plus.
  newTicket: "M12 5v14 M5 12h14",
  // Sliders.
  settings: "M4 6h9 M17 6h3 M15 4v4 M4 12h3 M11 12h9 M9 10v4 M4 18h11 M19 18h1 M17 16v4",
} as const;

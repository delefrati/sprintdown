import { afterEach, describe, expect, it, vi } from "vitest";
import { downloadCSV, ticketsTable, toCSV } from "./csv";
import { ticket } from "./testdata";

// parse reads CSV back as a spreadsheet would, by RFC 4180, so a test can
// check that what went in comes out.
function parse(csv: string): string[][] {
  expect(csv.startsWith("\ufeff")).toBe(true);
  const rows: string[][] = [];
  let row: string[] = [], cell = "", quoted = false;
  for (let i = 1; i < csv.length; i++) {
    const c = csv[i]!;
    if (quoted) {
      if (c === '"' && csv[i + 1] === '"') { cell += '"'; i++; }
      else if (c === '"') quoted = false;
      else cell += c;
    } else if (c === '"') quoted = true;
    else if (c === ",") { row.push(cell); cell = ""; }
    else if (c === "\r" && csv[i + 1] === "\n") { row.push(cell); rows.push(row); row = []; cell = ""; i++; }
    else cell += c;
  }
  expect(cell).toBe(""); // every line ended with CRLF
  return rows;
}

describe("toCSV", () => {
  it("quotes what needs it, and the text comes back as it was", () => {
    const tricky = ["plain", "a, b", 'say "hi"', "two\nlines", "cr\r\nlf", " padded ", "ünïcødé ✓", ""];
    const csv = toCSV({ headers: ["v"], rows: tricky.map((v) => [v]) });
    expect(csv).toBe('\ufeffv\r\nplain\r\n"a, b"\r\n"say ""hi"""\r\n"two\nlines"\r\n"cr\r\nlf"\r\n" padded "\r\nünïcødé ✓\r\n\r\n');
    expect(parse(csv)).toEqual([["v"], ...tricky.map((v) => [v])]);
  });

  it("writes numbers as they are, and nothing for null", () => {
    expect(toCSV({ headers: ["a", "b", "c", "d"], rows: [[1.5, null, undefined, true]] })).toBe("\ufeffa,b,c,d\r\n1.5,,,true\r\n");
  });

  // A cell a spreadsheet would run as a formula is kept as text.
  it("keeps text that looks like a formula as text", () => {
    const csv = toCSV({ headers: ["v"], rows: [["=1+1"], ["+x"], ["-y"], ["@SUM(A1)"], ["a=b"], [-1]] });
    expect(parse(csv).slice(1).map((r) => r[0])).toEqual(["'=1+1", "'+x", "'-y", "'@SUM(A1)", "a=b", "-1"]);
  });
});

describe("ticketsTable", () => {
  it("has a column per frontmatter field, unknown ones too, named as the field", () => {
    const t = ticketsTable([
      ticket({ id: "SPD-1", title: "Rate limits, per user", points: 3, depends_on: ["SPD-2", "SPD-3"], rank: 2, extra: { reporter: "ana", labels: ["ux", "api"] } }),
      ticket({ id: "SPD-2", sprint: "backlog", owner: "bo", epic: "login", extra: { meta: { a: 1 }, due: null } }),
    ]);
    expect(t.headers).toEqual(["id", "title", "status", "sprint", "owner", "points", "epic", "depends_on", "rank", "due", "labels", "meta", "reporter"]);
    expect(t.rows).toEqual([
      ["SPD-1", "Rate limits, per user", "todo", "1", "", 3, "", "SPD-2, SPD-3", 2, "", "ux, api", "", "ana"],
      ["SPD-2", "Ticket SPD-2", "todo", "backlog", "bo", "", "login", "", "", "", "", '{"a":1}', ""],
    ]);
  });

  it("leaves out the body, which isn't frontmatter", () => {
    expect(ticketsTable([ticket({ body: "Text" })]).rows[0]).not.toContain("Text");
  });

  it("adds the body as the last column when asked, without its last line break", () => {
    const t = ticketsTable([ticket({ id: "SPD-1", body: "Para one.\n\nPara two.\n", extra: { reporter: "ana" } }), ticket({ id: "SPD-2", body: undefined })], { body: true });
    expect(t.headers.slice(-2)).toEqual(["reporter", "body"]);
    expect(t.rows.map((r) => r.at(-1))).toEqual(["Para one.\n\nPara two.", ""]);
  });
});

describe("downloadCSV", () => {
  afterEach(() => vi.restoreAllMocks());

  it("saves the CSV under the name, from a blob URL", async () => {
    let blob: Blob | undefined;
    URL.createObjectURL = vi.fn((b: Blob) => { blob = b; return "blob:test"; });
    URL.revokeObjectURL = vi.fn();
    const clicked: { href: string; download: string }[] = [];
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      clicked.push({ href: this.href, download: this.download });
    });
    downloadCSV("shop-backlog.csv", { headers: ["id"], rows: [["SPD-1"]] });
    expect(clicked).toEqual([{ href: "blob:test", download: "shop-backlog.csv" }]);
    expect(blob!.type).toBe("text/csv;charset=utf-8");
    expect(await blob!.text()).toBe("\ufeffid\r\nSPD-1\r\n");
    expect(document.querySelector("a[download]")).toBeNull();
  });
});

import { describe, expect, it } from "vitest";
import script from "../public/theme.js?raw";
import css from "./style.css?raw";
import { applyTheme, readTheme, saveTheme, storageWorks, type Theme } from "./theme";

// fakeStorage is local storage holding this kept theme, if any.
function fakeStorage(kept?: string): Storage {
  const data = new Map<string, string>(kept === undefined ? [] : [["sprintdown.theme", kept]]);
  return {
    getItem: (k: string) => data.get(k) ?? null,
    setItem: (k: string, v: string) => void data.set(k, v),
    removeItem: (k: string) => void data.delete(k),
  } as Storage;
}
const off = (): Storage => { throw new Error("storage is off"); };
const writesThrow = (): Storage => ({
  getItem: () => null,
  setItem: () => { throw new Error("full"); },
  removeItem: () => { throw new Error("full"); },
}) as unknown as Storage;

describe("readTheme", () => {
  it("is system with nothing kept", () => expect(readTheme(() => fakeStorage())).toBe("system"));
  for (const t of ["light", "dark"] as const) {
    it(`reads ${t}`, () => expect(readTheme(() => fakeStorage(t))).toBe(t));
  }
  it("is system for a value it doesn't know", () => expect(readTheme(() => fakeStorage("sepia"))).toBe("system"));
  it("is system with storage off", () => expect(readTheme(off)).toBe("system"));
});

describe("saveTheme", () => {
  it("keeps light and dark, and forgets for system", () => {
    const s = fakeStorage();
    expect(saveTheme(() => s, "dark")).toBe(true);
    expect(readTheme(() => s)).toBe("dark");
    expect(saveTheme(() => s, "light")).toBe(true);
    expect(readTheme(() => s)).toBe("light");
    expect(saveTheme(() => s, "system")).toBe(true);
    expect(s.getItem("sprintdown.theme")).toBeNull();
  });
  it("says when it can't keep it", () => {
    expect(saveTheme(off, "dark")).toBe(false);
    expect(saveTheme(writesThrow, "dark")).toBe(false);
  });
});

describe("storageWorks", () => {
  it("is true when a write works, and leaves nothing behind", () => {
    const s = fakeStorage();
    expect(storageWorks(() => s)).toBe(true);
    expect(s.getItem("sprintdown.theme.test")).toBeNull();
  });
  it("is false with storage off, or when only reads work", () => {
    expect(storageWorks(off)).toBe(false);
    expect(storageWorks(writesThrow)).toBe(false);
  });
});

describe("applyTheme", () => {
  it("sets data-theme for light and dark, and clears it for system", () => {
    const root = document.createElement("html");
    applyTheme(root, "dark");
    expect(root.dataset.theme).toBe("dark");
    applyTheme(root, "light");
    expect(root.dataset.theme).toBe("light");
    applyTheme(root, "system");
    expect(root.dataset.theme).toBeUndefined();
  });
});

// public/theme.js runs before the bundle, so it can't import readTheme.
describe("public/theme.js", () => {
  function run(storage: () => Storage): string | undefined {
    const root = document.createElement("html");
    const scope = { get localStorage() { return storage(); }, document: { documentElement: root } };
    new Function("scope", `with (scope) { ${script} }`)(scope);
    return root.dataset.theme;
  }

  for (const kept of [undefined, "light", "dark", "system", "sepia"]) {
    it(`agrees with readTheme for ${kept}`, () => {
      const want: Theme = readTheme(() => fakeStorage(kept));
      expect(run(() => fakeStorage(kept))).toBe(want === "system" ? undefined : want);
    });
  }
  it("leaves the system's theme with storage off", () => expect(run(off)).toBeUndefined());
});

describe("the stylesheet", () => {
  const colors = (selector: string) => {
    const at = css.indexOf(selector);
    expect(at, selector).toBeGreaterThan(-1);
    const block = css.slice(at, css.indexOf("}", at));
    return block.match(/--[a-z-]+: #[0-9a-f]+/g)!;
  };

  it("has the same dark colors for the dark choice as for a dark system", () => {
    const chosen = colors(':root[data-theme="dark"]');
    expect(chosen.length).toBeGreaterThan(10);
    expect(colors(':root:not([data-theme="light"])')).toEqual(chosen);
  });

  it("prints in the light colors, whatever the theme", () => {
    const light = colors(":root {");
    expect(light.length).toBeGreaterThan(10);
    expect(colors(":root:root {")).toEqual(light);
    expect(css.indexOf(":root:root {")).toBeGreaterThan(css.indexOf("@media print"));
  });
});

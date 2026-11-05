import { beforeEach, describe, expect, it, vi } from "vitest";
import { takeToken } from "./token";

function fakeLocation(url: string): Location {
  const u = new URL(url);
  return { search: u.search, pathname: u.pathname, hash: u.hash } as Location;
}

describe("takeToken", () => {
  let store: Map<string, string>;
  let storage: Storage;
  let hist: History;

  beforeEach(() => {
    store = new Map();
    storage = {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => void store.set(k, v),
    } as Storage;
    hist = { replaceState: vi.fn() } as unknown as History;
  });

  it("keeps the token from the URL and takes it out of the address bar", () => {
    const token = takeToken(fakeLocation("http://127.0.0.1:8787/?token=abc&x=1#/backlog"), () => storage, hist);
    expect(token).toBe("abc");
    expect(store.get("sprintdown.token")).toBe("abc");
    expect(hist.replaceState).toHaveBeenCalledWith(null, "", "/?x=1#/backlog");
  });

  it("uses the stored token when the URL has none", () => {
    store.set("sprintdown.token", "kept");
    expect(takeToken(fakeLocation("http://127.0.0.1:8787/#/board"), () => storage, hist)).toBe("kept");
    expect(hist.replaceState).not.toHaveBeenCalled();
  });

  it("still uses the URL's token when storage is off", () => {
    const off = () => {
      throw new Error("storage is off");
    };
    expect(takeToken(fakeLocation("http://127.0.0.1:8787/?token=abc"), off, hist)).toBe("abc");
    expect(hist.replaceState).toHaveBeenCalledWith(null, "", "/");
    expect(takeToken(fakeLocation("http://127.0.0.1:8787/"), off, hist)).toBe("");
  });
});

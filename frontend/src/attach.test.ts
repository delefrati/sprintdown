import { describe, expect, it } from "vitest";
import { cleanName, insertLinks, keep, linkFor, shownImage, toBase64 } from "./attach";

const PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13]);
const bytes = (s: string) => new TextEncoder().encode(s);
// base64 is what the browser's own btoa makes of bytes.
const base64 = (b: Uint8Array) => btoa(Array.from(b, (c) => String.fromCharCode(c)).join(""));

describe("attaching files", () => {
  it("cleans a file's name", () => {
    expect(cleanName("build.log")).toBe("build.log");
    expect(cleanName("my shot (1).png")).toBe("my-shot--1-.png");
    expect(cleanName("résumé.pdf")).toBe("r-sum-.pdf");
    expect(cleanName("a_b-c.tar.gz")).toBe("a_b-c.tar.gz");
    const long = cleanName("x".repeat(150) + ".log");
    expect(long).toHaveLength(100);
    expect(long.endsWith("x.log")).toBe(true);
    expect(cleanName("y".repeat(120))).toBe("y".repeat(100));
  });

  it("names a pasted image with no name by its type, and anything else with none file", () => {
    expect(cleanName("", "image/png")).toBe("pasted.png");
    expect(cleanName("", "image/jpeg")).toBe("pasted.jpg");
    expect(cleanName("", "text/plain")).toBe("file");
    expect(cleanName("")).toBe("file");
    expect(cleanName("..")).toBe("file");
  });

  it("shows an image only when its extension and first bytes both say so", () => {
    expect(shownImage("shot.png", PNG)).toBe(true);
    expect(shownImage("shot.PNG", PNG)).toBe(true);
    expect(shownImage("shot.jpg", PNG)).toBe(false);
    expect(shownImage("fake.png", bytes("not a png"))).toBe(false);
    expect(shownImage("a.gif", bytes("GIF89a......"))).toBe(true);
    expect(shownImage("a.webp", bytes("RIFF\0\0\0\0WEBP"))).toBe(true);
    expect(shownImage("a.jpeg", new Uint8Array([0xff, 0xd8, 0xff, 0xe0]))).toBe(true);
    expect(shownImage("logo.svg", bytes("<svg/>"))).toBe(false);
  });

  it("keeps a file at the first 12 hex of its content's SHA-256, under its clean name", async () => {
    const f = await keep(new File(["line 1\n"], "build log.txt", { type: "text/plain" }));
    // printf 'line 1\n' | sha256sum, cut to 12 hex as the server cuts it
    expect(f).toMatchObject({ path: "files/39d031a6c1c1/build-log.txt", name: "build-log.txt", size: 7, image: false });
    const img = await keep(new File([PNG], "", { type: "image/png" }));
    expect(img.name).toBe("pasted.png");
    expect(img.image).toBe(true);
  });

  it("links an image as one, and any other file plainly", () => {
    const f = { path: "files/3f9a1c2b7d4e/shot.png", name: "shot.png", size: 1, blob: new Blob(), image: true };
    expect(linkFor(f)).toBe("![shot.png](files/3f9a1c2b7d4e/shot.png)");
    expect(linkFor({ ...f, path: "files/9b04e7c1aa52/build.log", name: "build.log", image: false })).toBe("[build.log](files/9b04e7c1aa52/build.log)");
  });

  it("puts links at the cursor, in place of what's selected", () => {
    expect(insertLinks("Before after.", 7, 7, ["[a](x)"])).toEqual({ text: "Before [a](x)after.", cursor: 13 });
    expect(insertLinks("Swap THIS out.", 5, 9, ["[a](x)", "[b](y)"])).toEqual({ text: "Swap [a](x)\n[b](y) out.", cursor: 18 });
  });

  it("encodes bytes in base64, in pieces for big files", () => {
    expect(toBase64(bytes("line 1\n"))).toBe("bGluZSAxCg==");
    const big = new Uint8Array(100_000).map((_, i) => i % 251);
    expect(toBase64(big)).toBe(base64(big));
  });
});

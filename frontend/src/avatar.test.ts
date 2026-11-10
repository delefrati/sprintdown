import { describe, expect, it } from "vitest";
import { avatarURL, colour, COLOURS, initials } from "./avatar";

describe("avatars", () => {
  it("takes one or two initials from the handle", () => {
    expect(initials("delefrati")).toBe("D");
    expect(initials("al-lee")).toBe("AL");
    expect(initials("ana_maria.sousa")).toBe("AM");
    expect(initials("élan")).toBe("É");
  });

  it("takes them from a name too, a whole character at a time", () => {
    expect(initials("Alice Smith")).toBe("AS");
    expect(initials("Ana María Sousa")).toBe("AM");
    expect(initials("Zoë")).toBe("Z");
    expect(initials("𝒜da Lu")).toBe("𝒜L");
    expect(initials("  ")).toBe("?");
  });

  it("gives each handle the same colour every time, from a few", () => {
    expect(colour("delefrati")).toBe(colour("delefrati"));
    const seen = new Set(["ana", "bo", "cy", "dee", "ed", "flo", "gus", "hal"].map(colour));
    expect(seen.size).toBeGreaterThan(3);
    for (const c of seen) expect(Number(c.slice(1))).toBeLessThan(COLOURS);
  });

  it("puts the handle in the avatar_url template", () => {
    expect(avatarURL("https://github.com/{owner}.png?size=64", "ana")).toBe("https://github.com/ana.png?size=64");
    expect(avatarURL("https://x.example/{owner}", "a b/c")).toBe("https://x.example/a%20b%2Fc");
    expect(avatarURL(undefined, "ana")).toBe("");
  });
});

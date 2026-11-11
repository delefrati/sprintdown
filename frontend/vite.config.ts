/// <reference types="vitest/config" />
// The page is built into the Go server's embed folder. Templates are compiled
// here, at build time, so the page never needs eval and runs under the
// server's CSP, default-src 'self'. See design.md, Tech.
import { defineConfig, type Plugin } from "vite";
import vue from "@vitejs/plugin-vue";
import { existsSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { devServer } from "./devproxy.ts";

// noInline fails the build, before anything is written, if its HTML has
// anything inline that the CSP would block in the browser: a script, a
// style, an event handler such as onload=, or a javascript: URL.
function noInline(): Plugin {
  return {
    name: "sprintdown:no-inline",
    apply: "build",
    enforce: "post",
    generateBundle(_options, bundle) {
      for (const file of Object.values(bundle)) {
        if (file.type !== "asset" || !file.fileName.endsWith(".html")) continue;
        const html = String(file.source);
        for (const tag of html.match(/<script\b[^>]*>/g) ?? []) {
          if (!/\ssrc=/.test(tag)) this.error(`${file.fileName}: inline script, which the CSP blocks: ${tag}`);
        }
        if (/<style\b|\sstyle=/i.test(html)) this.error(`${file.fileName}: inline style, which the CSP blocks`);
        if (/\son[a-z]+=/i.test(html)) this.error(`${file.fileName}: inline event handler, which the CSP blocks`);
        if (/javascript:/i.test(html)) this.error(`${file.fileName}: javascript: URL, which the CSP blocks`);
      }
    },
  };
}

// modules makes virtual:sprintdown-modules, which imports the page code of the
// modules in SPRINTDOWN_BUILD_MODULES, a comma-separated list that build.sh and
// test.sh set, from src/modules/<name>/index.ts. A module that isn't listed
// isn't imported, so none of its code or text is in the build. See the design's
// modules.md.
function modules(): Plugin {
  const id = "virtual:sprintdown-modules";
  const names = (process.env.SPRINTDOWN_BUILD_MODULES ?? "").split(",").map((s) => s.trim()).filter(Boolean);
  for (const n of names) {
    if (!/^[a-z][a-z0-9-]*$/.test(n)) throw new Error(`SPRINTDOWN_BUILD_MODULES: bad module name ${JSON.stringify(n)}`);
    if (!existsSync(fileURLToPath(new URL(`./src/modules/${n}/index.ts`, import.meta.url)))) {
      throw new Error(`SPRINTDOWN_BUILD_MODULES: module ${n} has no src/modules/${n}/index.ts`);
    }
  }
  return {
    name: "sprintdown:modules",
    resolveId: (source) => (source === id ? "\0" + id : undefined),
    load(loaded) {
      if (loaded !== "\0" + id) return;
      const imports = names.map((n, i) => `import m${i} from "/src/modules/${n}/index.ts";`);
      return imports.join("\n") + `\nexport default [${names.map((_, i) => "m" + i).join(", ")}];\n`;
    },
  };
}

export default defineConfig({
  plugins: [vue(), noInline(), modules()],
  // In the dev loop (dev.sh), /api goes to the sprintdown serve at SPRINTDOWN_API.
  server: process.env.SPRINTDOWN_API ? devServer(process.env.SPRINTDOWN_API) : {},
  build: {
    outDir: "../internal/server/web/dist",
    emptyOutDir: true,
  },
  test: {
    environment: "happy-dom",
    css: { include: /style\.css/ }, // tests ask the real stylesheet what its rules do
  },
});

// @vitest-environment node
import { createServer as createHTTPServer, request, type IncomingHttpHeaders, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { afterAll, beforeAll, beforeEach, describe, expect, it } from "vitest";
import { createServer, type ViteDevServer } from "vite";
import { devServer } from "./devproxy.ts";

// A stand-in for `sprintdown serve`: it records what each request looked like
// when it arrived, and answers with the body it got.
let api: Server;
let apiHost: string;
let seen: { method?: string; url?: string; headers: IncomingHttpHeaders; body: string }[];

let vite: ViteDevServer;
let devPort: number;

beforeAll(async () => {
  api = createHTTPServer((req, res) => {
    let body = "";
    req.on("data", (c) => (body += c));
    req.on("end", () => {
      seen.push({ method: req.method, url: req.url, headers: req.headers, body });
      res.setHeader("Content-Type", "application/json");
      res.end(JSON.stringify({ body }));
    });
  });
  await new Promise<void>((done) => api.listen(0, "127.0.0.1", done));
  apiHost = `127.0.0.1:${(api.address() as AddressInfo).port}`;

  // allowedHosts: true turns off Vite's own Host check, which would otherwise
  // turn away another site's Host first, so devProxy has to hold on its own.
  vite = await createServer({
    configFile: false,
    logLevel: "silent",
    server: { ...devServer(`http://${apiHost}`), host: "127.0.0.1", port: 0, allowedHosts: true, watch: null },
  });
  await vite.listen();
  devPort = (vite.httpServer!.address() as AddressInfo).port;
});

afterAll(async () => {
  await vite.close();
  await new Promise((done) => api.close(done));
});

beforeEach(() => {
  seen = [];
});

// send makes a request to the dev server with exactly these headers. fetch
// won't set Host, so this uses node:http. It answers with the status and the
// response's headers.
function send(
  method: string,
  path: string,
  headers: Record<string, string>,
  body = "",
): Promise<{ status: number; headers: IncomingHttpHeaders }> {
  return new Promise((done, fail) => {
    const req = request({ host: "127.0.0.1", port: devPort, method, path, headers }, (res) => {
      res.resume();
      res.on("end", () => done({ status: res.statusCode ?? 0, headers: res.headers }));
    });
    req.on("error", fail);
    req.end(body);
  });
}

describe("devProxy", () => {
  it("makes a request from the dev page look like one from the server's own page", async () => {
    const { status } = await send(
      "POST",
      "/api/tickets/SPD-1/move",
      {
        Host: `127.0.0.1:${devPort}`,
        Origin: `http://127.0.0.1:${devPort}`,
        "X-Sprintdown-Token": "tok",
        "Content-Type": "application/json",
      },
      '{"field":"status","from":"todo","to":"done"}',
    );
    expect(status).toBe(200);
    expect(seen).toHaveLength(1);
    const got = seen[0]!;
    expect(got.method).toBe("POST");
    expect(got.url).toBe("/api/tickets/SPD-1/move");
    expect(got.headers.host).toBe(apiHost);
    expect(got.headers.origin).toBe(`http://${apiHost}`);
    expect(got.headers["x-sprintdown-token"]).toBe("tok");
    expect(got.body).toBe('{"field":"status","from":"todo","to":"done"}');
  });

  it("takes localhost as the dev server's own address too", async () => {
    await send("GET", "/api/board", { Host: `localhost:${devPort}`, Origin: `http://localhost:${devPort}` });
    expect(seen[0]?.headers.host).toBe(apiHost);
    expect(seen[0]?.headers.origin).toBe(`http://${apiHost}`);
  });

  it("adds no Origin when the browser sent none", async () => {
    await send("GET", "/api/board", { Host: `127.0.0.1:${devPort}`, "X-Sprintdown-Token": "tok" });
    expect(seen[0]?.headers.host).toBe(apiHost);
    expect(seen[0]?.headers.origin).toBeUndefined();
    expect(seen[0]?.headers["x-sprintdown-token"]).toBe("tok");
  });

  it("leaves another site's Origin as it came, for the server to turn away", async () => {
    for (const origin of [
      "http://evil.example",
      `https://127.0.0.1:${devPort}`,
      `127.0.0.1:${devPort}`,
      "http://127.0.0.1:1",
    ]) {
      seen = [];
      await send("GET", "/api/board", { Host: `127.0.0.1:${devPort}`, Origin: origin });
      expect(seen).toHaveLength(1);
      expect(seen[0]?.headers.origin).toBe(origin);
    }
  });

  it("never gives another site's Host the server's", async () => {
    // A DNS rebinding request: another site's name pointing at 127.0.0.1.
    await send("GET", "/api/board", { Host: `evil.example:${devPort}` });
    expect(seen).toHaveLength(1);
    expect(seen[0]?.headers.host).toBe(`evil.example:${devPort}`);
  });

  it("approves no preflight, and leaves it to the server to turn away", async () => {
    // Another page on localhost, such as another dev server, asking to send
    // the token header.
    const res = await send("OPTIONS", "/api/board", {
      Host: `127.0.0.1:${devPort}`,
      Origin: "http://localhost:3000",
      "Access-Control-Request-Method": "GET",
      "Access-Control-Request-Headers": "x-sprintdown-token",
    });
    expect(res.headers["access-control-allow-origin"]).toBeUndefined();
    expect(res.headers["access-control-allow-headers"]).toBeUndefined();
    expect(seen).toHaveLength(1);
    expect(seen[0]?.method).toBe("OPTIONS");
    expect(seen[0]?.headers.origin).toBe("http://localhost:3000");
  });

  it("leaves the page itself to Vite", async () => {
    await send("GET", "/", { Host: `127.0.0.1:${devPort}` });
    expect(seen).toHaveLength(0);
  });
});

// The dev loop (dev.sh): Vite's dev server serves the page with hot reload and
// forwards /api to a running `sprintdown serve`, set by SPRINTDOWN_API. devServer
// is the dev server's options for that.
//
// That server answers only requests for its own address that come from its own
// page (see design.md, Security). So the forwarding makes a request from the
// dev page look like one from the real page: when the request is for the dev
// server's own address, as 127.0.0.1 or localhost on its port, Host becomes the
// Go server's, and so does Origin when the browser sent one. Any other Host or
// Origin goes through as it came, and the Go server turns it away just as it
// would without the dev server. The page sends the token in its header, as it
// always does, and that passes through untouched.
//
// CORS is off, so the dev server approves no preflight. Vite's default would
// approve one from any page on localhost, such as another dev server, and let
// it send the token header. Off, the preflight goes on to the Go server, which
// turns it away as it would without the dev server. The dev page needs no
// CORS, since it calls its own origin.
import type { ServerOptions } from "vite";

export function devServer(api: string): ServerOptions {
  const target = new URL(api);
  return {
    cors: false,
    proxy: {
      "/api": {
        target: target.origin,
        configure(proxy) {
          proxy.on("proxyReq", (proxyReq, req) => {
            // The dev server's own address, as the Go server's guard has its own:
            // 127.0.0.1 or localhost on the port the request came in on.
            const port = req.socket.localPort;
            const own = [`127.0.0.1:${port}`, `localhost:${port}`];
            if (own.includes((req.headers.host ?? "").toLowerCase())) proxyReq.setHeader("host", target.host);
            const origin = req.headers.origin;
            if (origin !== undefined && own.some((host) => origin === "http://" + host)) {
              proxyReq.setHeader("origin", target.origin);
            }
          });
        },
      },
    },
  };
}

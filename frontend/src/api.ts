import { token } from "./token";

const TOKEN_HEADER = "X-Sprintdown-Token";

// api calls the server with the token every API call must carry.
export function api(path: string, init: RequestInit & { headers?: Record<string, string> } = {}): Promise<Response> {
  return fetch(path, { ...init, headers: { ...init.headers, [TOKEN_HEADER]: token } });
}

// post sends body as JSON.
export function post(path: string, body: unknown): Promise<Response> {
  return api(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
}

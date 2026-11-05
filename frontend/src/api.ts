import { token } from "./token";

const TOKEN_HEADER = "X-Sprintdown-Token";

// api calls the server with the token every API call must carry.
export function api(path: string, headers: Record<string, string> = {}): Promise<Response> {
  return fetch(path, { headers: { ...headers, [TOKEN_HEADER]: token } });
}

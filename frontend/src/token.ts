// The startup token comes in the URL that `sprintdown serve` prints. Keep it so
// reloads and new tabs work, and take it out of the address bar so it isn't
// bookmarked or shared by accident. A restart makes a new one.

const TOKEN_KEY = "sprintdown.token";

// takeToken returns the token from the URL, or else the stored one. storage is
// a function because just reading localStorage can throw when storage is off.
export function takeToken(loc: Location, storage: () => Storage, hist: History): string {
  const params = new URLSearchParams(loc.search);
  const fromURL = params.get("token");
  try {
    if (fromURL) storage().setItem(TOKEN_KEY, fromURL);
    else return storage().getItem(TOKEN_KEY) || "";
  } catch {
    // Storage is off; the token from the URL still works for this page.
  }
  if (fromURL) {
    params.delete("token");
    hist.replaceState(null, "", loc.pathname + (params.size ? "?" + params : "") + loc.hash);
  }
  return fromURL || "";
}

// token is read once, when the page loads, before the router reads the URL.
export const token = takeToken(location, () => localStorage, history);

// The theme is the Settings page's choice of system, light or dark. It's kept in
// this browser's local storage, as the token is, so it never reaches the repo, and
// each board has its own, since each is on its own port. public/theme.js puts it on
// the page before the first paint.

export type Theme = "system" | "light" | "dark";

export const THEMES: { value: Theme; label: string }[] = [
  { value: "system", label: "System" },
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
];

const THEME_KEY = "sprintdown.theme";

// readTheme is the kept choice: system when there's none, when it's not one this
// page knows, or when storage is off. storage is a function because just reading
// localStorage can throw when storage is off.
export function readTheme(storage: () => Storage): Theme {
  try {
    const kept = storage().getItem(THEME_KEY);
    return kept === "light" || kept === "dark" ? kept : "system";
  } catch {
    return "system";
  }
}

// saveTheme keeps the choice, and says whether it could.
export function saveTheme(storage: () => Storage, theme: Theme): boolean {
  try {
    if (theme === "system") storage().removeItem(THEME_KEY);
    else storage().setItem(THEME_KEY, theme);
    return true;
  } catch {
    return false;
  }
}

// storageWorks says whether a choice would be kept. Some browsers can read storage
// and throw only on a write.
export function storageWorks(storage: () => Storage): boolean {
  try {
    const s = storage();
    s.setItem(THEME_KEY + ".test", "1");
    s.removeItem(THEME_KEY + ".test");
    return true;
  } catch {
    return false;
  }
}

// applyTheme shows the choice at once, on every page and on native controls. With
// no data-theme the stylesheet follows the system.
export function applyTheme(root: HTMLElement, theme: Theme): void {
  if (theme === "system") delete root.dataset.theme;
  else root.dataset.theme = theme;
}

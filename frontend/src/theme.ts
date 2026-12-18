export const themes = ["system", "dark", "light"] as const;
export type Theme = (typeof themes)[number];

const storageKey = "bf-theme";

export function storedTheme(): Theme {
  const value = localStorage.getItem(storageKey);
  return value === "dark" || value === "light" ? value : "system";
}

/** Stores the choice and applies it; public/theme.js applies it on load. */
export function applyTheme(theme: Theme) {
  if (theme === "system") {
    localStorage.removeItem(storageKey);
    delete document.documentElement.dataset.theme;
  } else {
    localStorage.setItem(storageKey, theme);
    document.documentElement.dataset.theme = theme;
  }
}

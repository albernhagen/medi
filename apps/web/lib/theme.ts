// Light or dark theme (design.md, Colour). The app follows the system setting until the person
// picks one with the theme switch; that choice is kept in the browser's localStorage only.

export type Theme = "light" | "dark";

/** The localStorage key holding the person's choice. */
export const THEME_KEY = "medi-theme";

/**
 * The page background per theme (--ground in globals.css), for the places that can't read CSS: the
 * app manifest and the browser's own bars. manifest.test.ts checks they stay equal.
 */
export const GROUND: Record<Theme, string> = { light: "#ffffff", dark: "#0c0d0e" };

/** A stored value as a theme, or null for anything else (nothing stored, or a stale value). */
export function parseTheme(value: unknown): Theme | null {
  return value === "light" || value === "dark" ? value : null;
}

/** The stored choice wins; without one, the system setting decides. */
export function resolveTheme(stored: Theme | null, systemDark: boolean): Theme {
  return stored ?? (systemDark ? "dark" : "light");
}

/**
 * Runs in <head> before the page paints, so a stored choice shows without a flash of the other
 * theme. It sets `data-theme` on <html>, which globals.css reads. Storage can throw (blocked
 * cookies, private mode); then the system setting applies.
 */
export const THEME_SCRIPT = `try{var t=localStorage.getItem(${JSON.stringify(THEME_KEY)});if(t==="light"||t==="dark")document.documentElement.dataset.theme=t}catch(e){}`;

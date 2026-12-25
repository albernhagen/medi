// The navigation items that lead somewhere today. design.md (Components, Navigation) has four:
// Avalanche and Discussion join when the live page gets those sections, so no item opens a page
// without what it names. Areas goes to the home page, where a point is chosen.

export type NavKey = "forecast" | "areas";

export interface NavItem {
  key: NavKey;
  label: string;
  href: string;
}

export const NAV_ITEMS: readonly NavItem[] = [
  { key: "forecast", label: "Forecast", href: "/forecast" },
  { key: "areas", label: "Areas", href: "/" },
];

/** The item to mark as current for a page path, or null when no item stands for that page. */
export function currentNavItem(pathname: string | null): NavKey | null {
  const path = (pathname ?? "").replace(/\/+$/, "") || "/";
  if (path === "/forecast") return "forecast";
  if (path === "/") return "areas";
  return null;
}

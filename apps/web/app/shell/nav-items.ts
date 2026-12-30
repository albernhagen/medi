// The navigation items: page links only, the same on every page (MEDI-431). Jumps within a
// forecast live in its "On this page" row (forecast/page-sections.ts).

export type NavKey = "forecast" | "areas";

export interface NavItem {
  key: NavKey;
  label: string;
  href: string;
}

export const NAV_ITEMS: readonly NavItem[] = [
  { key: "forecast", label: "Forecast", href: "/forecast" },
  { key: "areas", label: "Areas", href: "/areas" },
];

/** The item to mark as current for a page path, or null when no item stands for that page. */
export function currentNavItem(pathname: string | null): NavKey | null {
  const path = (pathname ?? "").replace(/\/+$/, "") || "/";
  if (path === "/forecast") return "forecast";
  if (path === "/areas" || path === "/areas-table") return "areas";
  return null;
}

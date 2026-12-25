// The four navigation items (design.md, Components, Navigation). Only the home page and the live
// forecast exist. The live page has no avalanche or discussion section yet (M4 and the discussion
// ticket add them), so those items go to the forecast page for now, and Areas goes to the home page,
// where a point is chosen today. New pages replace these links later.

export type NavKey = "forecast" | "avalanche" | "discussion" | "areas";

export interface NavItem {
  key: NavKey;
  label: string;
  href: string;
}

export const NAV_ITEMS: readonly NavItem[] = [
  { key: "forecast", label: "Forecast", href: "/forecast" },
  { key: "avalanche", label: "Avalanche", href: "/forecast" },
  { key: "discussion", label: "Discussion", href: "/forecast" },
  { key: "areas", label: "Areas", href: "/" },
];

/** The item to mark as current for a page path, or null when no item stands for that page. */
export function currentNavItem(pathname: string | null): NavKey | null {
  const path = (pathname ?? "").replace(/\/+$/, "") || "/";
  if (path === "/forecast") return "forecast";
  if (path === "/") return "areas";
  return null;
}

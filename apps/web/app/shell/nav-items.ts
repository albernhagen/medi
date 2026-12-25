// The four navigation items (design.md, Components, Navigation). Only the lookup page and the
// forecast mock exist, so the items are anchors to the area sections on the forecast page, and
// Areas goes to the lookup page, where a point is chosen today. New pages replace these links later.

export type NavKey = "forecast" | "avalanche" | "discussion" | "areas";

export interface NavItem {
  key: NavKey;
  label: string;
  href: string;
}

export const NAV_ITEMS: readonly NavItem[] = [
  { key: "forecast", label: "Forecast", href: "/forecast" },
  { key: "avalanche", label: "Avalanche", href: "/forecast#danger-heading" },
  { key: "discussion", label: "Discussion", href: "/forecast#discussion-heading" },
  { key: "areas", label: "Areas", href: "/" },
];

/** The item to mark as current for a page path, or null when no item stands for that page. */
export function currentNavItem(pathname: string | null): NavKey | null {
  const path = (pathname ?? "").replace(/\/+$/, "") || "/";
  if (path === "/forecast") return "forecast";
  if (path === "/") return "areas";
  return null;
}

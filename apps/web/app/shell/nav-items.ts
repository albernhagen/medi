// The navigation items that lead somewhere today. design.md (Components, Navigation) has four:
// Avalanche joins when the live page gets that section, so no item opens a page without what it
// names. Discussion shows only while the page in view has the discussion section (MEDI-90). Areas
// goes to the home page, where a point is chosen.

export type NavKey = "forecast" | "discussion" | "areas";

export interface NavItem {
  key: NavKey;
  label: string;
  href: string;
}

export const NAV_ITEMS: readonly NavItem[] = [
  { key: "forecast", label: "Forecast", href: "/forecast" },
  { key: "areas", label: "Areas", href: "/" },
];

/** Opens the discussion section on the page in view, so the point in the address stays. */
export const DISCUSSION_ITEM: NavItem = {
  key: "discussion",
  label: "Discussion",
  href: "#discussion",
};

/** The items in design.md's order, with Discussion only when the page has that section. */
export function navItems(hasDiscussion: boolean): readonly NavItem[] {
  return hasDiscussion ? [NAV_ITEMS[0]!, DISCUSSION_ITEM, ...NAV_ITEMS.slice(1)] : NAV_ITEMS;
}

/** The item to mark as current for a page path, or null when no item stands for that page. */
export function currentNavItem(pathname: string | null): NavKey | null {
  const path = (pathname ?? "").replace(/\/+$/, "") || "/";
  if (path === "/forecast") return "forecast";
  if (path === "/") return "areas";
  return null;
}

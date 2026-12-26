// The navigation items that lead somewhere today. design.md (Components, Navigation) has four.
// Avalanche and Discussion show only while the page in view has that section (MEDI-102, MEDI-90),
// so no item opens a page without what it names. Areas opens the dashboard of saved areas
// (MEDI-97).

export type NavKey = "forecast" | "avalanche" | "discussion" | "areas";

export interface NavItem {
  key: NavKey;
  label: string;
  href: string;
}

export const NAV_ITEMS: readonly NavItem[] = [
  { key: "forecast", label: "Forecast", href: "/forecast" },
  { key: "areas", label: "Areas", href: "/areas" },
];

/** Opens the avalanche section on the page in view, so the point in the address stays. */
export const AVALANCHE_ITEM: NavItem = {
  key: "avalanche",
  label: "Avalanche",
  href: "#avalanche",
};

/** Opens the discussion section on the page in view, so the point in the address stays. */
export const DISCUSSION_ITEM: NavItem = {
  key: "discussion",
  label: "Discussion",
  href: "#discussion",
};

/** The items in design.md's order, with Avalanche and Discussion only when the page has them. */
export function navItems(hasDiscussion: boolean, hasAvalanche = false): readonly NavItem[] {
  if (!hasDiscussion && !hasAvalanche) return NAV_ITEMS;
  return [
    NAV_ITEMS[0]!,
    ...(hasAvalanche ? [AVALANCHE_ITEM] : []),
    ...(hasDiscussion ? [DISCUSSION_ITEM] : []),
    ...NAV_ITEMS.slice(1),
  ];
}

/** The item to mark as current for a page path, or null when no item stands for that page. */
export function currentNavItem(pathname: string | null): NavKey | null {
  const path = (pathname ?? "").replace(/\/+$/, "") || "/";
  if (path === "/forecast") return "forecast";
  if (path === "/areas") return "areas";
  return null;
}

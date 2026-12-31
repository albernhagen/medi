// The navigation items: page links only, the same on every page (MEDI-431). Jumps within a
// forecast live in its sub nav (forecast/page-sections.ts).
import { ADMIN_PATH } from "../admin/admin";

export type NavKey = "forecast" | "areas" | "alerts" | "admin";

export interface NavItem {
  key: NavKey;
  label: string;
  href: string;
}

export const NAV_ITEMS: readonly NavItem[] = [
  { key: "forecast", label: "Forecast", href: "/forecast" },
  { key: "areas", label: "Areas", href: "/areas" },
  // What Medi tells you about each area, by email or phone (MEDI-585).
  { key: "alerts", label: "Alerts", href: "/notifications" },
];

/** The owner's extra item, always the last one (MEDI-639). */
export const ADMIN_ITEM: NavItem = { key: "admin", label: "Admin", href: ADMIN_PATH };

/** Cookie holding what this browser knows about the account's last navigation item (nav-slot.ts). */
export const NAV_SLOT_COOKIE = "medi_nav_slot";

/** The item to mark as current for a page path, or null when no item stands for that page. */
export function currentNavItem(pathname: string | null): NavKey | null {
  const path = (pathname ?? "").replace(/\/+$/, "") || "/";
  if (path === "/forecast") return "forecast";
  if (path === "/areas" || path === "/areas-table") return "areas";
  if (path === "/notifications") return "alerts";
  if (path === ADMIN_PATH) return "admin";
  return null;
}

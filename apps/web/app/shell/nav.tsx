"use client";

import { usePathname } from "next/navigation";
import { useEffect, type ReactNode } from "react";
import {
  ADMIN_ITEM,
  currentNavItem,
  NAV_ITEMS,
  NAV_SLOT_COOKIE,
  type NavItem,
  type NavKey,
} from "./nav-items";

/** Line icons drawn in the text colour; the label beside each one carries the meaning. */
function NavIcon({ name }: { name: NavKey }) {
  const paths: Record<NavKey, string> = {
    // A snowflake.
    forecast: "M12 3v18M4.2 7.5l15.6 9M4.2 16.5l15.6-9M9.5 4.5 12 7l2.5-2.5M9.5 19.5 12 17l2.5 2.5",
    // A map pin.
    areas:
      "M12 21s-6-6.2-6-11a6 6 0 0 1 12 0c0 4.8-6 11-6 11Zm0-8.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5Z",
    // A bell.
    alerts: "M6 16.5V11a6 6 0 0 1 12 0v5.5l1.5 2h-15l1.5-2ZM12 5V3.5M10 21a2.2 2.2 0 0 0 4 0",
    // A shield.
    admin: "M12 3l7 3v5c0 4.6-2.9 8.4-7 10-4.1-1.6-7-5.4-7-10V6l7-3Z",
  };
  return (
    <svg className="nav-icon" viewBox="0 0 24 24" width="24" height="24" aria-hidden="true">
      <path d={paths[name]} />
    </svg>
  );
}

function NavLink({
  item,
  current,
  className,
}: {
  item: NavItem;
  current: boolean;
  className?: string;
}) {
  return (
    <li className={className}>
      <a href={item.href} aria-current={current ? "page" : undefined}>
        <NavIcon name={item.key} />
        <span>{item.label}</span>
      </a>
    </li>
  );
}

/**
 * Keeps the server's answer about this account in the browser (nav-slot.ts). A cookie that already
 * says it is left alone: Safari keeps one written by a script for only 7 days, and the sign-in's own
 * would be cut to that.
 */
function useRemember(mark: string | null) {
  useEffect(() => {
    if (!mark || document.cookie?.includes(`${NAV_SLOT_COOKIE}=${mark}`)) return;
    document.cookie = `${NAV_SLOT_COOKIE}=${mark}; Path=/; Max-Age=31536000; SameSite=Lax; Secure`;
  }, [mark]);
}

/** The owner's Admin item (MEDI-639), which the server renders only for the owner. */
export function AdminNavItem({ remember }: { remember: string | null }) {
  const current = currentNavItem(usePathname()) === ADMIN_ITEM.key;
  useRemember(remember);
  return <NavLink item={ADMIN_ITEM} current={current} className="nav-admin" />;
}

/** Empty room after the last item, the size of one, so nothing moves when an item arrives there. */
export function NavSlot({ remember }: { remember: string | null }) {
  useRemember(remember);
  return <li className="nav-slot" aria-hidden="true" />;
}

/**
 * `last` is what the server streams in after the items: the owner's item or its empty room. Next.js
 * writes a client component's prop names into the page's HTML, so this one must not name the item.
 */
export function NavView({ current, last }: { current: NavKey | null; last?: ReactNode }) {
  return (
    <nav className="shell-nav" aria-label="Main">
      <ul>
        {NAV_ITEMS.map((item) => (
          <NavLink key={item.key} item={item} current={item.key === current} />
        ))}
        {last}
      </ul>
    </nav>
  );
}

export function Nav({ last }: { last?: ReactNode }) {
  return <NavView current={currentNavItem(usePathname())} last={last} />;
}

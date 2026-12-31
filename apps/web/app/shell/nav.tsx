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
 * The owner's Admin item (MEDI-639), which the server renders only for the owner. Once shown, the
 * browser remembers it for this account (`remember`), so later pages keep its room from the start.
 */
export function AdminNavItem({ remember }: { remember: string | null }) {
  const current = currentNavItem(usePathname()) === ADMIN_ITEM.key;
  useEffect(() => {
    if (!remember) return;
    document.cookie = `${NAV_SLOT_COOKIE}=${remember}; Path=/; Max-Age=31536000; SameSite=Lax; Secure`;
  }, [remember]);
  return <NavLink item={ADMIN_ITEM} current={current} className="nav-admin" />;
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

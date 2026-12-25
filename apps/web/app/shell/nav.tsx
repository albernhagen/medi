"use client";

import { usePathname } from "next/navigation";
import { currentNavItem, NAV_ITEMS, type NavKey } from "./nav-items";

/** Line icons drawn in the text colour; the label beside each one carries the meaning. */
function NavIcon({ name }: { name: NavKey }) {
  const paths: Record<NavKey, string> = {
    // A snowflake.
    forecast: "M12 3v18M4.2 7.5l15.6 9M4.2 16.5l15.6-9M9.5 4.5 12 7l2.5-2.5M9.5 19.5 12 17l2.5 2.5",
    // A mountain.
    avalanche: "M2 20 9 7l4 7 3-4 6 10Z",
    // Lines of text.
    discussion: "M4 6h16M4 10h16M4 14h16M4 18h10",
    // A map pin.
    areas:
      "M12 21s-6-6.2-6-11a6 6 0 0 1 12 0c0 4.8-6 11-6 11Zm0-8.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5Z",
  };
  return (
    <svg className="nav-icon" viewBox="0 0 24 24" width="24" height="24" aria-hidden="true">
      <path d={paths[name]} />
    </svg>
  );
}

export function NavView({ current }: { current: NavKey | null }) {
  return (
    <nav className="shell-nav" aria-label="Main">
      <ul>
        {NAV_ITEMS.map((item) => (
          <li key={item.key}>
            <a href={item.href} aria-current={item.key === current ? "page" : undefined}>
              <NavIcon name={item.key} />
              <span>{item.label}</span>
            </a>
          </li>
        ))}
      </ul>
    </nav>
  );
}

export function Nav() {
  return <NavView current={currentNavItem(usePathname())} />;
}

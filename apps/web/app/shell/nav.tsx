"use client";

import { usePathname } from "next/navigation";
import { useEffect, useState } from "react";
import {
  AVALANCHE_ITEM,
  currentNavItem,
  DISCUSSION_ITEM,
  navItems,
  type NavKey,
} from "./nav-items";

/** Line icons drawn in the text colour; the label beside each one carries the meaning. */
function NavIcon({ name }: { name: NavKey }) {
  const paths: Record<NavKey, string> = {
    // A snowflake.
    forecast: "M12 3v18M4.2 7.5l15.6 9M4.2 16.5l15.6-9M9.5 4.5 12 7l2.5-2.5M9.5 19.5 12 17l2.5 2.5",
    // A mountain.
    avalanche: "M2 20 9.5 6l4 7.5 2.5-4L22 20ZM7.6 9.6l1.9 1.9 1.9-1.9",
    // Lines of text.
    discussion: "M5 6h14M5 10h14M5 14h14M5 18h9",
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

export function NavView({
  current,
  hasDiscussion = false,
  hasAvalanche = false,
}: {
  current: NavKey | null;
  hasDiscussion?: boolean;
  hasAvalanche?: boolean;
}) {
  return (
    <nav className="shell-nav" aria-label="Main">
      <ul>
        {navItems(hasDiscussion, hasAvalanche).map((item) => (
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

/**
 * Whether the page in view has an element with this id. The discussion and avalanche sections
 * stream in after the rest of the page, so this keeps watching the page as it changes.
 */
function useHasElement(id: string, pathname: string | null): boolean {
  const [has, setHas] = useState(false);
  useEffect(() => {
    const check = () => setHas(document.getElementById(id) !== null);
    check();
    const observer = new MutationObserver(check);
    observer.observe(document.body, { childList: true, subtree: true });
    return () => observer.disconnect();
  }, [id, pathname]);
  return has;
}

export function Nav() {
  const pathname = usePathname();
  const hasDiscussion = useHasElement(DISCUSSION_ITEM.href.slice(1), pathname);
  const hasAvalanche = useHasElement(AVALANCHE_ITEM.href.slice(1), pathname);
  return (
    <NavView
      current={currentNavItem(pathname)}
      hasDiscussion={hasDiscussion}
      hasAvalanche={hasAvalanche}
    />
  );
}

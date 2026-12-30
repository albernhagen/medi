"use client";

import { useEffect, useState } from "react";
import { PAGE_SECTIONS, type PageSection } from "./page-sections";

/** The row's markup for the sections given. Nothing renders when there are none. */
export function OnThisPageView({ sections }: { sections: readonly PageSection[] }) {
  if (sections.length === 0) return null;
  return (
    <nav className="on-this-page" aria-label="On this page">
      <ul>
        {sections.map((section) => (
          <li key={section.id}>
            <a href={`#${section.id}`}>{section.label}</a>
          </li>
        ))}
      </ul>
    </nav>
  );
}

/** The sections whose element the page has, in page order. `has` answers for one id. */
export function presentSections(has: (id: string) => boolean): readonly PageSection[] {
  return PAGE_SECTIONS.filter((s) => has(s.id));
}

/** Keeps the old list when nothing changed, so a page change that adds no section doesn't re-render. */
export function keepIfSame(
  last: readonly PageSection[],
  next: readonly PageSection[],
): readonly PageSection[] {
  return last.length === next.length && last.every((s, i) => s.id === next[i]!.id) ? last : next;
}

/**
 * Links to the sections the page has. Some sections stream in after the rest of the page, so this
 * keeps watching the page as it changes.
 */
export function OnThisPage() {
  const [present, setPresent] = useState<readonly PageSection[]>([]);
  useEffect(() => {
    const check = () => {
      const next = presentSections((id) => document.getElementById(id) !== null);
      setPresent((last) => keepIfSame(last, next));
    };
    check();
    const observer = new MutationObserver(check);
    observer.observe(document.body, { childList: true, subtree: true });
    return () => observer.disconnect();
  }, []);
  return <OnThisPageView sections={present} />;
}

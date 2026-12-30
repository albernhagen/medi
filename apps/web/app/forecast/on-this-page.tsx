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

/**
 * Links to the sections the page has. Some sections stream in after the rest of the page, so this
 * keeps watching the page as it changes.
 */
export function OnThisPage() {
  const [present, setPresent] = useState<readonly PageSection[]>([]);
  useEffect(() => {
    const check = () => {
      const next = PAGE_SECTIONS.filter((s) => document.getElementById(s.id) !== null);
      setPresent((last) =>
        last.length === next.length && last.every((s, i) => s.id === next[i]!.id) ? last : next,
      );
    };
    check();
    const observer = new MutationObserver(check);
    observer.observe(document.body, { childList: true, subtree: true });
    return () => observer.disconnect();
  }, []);
  return <OnThisPageView sections={present} />;
}

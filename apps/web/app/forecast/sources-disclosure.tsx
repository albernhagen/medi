"use client";

// The footer's Sources, closed until they are asked for (MEDI-706): a native disclosure, so it opens
// without JavaScript. An address with #sources opens it.
import { useEffect, useRef, type ReactNode } from "react";

export function SourcesDisclosure({ children }: { children: ReactNode }) {
  const details = useRef<HTMLDetailsElement>(null);
  useEffect(() => {
    const open = () => {
      if (window.location.hash !== "#sources" || !details.current) return;
      details.current.open = true;
      details.current.scrollIntoView({ block: "start" });
    };
    open();
    window.addEventListener("hashchange", open);
    return () => window.removeEventListener("hashchange", open);
  }, []);
  return (
    <details ref={details} className="sources-more">
      <summary>
        <h2 id="sources-heading">Sources</h2>
      </summary>
      <div className="sources-body">{children}</div>
    </details>
  );
}

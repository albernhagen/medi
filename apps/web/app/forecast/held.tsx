import type { ReactNode } from "react";

/**
 * Text that changes, in a block that never changes height (MEDI-620). The longest texts it can hold
 * lie under it, unseen by everyone, screen readers too, so at every width the block has the lines
 * the longest one takes, also with nothing to say. With none, the text never changes.
 */
export function Held({ longest, children }: { longest: readonly string[]; children: ReactNode }) {
  if (longest.length === 0) return <>{children}</>;
  return (
    <span className="held">
      <span className="held-now">{children}</span>
      {longest.map((text) => (
        <span key={text} className="held-longest" data-text={text} aria-hidden="true" />
      ))}
    </span>
  );
}

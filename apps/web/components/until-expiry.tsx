// Marks what must go when the avalanche forecast's valid time passes, for the copy of the page the
// installed app keeps (MEDI-651, lib/kept-pages.ts, public/sw.js). It changes nothing on a live page:
// the server decides there. `after` is the sentence that takes its place; "" leaves nothing.
import type { ReactNode } from "react";

/** In place of an unknown valid time: a kept page then never shows the part. */
const NEVER_VALID = "1970-01-01T00:00:00Z";

/** The marks, for an element that already holds just what must go. */
export function expiryMarks(until: string | null | undefined, after = "") {
  return { "data-valid-until": until ?? NEVER_VALID, "data-after-expiry": after };
}

/** The same around several elements, with no box of its own (globals.css). Not for inside a <p>. */
export function UntilExpiry({
  until,
  after,
  children,
}: {
  until: string | null | undefined;
  after?: string;
  children: ReactNode;
}) {
  return (
    <div className="until-expiry" {...expiryMarks(until, after)}>
      {children}
    </div>
  );
}

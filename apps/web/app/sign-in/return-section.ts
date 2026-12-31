// The return path's section rule (MEDI-547). The browser runs it, so it sits apart from session.ts,
// whose use of Buffer would put Node's polyfill into the page's scripts.

/** The longest return path kept; a forecast address is well under 200 characters. */
export const MAX_RETURN_PATH_LENGTH = 512;

/** The forecast page's sections a link into Medi may name: the daily email's two (MEDI-472). */
const RETURN_SECTIONS: ReadonlySet<string> = new Set(["#avalanche", "#discussion"]);

/**
 * The return path with the section from the sign-in page's own address: the server never sees it,
 * so the browser adds it. `next` is what returnPath (session.ts) let through. Only a forecast
 * address without a section takes one, and only within the length limit; anything else is `next`
 * as the server sent it.
 */
export function withSection(next: string, hash: string): string {
  if (!RETURN_SECTIONS.has(hash) || !next.startsWith("/forecast?") || next.includes("#")) {
    return next;
  }
  const full = `${next}${hash}`;
  return full.length > MAX_RETURN_PATH_LENGTH ? next : full;
}

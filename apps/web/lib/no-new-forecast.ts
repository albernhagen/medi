// The words Medi shows in place of an expired forecast. "Expired" alone read as if Medi were broken
// (Andy, 2026-12-30): the center simply hasn't posted a new one, so say that and the day of the last.
// The API's avalanche.NoNewForecast writes the same sentence for the daily email.

/**
 * The calendar day of a time in a zone, the device's own unless one is given: YYYY-MM-DD, or "" when
 * the time or the zone is no good.
 */
export function dayIn(iso: string, zone?: string): string {
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return "";
  try {
    // en-CA writes dates as YYYY-MM-DD.
    return new Intl.DateTimeFormat("en-CA", {
      ...(zone ? { timeZone: zone } : {}),
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
    }).format(at);
  } catch {
    return "";
  }
}

/** "Mon, Dec 28" for 2026-12-28, or "" for anything else. */
function dayWords(day: string): string {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(day)) return "";
  const at = new Date(`${day}T12:00:00Z`);
  if (Number.isNaN(at.getTime())) return "";
  return new Intl.DateTimeFormat("en-US", {
    weekday: "short",
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  }).format(at);
}

/**
 * "No new avalanche forecast since Mon, Dec 28", with no full stop so a sentence can go on. `day` is
 * the day the last one was published, YYYY-MM-DD in the area's time zone; without one, "yet".
 * `what` names the thing: the avalanche forecast, or CAIC's discussion.
 */
export function noNewSince(day: string, what = "avalanche forecast"): string {
  const words = dayWords(day);
  return words ? `No new ${what} since ${words}` : `No new ${what} yet`;
}

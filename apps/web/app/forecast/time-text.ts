// How the area page writes a time, in words. No React and no clock; apart from view.ts so that a small
// client component can use freshness.ts without the whole page's view.

/** The zone if the runtime knows it, else UTC, so an odd value from the API can't break the page. */
export function knownZone(zone: string): string {
  try {
    new Intl.DateTimeFormat("en-US", { timeZone: zone });
    return zone;
  } catch {
    return "UTC";
  }
}

/** "Thu, Feb 19, 4:30 PM MST", in the given zone so the server's own zone can't change it. */
export function formatTime(iso: string, zone: string): string {
  return new Intl.DateTimeFormat("en-US", {
    weekday: "short",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
    timeZone: knownZone(zone),
    timeZoneName: "short",
  }).format(new Date(iso));
}

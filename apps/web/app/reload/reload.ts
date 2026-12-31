// Domain: when the Areas and forecast pages load their data again, and how they word its age
// (MEDI-647). An installed app has no reload button and phones keep its page alive for days, so a
// page that comes back to the front with old data loads it again once. Plain functions; the
// component (data-age.tsx) reads the browser and passes everything in.

/** Data older than this is loaded again when its page is shown again. */
export const STALE_AFTER_MS = 15 * 60 * 1000;

/**
 * How long to wait before asking again whether Medi can be reached, after each try that failed. A
 * phone that just woke may say it is online before it is, and then no event says when it really is.
 */
const RETRY_AFTER_MS = [2_000, 5_000, 10_000, 20_000, 30_000];

/** The wait after this many failed tries in a row, or null to stop trying. */
export function retryAfterMs(failures: number): number | null {
  return RETRY_AFTER_MS[failures - 1] ?? null;
}

export interface ReloadAsk {
  /**
   * The page was shown again, the connection came back, it is time to try again to reach Medi, or
   * the user pressed Refresh.
   */
  why: "shown" | "online" | "retry" | "pressed";
  /** How long ago the page's data was loaded; not a number when that is unknown. */
  ageMs: number;
  /** The page is in view. */
  visible: boolean;
  online: boolean;
  /** A form or sheet the user types in is open. */
  formOpen: boolean;
  /** A reload has started and its data isn't on the page yet. */
  running: boolean;
  /** An earlier ask found no connection to Medi, and the page hasn't been hidden since. */
  waiting: boolean;
}

/**
 * "reload" starts one reload. "wait" leaves the page as it is until the connection is back.
 * "form" and "keep" do nothing; "form" says an open form is the reason.
 */
export type ReloadAnswer = "reload" | "wait" | "form" | "keep";

export function answerReload(ask: ReloadAsk): ReloadAnswer {
  if (!ask.visible || ask.running) return "keep";
  if (ask.why === "shown" && !(ask.ageMs > STALE_AFTER_MS)) return "keep";
  if ((ask.why === "online" || ask.why === "retry") && !ask.waiting) return "keep";
  if (ask.formOpen) return "form";
  return ask.online ? "reload" : "wait";
}

/** The viewer's clock: the time now and their time zone (the browser's own when left out). */
export interface ViewerClock {
  now: Date;
  timeZone?: string;
}

/** The calendar date as a count of days, so two dates can be compared in one time zone. */
function dayNumber(date: Date, zone: { timeZone?: string }): number {
  const parts = new Intl.DateTimeFormat("en-US", {
    year: "numeric",
    month: "numeric",
    day: "numeric",
    ...zone,
  }).formatToParts(date);
  const part = (type: string) => Number(parts.find((p) => p.type === type)?.value);
  return Date.UTC(part("year"), part("month") - 1, part("day")) / 86_400_000;
}

/**
 * When the data was loaded, as the viewer would say it: "6:55 AM" today, "yesterday 6:55 PM", and
 * "Mon, Dec 28, 6:55 PM" before that. The server doesn't know the viewer's clock, so without one
 * it is the time in UTC, which says so.
 */
export function loadedText(iso: string, clock: ViewerClock | null): string {
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return "";
  const time = { hour: "numeric", minute: "2-digit" } as const;
  if (!clock) return `${at.toLocaleTimeString("en-US", { ...time, timeZone: "UTC" })} UTC`;
  const zone = clock.timeZone ? { timeZone: clock.timeZone } : {};
  const daysAgo = dayNumber(clock.now, zone) - dayNumber(at, zone);
  if (daysAgo > 1) {
    const day = { weekday: "short", month: "short", day: "numeric" } as const;
    return at.toLocaleString("en-US", { ...day, ...time, ...zone });
  }
  const text = at.toLocaleTimeString("en-US", { ...time, ...zone });
  return daysAgo === 1 ? `yesterday ${text}` : text;
}

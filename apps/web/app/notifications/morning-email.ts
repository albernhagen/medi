// The rules of the "Morning email" group on the Alerts page (MEDI-780), apart from React, Next.js and
// the network: when a person gets the daily email, the times they can pick, the port to the API's
// /me/morning-email, and what a save came to. The limits are the API's, in
// docs/features/morning-email-time.md.
import { tooManyRequestsText, type RateLimited } from "../../lib/rate-limit";

/** Times are HH:MM on the clock in `timeZone`. */
export interface MorningEmail {
  sendAt: string;
  /** An IANA name, such as America/Denver. */
  timeZone: string;
  /** When the email stops waiting for a missing avalanche forecast. The same as `sendAt`: don't wait. */
  waitUntil: string;
}

/** The settings, or why they couldn't be read. */
export type MorningEmailResult = { ok: true; settings: MorningEmail } | { ok: false } | RateLimited;

/** The settings as saved, or why they weren't: `refused` when the API won't take them. */
export type SetMorningEmailResult =
  | { ok: true; settings: MorningEmail }
  | { ok: false; failure: "refused" | "unavailable" }
  | RateLimited;

/** Port: the API's morning email routes. lib/medi-api-client.ts is the adapter. */
export interface MorningEmailSource {
  getMorningEmail(): Promise<MorningEmailResult>;
  setMorningEmail(settings: MorningEmail): Promise<SetMorningEmailResult>;
}

const STEP = 15;
const MAX_WAIT = 4 * 60;
const ZONE_MAX = 64;

const clock = (minutes: number) =>
  [Math.floor(minutes / 60), minutes % 60].map((part) => String(part).padStart(2, "0")).join(":");
const minutesOf = (time: string) => Number(time.slice(0, 2)) * 60 + Number(time.slice(3));
const every15 = (from: number, to: number) =>
  Array.from({ length: (to - from) / STEP + 1 }, (_, i) => clock(from + i * STEP));

/** Every send time the API takes: 04:00 to 10:00. */
export const SEND_TIMES: readonly string[] = every15(4 * 60, 10 * 60);

/** The times the email can wait until: after the send time, to 4 hours later. */
export function waitTimes(sendAt: string): string[] {
  const send = minutesOf(sendAt);
  return every15(send + STEP, send + MAX_WAIT);
}

/** "6:00 AM", or "12:30 PM". */
export function timeLabel(time: string): string {
  const hour = Number(time.slice(0, 2));
  return `${hour % 12 || 12}${time.slice(2)} ${hour < 12 ? "AM" : "PM"}`;
}

/**
 * The settings with another send time. "Don't wait" stays that, and a wait the API would refuse
 * with the new time moves to the nearest one it takes.
 */
export function withSendAt(settings: MorningEmail, sendAt: string): MorningEmail {
  const send = minutesOf(sendAt);
  const waits = settings.waitUntil !== settings.sendAt;
  const wait = Math.min(Math.max(minutesOf(settings.waitUntil), send), send + MAX_WAIT);
  return { ...settings, sendAt, waitUntil: waits ? clock(wait) : sendAt };
}

/** Settings from outside, the API or the browser: null unless the times are ones the page offers. */
export function readMorningEmail(value: unknown): MorningEmail | null {
  const { sendAt, timeZone, waitUntil } = (value ?? {}) as Partial<Record<string, unknown>>;
  if (typeof sendAt !== "string" || !SEND_TIMES.includes(sendAt)) return null;
  if (typeof waitUntil !== "string" || ![sendAt, ...waitTimes(sendAt)].includes(waitUntil)) {
    return null;
  }
  if (typeof timeZone !== "string" || !timeZone || timeZone.length > ZONE_MAX) return null;
  return { sendAt, timeZone, waitUntil };
}

/** What a save came to. `settings` are what Medi now knows is saved, or null when it can't tell. */
export type MorningEmailOutcome =
  | { status: "saved"; settings: MorningEmail }
  | { status: "failed"; message: string; settings: MorningEmail | null };

export const MORNING_EMAIL_MESSAGES = {
  failed: "That didn't save. This shows what is saved now. Try again in a few minutes.",
  refused: "That didn't save, because Medi doesn't know that time zone. Pick another one.",
  // The API may have saved it after the wait ran out, so this doesn't say that it wasn't.
  unconfirmed:
    "Medi couldn't confirm that this was saved, so this shows your last saved times. Reload the page to check.",
} as const;

const failed = (message: string, settings: MorningEmail | null = null): MorningEmailOutcome => ({
  status: "failed",
  message,
  settings,
});

/** The outcome when no answer came back at all. */
export const MORNING_EMAIL_UNCONFIRMED = failed(MORNING_EMAIL_MESSAGES.unconfirmed);

const same = (a: MorningEmail, b: MorningEmail) =>
  a.sendAt === b.sendAt && a.timeZone === b.timeZone && a.waitUntil === b.waitUntil;

/** Saves all of the settings. They come from the browser; the API checks them again. */
export async function saveMorningEmail(
  asked: unknown,
  source: MorningEmailSource,
): Promise<MorningEmailOutcome> {
  const settings = readMorningEmail(asked);
  if (!settings) return failed(MORNING_EMAIL_MESSAGES.failed);
  const result = await source.setMorningEmail(settings);
  if (result.ok) return { status: "saved", settings: result.settings };
  if (result.failure === "rate_limited") {
    return failed(`That didn't save. ${tooManyRequestsText(result.retryAfterSeconds)}`);
  }
  // The page offers only times the API takes, so what it refuses is the zone.
  if (result.failure === "refused") return failed(MORNING_EMAIL_MESSAGES.refused);
  const now = await source.getMorningEmail();
  if (!now.ok) return MORNING_EMAIL_UNCONFIRMED;
  return same(now.settings, settings)
    ? { status: "saved", settings }
    : failed(MORNING_EMAIL_MESSAGES.failed, now.settings);
}

/**
 * What the daily email's schedule can't do yet, or null once it runs all day
 * (MEDI_DIGEST_SCHEDULE_ALLDAY=true). Until then it runs only from 05:30 to 07:30 in Denver.
 */
export function scheduleNote(env: Record<string, string | undefined>): string | null {
  if (env.MEDI_DIGEST_SCHEDULE_ALLDAY?.trim() === "true") return null;
  return "For now, Medi sends only from 5:30 to 7:30 AM Denver time. A send time up to 6 hours before 5:30 AM in Denver goes out at 5:30. Any other send time outside those hours gets no email yet, nor does one still waiting for a forecast at 7:30.";
}

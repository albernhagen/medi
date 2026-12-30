// The API's per-user rate limit, as the web app reports it (MEDI-487). Past the limit the API
// answers 429 {"code":"rate_limited"} with Retry-After in whole seconds (docs/features/rate-limit.md).

/** A call the API refused because the user sent too many requests this minute. */
export type RateLimited = {
  ok: false;
  failure: "rate_limited";
  /** Seconds until the user's window ends, from Retry-After; null when it was missing or odd. */
  retryAfterSeconds: number | null;
};

/** The longest wait the API can ask for: one window. Anything longer is not the API's answer. */
const MAX_WAIT_SECONDS = 60 * 60;

/** Retry-After in whole seconds, or null. The API never sends the HTTP-date form. */
export function parseRetryAfter(value: string | null): number | null {
  if (value === null || !/^\d{1,5}$/.test(value.trim())) return null;
  const seconds = Number(value.trim());
  return seconds <= MAX_WAIT_SECONDS ? seconds : null;
}

/** "Try again in 40 seconds", "Try again in 2 minutes", or "Try again in a minute" with no wait. */
export function tryAgainText(retryAfterSeconds: number | null): string {
  const s = retryAfterSeconds;
  if (s === null) return "Try again in a minute";
  if (s <= 1) return "Try again in 1 second";
  if (s < 60) return `Try again in ${s} seconds`;
  const minutes = Math.ceil(s / 60);
  return minutes === 1 ? "Try again in a minute" : `Try again in ${minutes} minutes`;
}

/** The sentence a page shows in place of data the limit held back. */
export function tooManyRequestsText(retryAfterSeconds: number | null): string {
  return `Medi has had too many requests from your account in the last minute. ${tryAgainText(retryAfterSeconds)}.`;
}

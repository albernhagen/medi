// The rules for choosing inches or metric (MEDI-901), apart from React, Next.js and the network: the
// port the API's client implements, and what a save came to.
import { tooManyRequestsText, type RateLimited } from "../../lib/rate-limit";
import type { UnitSystem } from "../../lib/units";

/** The choice as the API saved it. `unconfirmed` when no answer came: the API may have saved it. */
export type SetUnitsResult =
  { ok: true } | { ok: false; failure: "unavailable" | "unconfirmed" } | RateLimited;

/** Port: the API's PUT /me/units. lib/medi-api-client.ts is the adapter. */
export interface UnitsSink {
  setUnits(units: UnitSystem): Promise<SetUnitsResult>;
}

/** What a press on the switch came to. */
export type UnitsOutcome = { saved: true } | { saved: false; message: string };

export const UNITS_MESSAGES = {
  failed: "Your units didn't save. Try again in a few minutes.",
  unconfirmed: "Medi couldn't confirm that your units were saved. Reload the page to check.",
} as const;

/** The outcome when no answer came back at all. */
export const UNITS_UNCONFIRMED: UnitsOutcome = {
  saved: false,
  message: UNITS_MESSAGES.unconfirmed,
};

/** Saves the choice. It comes from the browser, so anything but the two words is refused here. */
export async function saveUnits(asked: unknown, api: UnitsSink): Promise<UnitsOutcome> {
  if (asked !== "imperial" && asked !== "metric") {
    return { saved: false, message: UNITS_MESSAGES.failed };
  }
  const result = await api.setUnits(asked);
  if (result.ok) return { saved: true };
  if (result.failure === "rate_limited") {
    const wait = tooManyRequestsText(result.retryAfterSeconds);
    return { saved: false, message: `Your units didn't save. ${wait}` };
  }
  if (result.failure === "unconfirmed") return UNITS_UNCONFIRMED;
  return { saved: false, message: UNITS_MESSAGES.failed };
}

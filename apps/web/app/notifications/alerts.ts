// The Alerts page's rules (MEDI-585), apart from React, Next.js and the network: the alert choices as
// the API sends them, the port its client implements, how the choices read in words, and what a save
// came to. The API's routes, defaults and limits are in docs/features/alert-choices.md.
import { length, UNIT_SYSTEM, type UnitSystem } from "../../lib/units";
import { tooManyRequestsText, type RateLimited } from "../../lib/rate-limit";
import { AREA_ID } from "../areas/areas";
import { dangerLabel, type DangerLevel } from "../areas/areas-map";

/** Whether one alert goes out by email and by phone. */
export interface Channels {
  email: boolean;
  phone: boolean;
}

/** One area's choice for every alert, keyed by the API's alert types. */
export interface AlertChoices {
  daily: Channels;
  /** `level` is the lowest avalanche danger rating to alert for. */
  danger: Channels & { level: DangerLevel };
  avalancheWarning: Channels;
  newForecast: Channels;
  /** `inches` is the least new snow over the next 24 hours to alert for. */
  snow: Channels & { inches: number };
  weatherWarning: Channels;
  /** A new video of Chris Tomer's with a summary for the area. */
  newVideo: Channels;
  /** Today's avalanche forecast, when it came out after the morning email. */
  forecastAfterEmail: Channels;
}

export type AlertType = keyof AlertChoices;

/** The API's limits for the danger level and the snow amount. */
export const LEVELS: readonly DangerLevel[] = [3, 4, 5];
export const INCHES: readonly number[] = Array.from({ length: 36 }, (_, i) => i + 1);

/** Choices by area id. */
export type ChoicesByArea = ReadonlyMap<string, AlertChoices>;

/** Every area's choices, or why they couldn't be read or set. */
export type AlertChoicesResult = { ok: true; choices: ChoicesByArea } | { ok: false } | RateLimited;

/** One area's choices as saved, or why they weren't: `not_found` when the area is gone. */
export type SetAlertChoicesResult =
  | { ok: true; choices: AlertChoices }
  | { ok: false; failure: "not_found" | "unavailable" }
  | RateLimited;

/** Port: the API's alert choices routes. lib/medi-api-client.ts is the adapter. */
export interface AlertChoicesSource {
  getAlertChoices(): Promise<AlertChoicesResult>;
  setAlertChoices(id: string, choices: AlertChoices): Promise<SetAlertChoicesResult>;
  /** Every area gets the choices, or none does. */
  setAllAlertChoices(choices: AlertChoices): Promise<AlertChoicesResult>;
}

/**
 * Alert choices from outside, the API or the browser, checked field by field: null unless every
 * alert is there with both switches and its amount in range. Anything else in it is dropped.
 */
export function readAlertChoices(value: unknown): AlertChoices | null {
  const record = (item: unknown): Record<string, unknown> =>
    typeof item === "object" && item !== null ? (item as Record<string, unknown>) : {};
  const all = record(value);
  let ok = true;
  const channels = (type: AlertType): Channels => {
    const { email, phone } = record(all[type]);
    if (typeof email !== "boolean" || typeof phone !== "boolean") ok = false;
    return { email: email === true, phone: phone === true };
  };
  const amount = <T extends number>(type: AlertType, name: string, allowed: readonly T[]): T => {
    const found = allowed.find((n) => n === record(all[type])[name]);
    if (found === undefined) ok = false;
    return found ?? allowed[0]!;
  };
  const choices: AlertChoices = {
    daily: channels("daily"),
    danger: { ...channels("danger"), level: amount("danger", "level", LEVELS) },
    avalancheWarning: channels("avalancheWarning"),
    newForecast: channels("newForecast"),
    snow: { ...channels("snow"), inches: amount("snow", "inches", INCHES) },
    weatherWarning: channels("weatherWarning"),
    newVideo: channels("newVideo"),
    forecastAfterEmail: channels("forecastAfterEmail"),
  };
  return ok ? choices : null;
}

/** The alerts in the order the page lists them: the name on its row, and how it reads in a sentence. */
export const ALERTS: readonly {
  type: AlertType;
  name: string;
  words: (choices: AlertChoices, units: UnitSystem) => string;
}[] = [
  { type: "daily", name: "Morning summary", words: () => "morning summary" },
  {
    type: "danger",
    name: "Avalanche danger at or above a level",
    // Extreme is the top of the scale, so nothing is above it.
    words: ({ danger }) =>
      `danger ${dangerLabel(danger.level)}${danger.level < 5 ? " or above" : ""}`,
  },
  { type: "avalancheWarning", name: "Avalanche warning", words: () => "avalanche warnings" },
  { type: "newForecast", name: "New avalanche forecast", words: () => "new avalanche forecasts" },
  {
    type: "forecastAfterEmail",
    name: "Avalanche forecast after the morning email",
    words: () => "late avalanche forecasts",
  },
  {
    type: "snow",
    name: "Snow in the next 24 hours",
    words: ({ snow }, system) => `${length(snow.inches, { system })} or more of snow in 24 hours`,
  },
  { type: "weatherWarning", name: "Weather warning", words: () => "weather warnings" },
  { type: "newVideo", name: "New Chris Tomer video", words: () => "new Chris Tomer videos" },
];

/** "Email: morning summary. Phone: danger 4 High or above, avalanche warnings", or "No alerts". */
export function choicesInWords(choices: AlertChoices, units: UnitSystem = UNIT_SYSTEM): string {
  const by = (channel: keyof Channels, name: string) => {
    const on = ALERTS.filter(({ type }) => choices[type][channel]);
    return on.length === 0
      ? []
      : [`${name}: ${on.map(({ words }) => words(choices, units)).join(", ")}`];
  };
  return [...by("email", "Email"), ...by("phone", "Phone")].join(". ") || "No alerts";
}

/**
 * What a save came to. `choices` are the ones Medi now knows are saved, for the areas it could read;
 * for any other area the last ones it knew still stand.
 */
export type SaveOutcome =
  | { status: "saved"; choices: ChoicesByArea }
  | { status: "failed"; message: string; choices: ChoicesByArea };

export const SAVE_MESSAGES = {
  failed: "That didn't save. This shows what is saved now. Try again in a few minutes.",
  gone: "That didn't save, because this area was deleted. Reload the page to see your areas.",
  // The API may have saved it after the wait ran out, so this doesn't say that it wasn't.
  unconfirmed:
    "Medi couldn't confirm that this was saved, so this shows your last saved choices. Reload the page to check.",
} as const;

const NONE: ChoicesByArea = new Map();

const failed = (message: string, choices: ChoicesByArea = NONE): SaveOutcome => ({
  status: "failed",
  message,
  choices,
});

/** The outcome when no answer came back at all. */
export const UNCONFIRMED: SaveOutcome = failed(SAVE_MESSAGES.unconfirmed);

const same = (a: AlertChoices | undefined, b: AlertChoices) =>
  a !== undefined && JSON.stringify(a) === JSON.stringify(b);

/**
 * After a save with no clear answer: reads the choices again and says whether every area that
 * should have the new ones does. `id` is the one area it was for, or null for all of them.
 */
async function readBack(
  id: string | null,
  asked: AlertChoices,
  source: AlertChoicesSource,
): Promise<SaveOutcome> {
  const now = await source.getAlertChoices();
  if (!now.ok) return UNCONFIRMED;
  const about = id === null ? [...now.choices.values()] : [now.choices.get(id)];
  if (about.every((choices) => same(choices, asked))) {
    return { status: "saved", choices: now.choices };
  }
  return failed(SAVE_MESSAGES.failed, now.choices);
}

/** Saves one area's choices. The id and choices come from the browser; the API checks them again. */
export async function saveChoices(
  id: unknown,
  asked: unknown,
  source: AlertChoicesSource,
): Promise<SaveOutcome> {
  if (typeof id !== "string" || !AREA_ID.test(id)) return failed(SAVE_MESSAGES.gone);
  const choices = readAlertChoices(asked);
  if (!choices) return failed(SAVE_MESSAGES.failed);
  const result = await source.setAlertChoices(id, choices);
  if (result.ok) return { status: "saved", choices: new Map([[id, result.choices]]) };
  if (result.failure === "rate_limited") {
    return failed(`That didn't save. ${tooManyRequestsText(result.retryAfterSeconds)}`);
  }
  if (result.failure === "not_found") return failed(SAVE_MESSAGES.gone);
  return readBack(id, choices, source);
}

/** "Use these for all my areas": gives every saved area the same choices. */
export async function saveChoicesForAll(
  asked: unknown,
  source: AlertChoicesSource,
): Promise<SaveOutcome> {
  const choices = readAlertChoices(asked);
  if (!choices) return failed(SAVE_MESSAGES.failed);
  const result = await source.setAllAlertChoices(choices);
  if (result.ok) return { status: "saved", choices: result.choices };
  if ("failure" in result) {
    return failed(`That didn't save. ${tooManyRequestsText(result.retryAfterSeconds)}`);
  }
  return readBack(null, choices, source);
}

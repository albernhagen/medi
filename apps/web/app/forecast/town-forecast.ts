// Domain for the Canadian part of the forecast page (MEDI-120): the API's GET /weather/town-forecast
// answer (docs/features/town-forecast.md), when to ask for it and what the page shows from it.
// Pure functions only: no React, no fetch, no clock.

import { parseCoordinates, type Coordinates } from "../../lib/coordinates";
import { discussionShown, type DiscussionResult, type ForecastState } from "./forecast";
import type { RateLimited } from "../../lib/rate-limit";
import { kmToMiles, UNIT_SYSTEM, type UnitSystem } from "../../lib/units";

export const ECCC_CREDIT = "Data Source: Environment and Climate Change Canada";
export const ECCC_LICENCE_URL = "https://eccc-msc.github.io/open-data/licence/readme_en";
/** Where to look when Medi couldn't check for alerts or get the town forecast. */
export const ECCC_HOME_URL = "https://weather.gc.ca";

export interface ApiTownPeriod {
  /** "Today", "Tonight". */
  name: string;
  /** "Friday", "Friday night". */
  label: string;
  /** Environment Canada's words, unchanged, in its metric units. */
  text: string;
}

export interface ApiTown {
  name: string;
  region: string;
  distanceKm: number;
  /** ISO. */
  issuedAt: string;
  /** The town's page on weather.gc.ca (https only). */
  url: string;
  periods: ApiTownPeriod[];
}

export interface ApiAlert {
  /** "warning", "watch", "advisory" or "statement". */
  type: string;
  /** "snowfall warning", unchanged. */
  name: string;
  /** The full text, unchanged, line breaks kept. */
  text: string;
  areas: string[];
  /** ISO, or null when Environment Canada didn't give one. */
  publishedAt: string | null;
  expiresAt: string | null;
}

export interface ApiTownForecast {
  /** "failed" also covers a town part the page couldn't read. */
  town: { status: "ok"; town: ApiTown } | { status: "none" } | { status: "failed" };
  /** "failed" never has items: a failed lookup says nothing about whether there are alerts. */
  alerts: { status: "ok"; items: ApiAlert[] } | { status: "failed" };
  /** Avalanche Canada's Mountain Weather Forecast, or null when the link was missing or odd. */
  mountainWeatherForecast: { name: string; url: string } | null;
}

// "not_covered": the API doesn't count the point as Canadian. "unavailable": anything else.
export type TownForecastFailure = "not_covered" | "unavailable";

export type TownForecastResult =
  | { ok: true; townForecast: ApiTownForecast }
  | { ok: false; failure: TownForecastFailure }
  | RateLimited;

/** Port: where the town forecast for a point comes from. lib/medi-api-client.ts is the adapter. */
export interface TownForecastSource {
  getTownForecast(coordinates: Coordinates): Promise<TownForecastResult>;
}

/** Whether the forecast says the point is in Canada. */
export function isCanadian(state: ForecastState): boolean {
  return state.status === "ready" && state.forecast.point.countryCode.toUpperCase() === "CA";
}

/** Whether the point may be Canadian: the forecast failed, or came back without a country. */
export function countryUnknown(state: ForecastState): boolean {
  if (state.status === "failed") return state.failure !== "not_covered";
  return state.status === "ready" && state.forecast.point.countryCode === "";
}

/**
 * The town forecast and alerts for a Canadian point. The point is the typed one, as for the other
 * calls. When the forecast can't say which country the point is in, a warning must not go missing
 * with it: the route is asked once NWS says it doesn't cover the point (`nws`), which it never says
 * of a US point. Only an answer is used then, since a failure doesn't show that the point is
 * Canadian. Any other point makes no call, so a US point never calls the route.
 */
export async function lookUpTownForecast(
  state: ForecastState,
  nws: Promise<DiscussionResult | null>,
  source: TownForecastSource,
): Promise<TownForecastResult | null> {
  const canadian = isCanadian(state);
  if (!canadian && !(countryUnknown(state) && outsideNws(await nws))) return null;
  const parsed = parseCoordinates(state.input);
  if (!parsed.ok) return null;
  const result = await source.getTownForecast(parsed.coordinates);
  return canadian || result.ok ? result : null;
}

/** Whether NWS answered that it doesn't cover the point. A failed or missing answer isn't that. */
function outsideNws(nws: DiscussionResult | null): boolean {
  return nws !== null && !nws.ok && nws.failure === "not_covered";
}

export type TownShown =
  | { kind: "town"; town: ApiTown }
  | { kind: "none" }
  | { kind: "rate_limited"; retryAfterSeconds: number | null }
  | { kind: "failed" };

/** What the town forecast section shows. A failed call is a failed town forecast. */
export function townShown(result: TownForecastResult): TownShown | null {
  if (!result.ok && result.failure === "rate_limited") {
    return { kind: "rate_limited", retryAfterSeconds: result.retryAfterSeconds };
  }
  if (!result.ok) return result.failure === "not_covered" ? null : { kind: "failed" };
  const { town } = result.townForecast;
  if (town.status === "ok") return { kind: "town", town: town.town };
  return { kind: town.status };
}

/**
 * Whether the Discussion view has something for the point (MEDI-757): the weather office's words, the
 * town forecast, or that one of them didn't load.
 */
export async function hasOfficeWords(
  state: ForecastState,
  nws: Promise<DiscussionResult | null>,
  town: Promise<TownForecastResult | null>,
): Promise<boolean> {
  if (discussionShown(state, await nws) !== "none") return true;
  const answer = await town;
  const shown = answer && townShown(answer);
  return shown !== null && shown.kind !== "none";
}

export type AlertsShown = { kind: "alerts"; items: ApiAlert[] } | { kind: "failed" } | null;

/**
 * What the alerts part shows: the alerts, that they couldn't be checked, or nothing. Nothing means
 * Environment Canada answered with no alert for the point, or doesn't cover it: never a failure.
 */
export function alertsShown(result: TownForecastResult): AlertsShown {
  if (!result.ok) return result.failure === "not_covered" ? null : { kind: "failed" };
  const { alerts } = result.townForecast;
  if (alerts.status === "failed") return { kind: "failed" };
  return alerts.items.length > 0 ? { kind: "alerts", items: alerts.items } : null;
}

/** How far the town is: "32 miles", "1 mile", "under 1 mile", or "52 km", "under 1 km" in metric. */
export function townDistance(km: number, units: UnitSystem = UNIT_SYSTEM): string {
  if (units === "metric") {
    const whole = Math.round(km);
    return whole < 1 ? "under 1 km" : `${whole.toLocaleString("en-US")} km`;
  }
  const miles = Math.round(kmToMiles(km));
  if (miles < 1) return "under 1 mile";
  return miles === 1 ? "1 mile" : `${miles.toLocaleString("en-US")} miles`;
}

/** "Warning", from the API's "warning". The type is Medi's label, not quoted text. */
export function alertTypeLabel(type: string): string {
  return type ? type[0]!.toUpperCase() + type.slice(1) : "Alert";
}

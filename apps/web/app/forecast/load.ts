// Entry point for /forecast: reads the point from the address and asks the Go
// API from the Next.js server, never from the browser (ADR-0032). MEDI_API_URL has no NEXT_PUBLIC_
// prefix, so Next.js never puts it in the browser bundle. React's `cache` shares one answer between
// the page and its title within a request, so a page view calls each endpoint once.
//
// Every API route but the health checks needs a sign-in (ADR-0062). The session cookie is read once
// per request and its token sent on every call. With no cookie, or when the API answers 401 (the
// token lasts an hour), the visitor goes to /sign-in with this point as the page to come back to.
import { cookies } from "next/headers";
import { redirect, unstable_rethrow } from "next/navigation";
import { cache } from "react";
import { parseCoordinates, type LookupInput } from "../../lib/coordinates";
import { createMediApiClient, SignedOutError } from "../../lib/medi-api-client";
import { AREA_ID_MAX, checkName, savedNameFor, shownArea, type AreasResult } from "../areas/areas";
import {
  chosenElevation,
  ELEVATION_PARAM,
  elevationInput,
  type ElevationOption,
} from "../areas/elevations";
import type { ZonesResult } from "../areas/areas-map";
import { savedAreasQuietly } from "../areas/load";
import type { SummaryResult } from "../areas/summary";
import { accountMark } from "../shell/nav-slot";
import { forecastPath, SESSION_COOKIE, signInPath, type SignInStatus } from "../sign-in/session";
import {
  lookUpDiscussion,
  lookUpForecast,
  type DiscussionResult,
  type ForecastState,
} from "./forecast";
import type { ElevationForecast } from "./by-elevation";
import { lookUpAvalanche, type AvalancheResult } from "./avalanche-forecast";
import { lookUpReports, type PublicReportsResult } from "./avalanche-reports";
import { lookUpActivity, type ActivityResult } from "./recent-avalanches";
import { lookUpCaicDiscussion, type CaicDiscussionResult } from "./caic-discussion";
import { accuracyEnabled, lookUpAccuracy, type AccuracyResult } from "./forecast-accuracy";
import { historySpan, type HistoryRange, type HistoryResult } from "./history";
import { lookUpSnowSeason, type SnowSeasonResult } from "./season-snowpack";
import {
  lookUpNearbyPlaces,
  lookUpNearbyStations,
  type NearbyPlacesResult,
  type NearbyStationsResult,
} from "./nearby";
import type { SavedModels, SaveModelsOutcome } from "./model-lines";
import { lookUpProbabilities, type ProbabilityResult } from "./probabilities";
import type { VideoSummaryResult } from "./video-summary";
import { lookUpTownForecast, type TownForecastResult } from "./town-forecast";

export type SearchParams = Record<string, string | string[] | undefined>;

/** The typed point from the query string: the first value of each, cut to 64 characters. */
export function pointInput(params: SearchParams): LookupInput {
  const first = (name: string) => {
    const value = params[name];
    const text = Array.isArray(value) ? value[0] : value;
    return typeof text === "string" ? text.slice(0, 64) : "";
  };
  return { latitude: first("latitude"), longitude: first("longitude") };
}

/**
 * The saved area's id from the link (`area`, MEDI-280), or null when there is none. It is only
 * compared with the user's own areas' ids, so anything that isn't one (another user's, or text
 * that can't be an id) matches nothing and the page shows the place name. It is cut one past the
 * longest id, so a long value can't be cut down into a real one.
 */
export function areaIdInput(params: SearchParams): string | null {
  const value = params.area;
  const text = Array.isArray(value) ? value[0] : value;
  return typeof text === "string" && text !== "" ? text.slice(0, AREA_ID_MAX + 1) : null;
}

/**
 * The name of the place the link was opened for (`name`, MEDI-488), which search and the nearby
 * places add, or null for the location lookup's name. Anyone can write a link, so it must pass an
 * area name's rules (checkName), and it is only ever shown as text. It isn't cut: a long name is
 * refused whole. A saved area's own name wins over it.
 */
export function linkNameInput(params: SearchParams): string | null {
  const value = params.name;
  const text = Array.isArray(value) ? value[0] : value;
  return typeof text === "string" ? checkName(text) : null;
}

/**
 * The user's saved areas, read once per request for the page and its title.
 * It never rejects: when they can't be read, the page shows as it would for an unsaved point.
 */
export const loadSavedAreas = cache((): Promise<AreasResult> => savedAreasQuietly());

/**
 * The saved name to head the page with (MEDI-280), or null when the point isn't saved: the user's
 * area the link names, or with no id the one at the point (see shownArea).
 */
export const loadSavedName = cache(
  async (latitude: string, longitude: string, areaId: string | null): Promise<string | null> => {
    const parsed = parseCoordinates({ latitude, longitude });
    if (!parsed.ok) return null;
    return savedNameFor(await loadSavedAreas(), areaId, parsed.coordinates);
  },
);

/**
 * The elevation the page shows (MEDI-350, MEDI-653): the one of the shown area's elevations that the
 * address names (`&elevation=12500`), else the area's default. Null is the place's own. The page, its
 * title and its area header all ask with the same values, so they share one forecast answer.
 */
export const loadChosenElevation = cache(
  async (
    latitude: string,
    longitude: string,
    areaId: string | null,
    wanted: number | null,
  ): Promise<number | null> => {
    const parsed = parseCoordinates({ latitude, longitude });
    if (!parsed.ok) return null;
    const saved = await loadSavedAreas();
    if (!saved.ok) return null;
    return chosenElevation(shownArea(saved.areas, areaId, parsed.coordinates), wanted);
  },
);

/** The elevation the address asks for, before it is checked against the area: see elevationInput. */
export function elevationParam(params: SearchParams): number | null {
  return elevationInput(params[ELEVATION_PARAM]);
}

/** The chosen elevation for the address's point, area and elevation (see loadChosenElevation). */
export function chosenElevationFor(params: SearchParams): Promise<number | null> {
  const input = pointInput(params);
  return loadChosenElevation(
    input.latitude,
    input.longitude,
    areaIdInput(params),
    elevationParam(params),
  );
}

/** The session cookie's token, read once per request; null when signed out. */
const sessionToken = cache(
  async (): Promise<string | null> => (await cookies()).get(SESSION_COOKIE)?.value || null,
);

/** Sends a signed-out visitor to sign in, to come back to this point after. */
function toSignIn(point: LookupInput, status: SignInStatus | null = null): never {
  redirect(signInPath(forecastPath(point), status));
}

/** The session's token, or a redirect to sign-in when there is none. */
export async function requireSession(point: LookupInput): Promise<string> {
  return (await sessionToken()) ?? toSignIn(point);
}

/** The API client for the session's user. */
function medi(token: string) {
  return createMediApiClient({
    baseUrl: process.env.MEDI_API_URL,
    audience: process.env.MEDI_API_AUDIENCE,
    fetch: (url, init) => fetch(url, init),
    token,
    log: (message) => console.error(`[forecast] ${message}`),
  });
}

/** Runs one lookup with the session's token; a refused session becomes a redirect to sign-in. */
async function signedIn<T>(
  point: LookupInput,
  lookUp: (api: ReturnType<typeof createMediApiClient>) => Promise<T>,
): Promise<T> {
  const token = await requireSession(point);
  try {
    return await lookUp(medi(token));
  } catch (error) {
    if (error instanceof SignedOutError) {
      toSignIn(point, error.reason === "not-invited" ? "not-invited" : null);
    }
    throw error;
  }
}

/**
 * The forecast for the point, at `elevationFeet` when it is one of the area's others (MEDI-350).
 * The elevation is always passed, null included, so every caller shares one cached answer.
 */
export const loadForecast = cache(
  (latitude: string, longitude: string, elevationFeet: number | null): Promise<ForecastState> =>
    signedIn({ latitude, longitude }, (api) =>
      lookUpForecast({ latitude, longitude }, api, elevationFeet),
    ),
);

/**
 * The forecast at each of the area's elevations (MEDI-653), for "By elevation" and the snow total
 * chart's other lines. The one the page shows is loaded already, so it is passed in, and the API works the others out from
 * the same stored forecast. One that fails is null on its own, with the wait when the user's request
 * limit held it back (MEDI-487). It rejects only with the redirect to sign-in.
 */
export function loadElevationForecasts(
  { latitude, longitude }: LookupInput,
  options: readonly ElevationOption[],
  shown: { feet: number; state: ForecastState },
): Promise<ElevationForecast[]> {
  return Promise.all(
    options.map(async (option): Promise<ElevationForecast> => {
      const state =
        option.feet === shown.feet
          ? shown.state
          : await loadForecast(latitude, longitude, option.own ? null : option.feet).catch(
              (error: unknown) => {
                unstable_rethrow(error);
                return null;
              },
            );
      if (state?.status === "ready") return { option, forecast: state.forecast };
      if (state?.status === "failed" && state.failure === "rate_limited") {
        const { retryAfterSeconds } = state;
        return { option, forecast: null, limited: { retryAfterSeconds } };
      }
      return { option, forecast: null };
    }),
  );
}

/**
 * The account's saved choice of models for the charts (MEDI-428), with whose it is and when it was asked for.
 * Its list is null when it has none or it can't be read: the charts then use the one kept in the browser. It
 * rejects only with the redirect to sign-in.
 */
export async function loadSavedModels(point: LookupInput): Promise<SavedModels> {
  // Before the read: a save that ends after this may be missing from the answer.
  const readAt = Date.now();
  const account = accountMark((await sessionToken()) ?? undefined);
  const hidden = await signedIn(point, (api) => api.getChartModels()).then(
    (result) => (result.ok ? result.hidden : null),
    (error: unknown) => {
      unstable_rethrow(error);
      return null;
    },
  );
  return { hidden, account, readAt };
}

/**
 * Saves the choice. With no session, or a refused one, it says so instead of leaving for sign-in, so the
 * reader's charts stay.
 */
export async function saveModels(hidden: string[]): Promise<SaveModelsOutcome> {
  const token = await sessionToken();
  if (!token) return "signed_out";
  try {
    return (await medi(token).setChartModels(hidden)).ok ? { savedAt: Date.now() } : "failed";
  } catch (error) {
    if (error instanceof SignedOutError) return "signed_out";
    throw error;
  }
}

/** The NWS discussion. The page streams it in, so it never holds up the forecast. */
export const loadDiscussion = cache(
  (latitude: string, longitude: string): Promise<DiscussionResult | null> =>
    signedIn({ latitude, longitude }, (api) => lookUpDiscussion({ latitude, longitude }, api)),
);

/**
 * The ensemble probabilities, asked for apart from the forecast so neither waits on the other. The
 * browser gets this answer as a promise, where a redirect can't work, so a session that ends between
 * the two calls is a failure of its own that says to reload.
 */
export const loadProbabilities = cache(
  (
    latitude: string,
    longitude: string,
    elevationFeet: number | null,
  ): Promise<ProbabilityResult | null> =>
    signedIn({ latitude, longitude }, (api) =>
      lookUpProbabilities({ latitude, longitude }, api, elevationFeet).catch((error: unknown) => {
        if (error instanceof SignedOutError) return { ok: false, failure: "signed_out" };
        throw error;
      }),
    ),
);

/**
 * The probabilities once more, for a press on "Try again" (MEDI-654). With no session it says so
 * instead of leaving for sign-in, so the reader's charts stay.
 */
export async function reloadProbabilities(
  point: LookupInput,
  elevationFeet: number | null,
): Promise<ProbabilityResult | null> {
  if ((await sessionToken()) === null) return { ok: false, failure: "signed_out" };
  return loadProbabilities(point.latitude, point.longitude, elevationFeet);
}

/**
 * Environment Canada's town forecast and alerts, for a point that is or may be Canadian (no call
 * otherwise). It rejects only with the redirect to sign-in: three parts of the page wait on it, and
 * any other rejection would reach the browser as an error.
 */
export function loadTownForecast(
  point: LookupInput,
  state: ForecastState,
  nws: Promise<DiscussionResult | null>,
): Promise<TownForecastResult | null> {
  return signedIn(point, (api) => lookUpTownForecast(state, nws, api)).catch(
    (error: unknown): TownForecastResult => {
      unstable_rethrow(error);
      return { ok: false, failure: "unavailable" };
    },
  );
}

/**
 * The avalanche forecast for the point, asked for apart from the weather so neither waits on nor
 * hides the other. It rejects only with the redirect to sign-in: two parts of the page wait on it.
 */
export function loadAvalanche(point: LookupInput): Promise<AvalancheResult | null> {
  return signedIn(point, (api) => lookUpAvalanche(point, api)).catch(
    (error: unknown): AvalancheResult => {
      unstable_rethrow(error);
      return { ok: false, failure: "unavailable" };
    },
  );
}

/**
 * Avalanche Canada's public reports near a Canadian point (MEDI-77), asked for apart from the
 * forecast so neither waits on or hides the other. It rejects only with the redirect to sign-in.
 */
export function loadPublicReports(
  point: LookupInput,
  state: ForecastState,
): Promise<PublicReportsResult | null> {
  return signedIn(point, (api) => lookUpReports(state, api)).catch(
    (error: unknown): PublicReportsResult => {
      unstable_rethrow(error);
      return { ok: false };
    },
  );
}

/**
 * The avalanches reported near the point in the last 7 days (MEDI-693), asked for apart from the
 * weather. It rejects only with the redirect to sign-in.
 */
export function loadActivity(point: LookupInput): Promise<ActivityResult | null> {
  return signedIn(point, (api) => lookUpActivity(point, api)).catch(
    (error: unknown): ActivityResult => {
      unstable_rethrow(error);
      return { ok: false };
    },
  );
}

/**
 * CAIC's Regional Discussion (MEDI-84), asked for once the avalanche forecast says the point is
 * CAIC's, so a failure here never hides the forecast. The API decides whether this account sees the
 * text. It rejects only with the redirect to sign-in.
 */
export function loadCaicDiscussion(
  point: LookupInput,
  state: ForecastState,
  avalanche: Promise<AvalancheResult | null>,
): Promise<CaicDiscussionResult | null> {
  return signedIn(point, (api) => lookUpCaicDiscussion(state, avalanche, api)).catch(
    (error: unknown): CaicDiscussionResult => {
      unstable_rethrow(error);
      return { ok: false };
    },
  );
}

/**
 * This season's snow water against normal (MEDI-476), for a US or Canadian point. Two parts of the
 * page wait on it, so it rejects only with the redirect to sign-in: any other failure is a season
 * that didn't load.
 */
export function loadSnowSeason(
  point: LookupInput,
  state: ForecastState,
): Promise<SnowSeasonResult | null> {
  return signedIn(point, (api) => lookUpSnowSeason(state, api)).catch(
    (error: unknown): SnowSeasonResult => {
      unstable_rethrow(error);
      return { ok: false, failure: "unavailable" };
    },
  );
}

/**
 * What Medi saved about the point for each day of a range, up to `today` in its own zone (MEDI-701). It
 * rejects only with the redirect to sign-in: any other failure is a history that didn't load.
 */
export function loadHistory(
  point: LookupInput,
  range: HistoryRange,
  today: string | null,
): Promise<HistoryResult> {
  const parsed = parseCoordinates(point);
  if (!parsed.ok || today === null) return Promise.resolve({ ok: false, failure: "unavailable" });
  return signedIn(point, (api) =>
    api.getHistory(parsed.coordinates, historySpan(range, today)),
  ).catch((error: unknown): HistoryResult => {
    unstable_rethrow(error);
    return { ok: false, failure: "unavailable" };
  });
}

/**
 * The snow stations near the point with their readings (MEDI-306): one answer for the station
 * table, the "Right now" line and Sources. The page streams each of them in. It
 * rejects only with the redirect to sign-in: any other failure is stations that didn't load.
 */
export function loadNearbyStations(
  point: LookupInput,
  state: ForecastState,
): Promise<NearbyStationsResult> {
  return signedIn(point, (api) => lookUpNearbyStations(state, api)).catch(
    (error: unknown): NearbyStationsResult => {
      unstable_rethrow(error);
      return { ok: false };
    },
  );
}

/** The named places near the point (MEDI-306), with the same rule for a failure. */
export function loadNearbyPlaces(
  point: LookupInput,
  state: ForecastState,
): Promise<NearbyPlacesResult> {
  return signedIn(point, (api) => lookUpNearbyPlaces(state, api)).catch(
    (error: unknown): NearbyPlacesResult => {
      unstable_rethrow(error);
      return { ok: false };
    },
  );
}

/** The avalanche zones for the Maps view's map (MEDI-811): a failure is a map without shading. */
export function loadZones(point: LookupInput): Promise<ZonesResult> {
  return signedIn(point, (api) => api.getAvalancheZones()).catch((error: unknown): ZonesResult => {
    unstable_rethrow(error);
    return { ok: false };
  });
}

/** Runs one call for a press on `point`'s page; a refused session goes to sign-in and back to it. */
export function onForecast<T>(
  point: LookupInput,
  call: (api: ReturnType<typeof createMediApiClient>) => Promise<T>,
): Promise<T> {
  return signedIn(point, call);
}

/**
 * How each model's water forecast compared with the nearest SNOTEL station (MEDI-346), only for a
 * US point. The page streams it in, so it never holds up the forecast. It rejects only with the
 * redirect to sign-in: any other failure is scores that didn't load.
 */
export function loadAccuracy(
  point: LookupInput,
  state: ForecastState,
): Promise<AccuracyResult | null> {
  return signedIn(point, (api) => lookUpAccuracy(state, api, accuracyEnabled(process.env))).catch(
    (error: unknown): AccuracyResult => {
      unstable_rethrow(error);
      return { ok: false, failure: "unavailable" };
    },
  );
}

/**
 * One saved area's AI summary (MEDI-186), asked for only once the page knows the point is a saved
 * area. It rejects only with the redirect to sign-in: any other failure is a summary that didn't load.
 */
export function loadAreaSummary(point: LookupInput, areaId: string): Promise<SummaryResult> {
  return signedIn(point, (api) => api.getAreaSummary(areaId)).catch(
    (error: unknown): SummaryResult => {
      unstable_rethrow(error);
      return { ok: false };
    },
  );
}

/**
 * What Chris Tomer says for one saved area (MEDI-408). It rejects only with the redirect to sign-in.
 */
export function loadAreaVideoSummary(
  point: LookupInput,
  areaId: string,
): Promise<VideoSummaryResult> {
  return signedIn(point, (api) => api.getAreaVideoSummary(areaId)).catch(
    (error: unknown): VideoSummaryResult => {
      unstable_rethrow(error);
      return { ok: false };
    },
  );
}

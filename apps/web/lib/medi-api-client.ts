// Adapter: the Go API's GET /weather/forecast, GET /weather/discussion, GET /weather/probabilities,
// GET /weather/town-forecast, GET /avalanche/forecast, GET /avalanche/reports, GET
// /avalanche/discussion, GET /snow/depth, GET /snow/season, GET /history, GET /weather/accuracy, GET and POST /areas, PATCH and DELETE /areas/{id}, PUT /areas/{id}/elevations, GET and PUT /areas/alert-choices, PUT /areas/{id}/alert-choices, GET /push/key, GET and POST /push/devices, DELETE /push/devices/{id}, POST /push/devices/{id}/test, GET /areas/{id}/glance and /summary, GET /forecast-scores/benchmark, GET /avalanche/zones, GET /location/forecast-point, GET /places/search, GET /admin/status, and GET and POST /invites, and POST /invites/welcome, /invites/remove and /invites/caic-discussion, called from the Next.js server only. The base URL comes from the caller (app/forecast/load.ts reads MEDI_API_URL);
// fetch is passed in so unit tests run without a network.
import type {
  ApiConditions,
  ApiDailyModel,
  ApiDiscussion,
  ApiForecast,
  ApiHourlyModel,
  ApiWaterAdjustment,
  ModelKind,
  DiscussionResult,
  ForecastDiscussionSource,
  ForecastResult,
  SnowRatioSource,
  Value,
  WeatherForecastSource,
} from "../app/forecast/forecast";
import { SNOW_RATIO_SOURCES, WATER_ADJUSTMENT_STATUSES } from "../app/forecast/forecast";
import { httpsUrl } from "./https-url";
import type {
  ApiChance,
  ApiDaySnowfall,
  ApiProbabilities,
  ApiProbabilityModel,
  ApiSpread,
  ProbabilityResult,
  WeatherProbabilitySource,
} from "../app/forecast/probabilities";
import type {
  ApiAlert,
  ApiTown,
  ApiTownForecast,
  ApiTownPeriod,
  TownForecastResult,
  TownForecastSource,
} from "../app/forecast/town-forecast";
import {
  AVALANCHE_ORG_URL,
  NOTICE_KINDS,
  RATINGS,
  type ApiAvalancheForecast,
  type ApiAvalancheProblem,
  type ApiDangerBand,
  type ApiDangerDay,
  type AvalancheForecastSource,
  type AvalancheResult,
} from "../app/forecast/avalanche-forecast";
import type {
  ApiPublicReport,
  ApiPublicReports,
  ApiReportedAvalanche,
  PublicReportsResult,
  PublicReportsSource,
} from "../app/forecast/avalanche-reports";
import {
  ACTIVITY_STATUSES,
  SIGNS,
  type ActivityDays,
  type ActivityResult,
  type ActivitySource,
  type ApiActivity,
  type ApiActivityAvalanche,
  type ApiActivityReport,
  type ApiActivitySign,
  type ApiActivitySource,
  type ApiRoseCount,
} from "../app/forecast/recent-avalanches";
import {
  HISTORY_MAX_DAYS,
  type ApiHistoryAvalanche,
  type ApiHistoryDay,
  type ApiHistoryProblem,
  type DaySpan,
  type HistoryResult,
  type HistorySource,
} from "../app/forecast/history";
import type {
  ApiCaicDiscussion,
  ApiRegionalDiscussion,
  CaicDiscussionResult,
  CaicDiscussionSource,
} from "../app/forecast/caic-discussion";
import type {
  ApiSnowDay,
  ApiSnowDepth,
  SnowDepthResult,
  SnowDepthSource,
} from "../app/forecast/measured-depth";
import {
  SEASON_MAX_STATION_MILES,
  type ApiPastSeason,
  type ApiSeasonDay,
  type ApiSeasonSummary,
  type ApiSnowSeason,
  type SeasonNetwork,
  type SnowSeasonResult,
  type SnowSeasonSource,
} from "../app/forecast/season-snowpack";
import type {
  NearbyPlace,
  NearbyPlacesResult,
  NearbyPlacesSource,
  NearbyStation,
  NearbyStations,
  NearbyStationsResult,
  SnowStationsSource,
} from "../app/forecast/nearby";
import type {
  MapStation,
  MapStations,
  MapStationsResult,
  MapStationsSource,
  SnowMapSource,
  SnowPoint,
  SnowPointResult,
  SnowTile,
  SnowTileResult,
} from "../app/forecast/maps";
import {
  ACCURACY_PERIOD_DAYS,
  BC_ATTRIBUTION,
  type AccuracyResult,
  type ApiForecastAccuracy,
  type ApiModelScore,
  type ForecastAccuracySource,
} from "../app/forecast/forecast-accuracy";
import { AREA_ID, AREA_ID_MAX } from "../app/areas/areas";
import {
  readAlertChoices,
  type AlertChoices,
  type AlertChoicesResult,
  type AlertChoicesSource,
  type ChoicesByArea,
  type SetAlertChoicesResult,
} from "../app/notifications/alerts";
import {
  DEVICE_FAILURES,
  DEVICE_ID,
  DEVICES_MAX,
  LABEL_MAX,
  UNAVAILABLE,
  type Device,
  type DeviceAnswer,
  type DevicesSource,
  type Subscription,
} from "../app/notifications/devices";
import type { SharedPlace, SharedPlacesResult, SharedPlacesSource } from "../app/areas/add-place";
import type {
  OfficialPlace,
  OfficialPlacesResult,
  OfficialPlacesSource,
} from "../app/areas/official-places";
import { MAX_STATION_MILES } from "../app/forecast/measured-depth";
import {
  NOTE_MAX,
  NOTE_REFUSALS,
  NOTES_MAX,
  type AddNoteResult,
  type DeleteNoteResult,
  type ModelNote,
  type ModelNotes,
  type ModelNotesResult,
  type ModelNotesSource,
  type NoteDraft,
} from "../app/forecast/model-notes";
import type {
  AvalancheZonesSource,
  DangerLevel,
  LonLat,
  MapZone,
  PlaceLookupResult,
  PlaceLookupSource,
  ZoneSourceCredit,
  ZonesResult,
} from "../app/areas/areas-map";
import {
  queryParams,
  type AvalancheMap,
  type AvalancheMapQuery,
  type AvalancheMapResult,
  type AvalancheMapSource,
  type MapAvalanche,
  type MapGroup,
} from "../app/areas/avalanche-layer";
import type {
  ElevationRequest,
  ElevationsSource,
  SetDefaultResult,
  SetElevationsFailure,
  SetElevationsResult,
} from "../app/areas/elevations";
import type {
  ApiArea,
  AreaElevation,
  AreasResult,
  AreasSource,
  CreateAreaFailure,
  CreateAreaResult,
  DeleteAreaResult,
  NewAreaInput,
  RenameAreaResult,
} from "../app/areas/areas";
import {
  AVALANCHE_STATUSES,
  SKY_WORDS,
  WEEKDAYS,
  type ApiDayGust,
  type ApiGlance,
  type ApiGlanceDay,
  type ApiGlanceElevation,
  type ApiBandDangers,
  type ApiGlanceAvalanche,
  type ApiGlanceSnowpack,
  type ApiGlanceStation,
  type ApiGlanceWeather,
  type ApiLikelyRange,
  type ApiSnowRange,
  type GlanceResult,
  type GlanceSource,
} from "../app/areas/glance";
import {
  SUMMARY_ASPECTS,
  SUMMARY_BANDS,
  SUMMARY_STATUSES,
  type ApiSummary,
  type ApiSummaryPlace,
  type ApiSummarySuggestion,
  type SummaryResult,
  type SummarySource,
} from "../app/areas/summary";
import {
  videoLines,
  type ApiVideo,
  type ApiVideoSummary,
  type VideoSummaryAnswer,
  type VideoSummaryResult,
  type VideoSummarySource,
} from "../app/forecast/video-summary";
import {
  CAIC_ACCESS,
  WELCOMES,
  type InviteChangeResult,
  type InviteFailure,
  type InviteResult,
  type InvitedPerson,
  type InvitesResult,
  type InvitesSource,
} from "../app/invites/invites";
import {
  CAPS,
  JOBS,
  type AdminStatusResult,
  type AdminStatusSource,
  type PlaceCandidate,
  type TomerVideo,
  type CapStatus,
  type JobStatus,
} from "../app/admin/status";
import {
  BC_NETWORK,
  SITE_STATUSES,
  type BenchmarkResult,
  type BenchmarkScore,
  type BenchmarkScores,
  type BenchmarkScoresSource,
  type BenchmarkSite,
  type BenchmarkStation,
} from "../app/benchmark/benchmark";
import { MAX_EMAIL_LENGTH } from "../app/sign-in/session";
import {
  PLACE_KINDS,
  toPlacesFound,
  type PlaceSearchResult,
  type PlaceSearchSource,
} from "../app/search/places";
import type { Coordinates } from "./coordinates";
import { getIdentityToken } from "./identity-token";
import { parseRetryAfter, type RateLimited } from "./rate-limit";

// Cap on how long one forecast may wait for the API, so a hung API can't hold a request open. The
// API looks the point up, then asks Open-Meteo for five models.
export const FORECAST_TIMEOUT_MS = 20_000;
// The discussion's own cap: the API asks NWS for the point's office, then for its latest text.
export const DISCUSSION_TIMEOUT_MS = 15_000;
// The probabilities' own cap: the API looks the point up, then makes two Open-Meteo ensemble
// requests at once, for five ensembles. The page shows the models view while it waits.
export const PROBABILITIES_TIMEOUT_MS = 20_000;
// Fourteen days of hours is 336; a day that changes the clock adds one. More than 16 days is not
// this answer.
export const PROBABILITIES_MAX_HOURS = 24 * 16;
// NWS discussions are a few tens of kB; the API reads at most 2 MB from NWS. Anything longer is
// not a discussion.
export const DISCUSSION_MAX_CHARS = 200_000;
// The town forecast's own cap: the API asks Environment Canada for towns and alerts at once.
export const TOWN_FORECAST_TIMEOUT_MS = 15_000;
// A town forecast has about 13 periods of a few sentences; an alert is a few kB. Longer is not
// this answer.
export const TOWN_MAX_PERIODS = 40;
export const TOWN_MAX_ALERTS = 50;
export const TOWN_TEXT_MAX_CHARS = 50_000;
// The avalanche forecast's own cap: the API looks the zone up on avalanche.org, then gets its
// forecast, each with a 15-second timeout of its own; most answers come from its cache.
export const AVALANCHE_TIMEOUT_MS = 15_000;
// The API reads at most 2 MB of a forecast from avalanche.org; one text field longer than this is
// not a forecast. A forecast has a few problems and two days.
export const AVALANCHE_TEXT_MAX_CHARS = 200_000;
export const AVALANCHE_MAX_PROBLEMS = 10;
// Avalanche Canada sends three days; a week leaves room.
export const AVALANCHE_MAX_DAYS = 7;
export const AVALANCHE_MAX_LIST = 20;
// The public reports' own cap: the API reads one list for all of Canada, mostly from its cache.
export const REPORTS_TIMEOUT_MS = 15_000;
// The avalanche activity's own cap (MEDI-693): a read of the API's store waits at most 10 seconds for a
// collection, then answers with what is stored.
export const ACTIVITY_TIMEOUT_MS = 15_000;
// The API lists at most 200 reports; its counts cover the rest.
export const ACTIVITY_MAX_REPORTS = 200;
// A report's zone, its signs of instability and the source's word for one's strength. Its title and text
// have the public reports' caps. Longer words are cut.
export const ACTIVITY_REGION_MAX_CHARS = 200;
export const ACTIVITY_MAX_SIGNS = 20;
export const ACTIVITY_STRENGTH_MAX_CHARS = 100;
// Eight aspects and "unknown", each with three bands and "unknown".
export const ACTIVITY_MAX_ROSE = 36;
// The avalanche map's own cap (MEDI-695): a read waits at most 10 seconds for a collection, then reads up
// to 536 documents.
export const AVALANCHE_MAP_TIMEOUT_MS = 30_000;
// The API lists at most 500 avalanches, or 256 groups, and cuts a text at 1,000 bytes with an ellipsis.
export const AVALANCHE_MAP_MAX = 500;
export const AVALANCHE_MAP_MAX_GROUPS = 256;
export const AVALANCHE_MAP_TEXT_MAX_CHARS = 1_003;
// CAIC's Regional Discussion's own cap: the API may read robots.txt and two answers from CAIC.
export const CAIC_DISCUSSION_TIMEOUT_MS = 15_000;
// CAIC's discussions run 1,600 to 2,250 characters; this leaves room and still bounds the page.
export const CAIC_DISCUSSION_MAX_CHARS = 50_000;
// The API sends at most 20 reports. The longest comment seen was 2,299 characters; a report with a
// title or comment longer than these is left out.
export const REPORTS_MAX = 20;
export const REPORT_TITLE_MAX_CHARS = 1_000;
export const REPORT_COMMENTS_MAX_CHARS = 20_000;
// The measured snow depth's own cap (MEDI-192): the API reads the station list and one station's
// 30 days, each with a 15-second timeout of its own; most answers come from its cache.
export const SNOW_DEPTH_TIMEOUT_MS = 15_000;
// The API always sends 30 days; more than this is not its answer.
export const SNOW_DEPTH_MAX_DAYS = 60;
// The season snowpack's own cap (MEDI-476): with nothing cached the API reads the station list, up to
// 10 stations' recent water and one station's whole record. It streams in apart from the rest.
export const SNOW_SEASON_TIMEOUT_MS = 20_000;
// The API gives one answer up to 20 seconds, for a season's reads and the snow station.
export const HISTORY_TIMEOUT_MS = 22_000;
// The API sends 10 past seasons plus the highest and lowest; more than this is not its answer.
export const SNOW_SEASON_MAX_PAST = 20;
// The deepest snowpacks on record hold under 200 inches of water; more is not a reading.
export const SNOW_WATER_MAX_INCHES = 500;
// The nearby stations' own cap (MEDI-299): the API reads up to 3 stations at the same time, each
// with its own timeout. The "Right now" line streams in apart from the weather, so this only
// bounds how long its station sentence can stay missing.
export const SNOW_STATIONS_TIMEOUT_MS = 15_000;
// The deepest SNOTEL readings are a few hundred inches; more is not a reading.
export const SNOW_DEPTH_MAX_INCHES = 1_000;
/** The API sends at most 3 stations, and at most 3 that didn't answer from each of 2 networks. */
export const NEARBY_STATIONS_MAX = 6;
/** The most stations GET /snow/stations/map sends. */
export const MAP_STATIONS_MAX = 60;
/** The API gives NOAA 12 seconds in all for one answer. */
export const SNOW_MAP_TIMEOUT_MS = 15_000;
/** The API's own cap on a picture. */
export const SNOW_TILE_MAX_BYTES = 4 * 1024 * 1024;
/** Farther from 0 than any air temperature in the US or Canada, in degrees F. */
export const AIR_TEMP_MAX_F = 150;
/** The API waits up to 3 s for Photon, then 8 s for the places' elevations. */
export const NEARBY_PLACES_TIMEOUT_MS = 15_000;
/** The API sends at most 5 nearby places. */
export const NEARBY_PLACES_MAX = 5;
// The official places within a mile of a point (MEDI-842), from the API's memory.
export const SHARED_PLACES_TIMEOUT_MS = 10_000;
/** The most shared places the API sends. */
export const SHARED_PLACES_MAX = 5;
// The official places (MEDI-845), from the API's memory: all of them, which the page waits for, or the
// ones near a point (MEDI-846).
export const OFFICIAL_PLACES_TIMEOUT_MS = 5_000;
/** Far more than the 287 the API has, so a broken answer can't swell the page. */
export const OFFICIAL_PLACES_MAX = 1_000;
// The forecast accuracy's own cap (MEDI-346): the API reads the nearest station and its stored
// scores. The page shows the rest of the forecast while it waits.
export const ACCURACY_TIMEOUT_MS = 15_000;
// Eight models today; more than this is not the API's answer.
export const ACCURACY_MAX_MODELS = 20;
// A day's water gap is a few tenths of an inch; more than this is not a score.
export const ACCURACY_MAX_INCHES = 100;
// The saved areas' caps (MEDI-97): the list is one Firestore read. A new area waits for the
// point's location lookup, which can take several seconds the first time.
export const AREAS_TIMEOUT_MS = 10_000;
export const CREATE_AREA_TIMEOUT_MS = 20_000;
// The API keeps at most 25 areas of names up to 60 characters; these leave room and still bound
// the page.
export const AREAS_MAX = 100;
export const AREA_TEXT_MAX_CHARS = 200;
// An area's line on the dashboard (MEDI-135): the API reads the area, looks its point up, then asks
// for the snow and wind (mostly cached) and the avalanche forecast at once.
export const AREA_GLANCE_TIMEOUT_MS = 20_000;
// An area's summary (MEDI-185): the API builds the sources, then waits for Claude, which has a
// 30-second timeout and one retry of its own. The summary has its own call so the rest waits for none of it.
export const AREA_SUMMARY_TIMEOUT_MS = 45_000;
// The API keeps a summary to 700 characters and each reason or list item to 300; these leave room.
export const SUMMARY_TEXT_MAX_CHARS = 2_000;
export const SUMMARY_MAX_ITEMS = 40;
// Place search (MEDI-310): the API gives Photon 3 seconds, so 5 leaves room and still answers a
// typing user quickly.
export const PLACES_TIMEOUT_MS = 5_000;
// The Areas map's zones (MEDI-323): the API answers from its own copy, refreshed every 30 minutes,
// and asks avalanche.org and Avalanche Canada at once when the copy is old.
export const AVALANCHE_ZONES_TIMEOUT_MS = 15_000;
// The recorded answers hold about 120 zones and 40,000 points; these leave room and still bound
// the page.
export const ZONES_MAX = 1_000;
export const ZONE_POINTS_MAX = 400_000;
// A clicked point's place name and elevation: USGS and OpenStreetMap, asked at once.
export const PLACE_LOOKUP_TIMEOUT_MS = 15_000;

/** Inviting reads and writes the list (5 s each) and sends an email (10 s) before it answers. */
export const INVITES_TIMEOUT_MS = 10_000;
// The Admin page's status (MEDI-609): the API reads Firestore, for at most 5 s after its sign-in check.
export const ADMIN_STATUS_TIMEOUT_MS = 10_000;
// A person's devices (MEDI-588). A test waits up to 10 s for the browser maker's push server.
export const DEVICES_TIMEOUT_MS = 10_000;
export const DEVICE_TEST_TIMEOUT_MS = 20_000;
// The benchmark scores (MEDI-369): one scores call per site, each as slow as an area's first one.
export const BENCHMARK_TIMEOUT_MS = 30_000;
export const INVITE_TIMEOUT_MS = 25_000;
/** The most the API reads. The page adds at most 100, but the invite command has no cap. */
export const INVITES_MAX = 3_000;
/** The most candidate official places the API lists. */
export const CANDIDATES_MAX = 50;

type Fetch = (input: string, init?: RequestInit) => Promise<Response>;

/**
 * Thrown when the API refuses the session: 401 when its token is missing, expired or no longer
 * accepted, 403 `not_invited` when the email has left the invite list. The forecast page turns it
 * into a redirect to sign-in instead of a "couldn't load" message.
 */
export class SignedOutError extends Error {
  constructor(readonly reason: "expired" | "not-invited" = "expired") {
    super(`the API refused the session: ${reason}`);
    this.name = "SignedOutError";
  }
}

export type MediApiClientOptions = {
  baseUrl: string | undefined;
  fetch: Fetch;
  /** The Firebase ID token from the session cookie, sent as `Authorization: Bearer`. */
  token?: string | undefined;
  /**
   * MEDI_API_AUDIENCE: when set, each call also carries a Google identity token for it in
   * X-Serverless-Authorization (the API is a private Cloud Run service). Unset: local Compose.
   */
  audience?: string | undefined;
  timeoutMs?: number;
  discussionTimeoutMs?: number;
  probabilitiesTimeoutMs?: number;
  townForecastTimeoutMs?: number;
  avalancheTimeoutMs?: number;
  reportsTimeoutMs?: number;
  activityTimeoutMs?: number;
  caicDiscussionTimeoutMs?: number;
  snowDepthTimeoutMs?: number;
  snowSeasonTimeoutMs?: number;
  historyTimeoutMs?: number;
  snowStationsTimeoutMs?: number;
  accuracyTimeoutMs?: number;
  areasTimeoutMs?: number;
  createAreaTimeoutMs?: number;
  devicesTimeoutMs?: number;
  log?: (message: string) => void;
};

export type MediApiClient = WeatherForecastSource &
  ForecastDiscussionSource &
  WeatherProbabilitySource &
  TownForecastSource &
  AvalancheForecastSource &
  PublicReportsSource &
  ActivitySource &
  CaicDiscussionSource &
  SnowDepthSource &
  SnowSeasonSource &
  HistorySource &
  SnowStationsSource &
  NearbyPlacesSource &
  SharedPlacesSource &
  OfficialPlacesSource &
  ForecastAccuracySource &
  AreasSource &
  ElevationsSource &
  AlertChoicesSource &
  DevicesSource &
  GlanceSource &
  SummarySource &
  VideoSummarySource &
  ModelNotesSource &
  PlaceSearchSource &
  InvitesSource &
  AdminStatusSource &
  BenchmarkScoresSource &
  AvalancheZonesSource &
  AvalancheMapSource &
  PlaceLookupSource &
  SnowMapSource &
  MapStationsSource;

/**
 * What one call to the API came back with: a JSON body, an HTTP error with its code, or nothing.
 * A refused session is none of these: it throws SignedOutError.
 */
type Answer =
  | { kind: "body"; body: unknown }
  | { kind: "error"; status: number; code: string | undefined; retryAfterSeconds: number | null }
  | { kind: "none" };

/** The codes of the API's 400 for a list of elevations it won't take. */
const ELEVATION_REFUSALS: SetElevationsFailure[] = [
  "too_many_elevations",
  "invalid_elevation",
  "invalid_elevation_label",
];

/** The answer as a RateLimited result when it is the API's 429 rate_limited, else null. */
function rateLimited(answer: Answer): RateLimited | null {
  if (answer.kind !== "error" || answer.status !== 429 || answer.code !== "rate_limited") {
    return null;
  }
  return { ok: false, failure: "rate_limited", retryAfterSeconds: answer.retryAfterSeconds };
}

export function createMediApiClient(options: MediApiClientOptions): MediApiClient {
  const {
    fetch,
    timeoutMs = FORECAST_TIMEOUT_MS,
    discussionTimeoutMs = DISCUSSION_TIMEOUT_MS,
    probabilitiesTimeoutMs = PROBABILITIES_TIMEOUT_MS,
    townForecastTimeoutMs = TOWN_FORECAST_TIMEOUT_MS,
    avalancheTimeoutMs = AVALANCHE_TIMEOUT_MS,
    reportsTimeoutMs = REPORTS_TIMEOUT_MS,
    activityTimeoutMs = ACTIVITY_TIMEOUT_MS,
    caicDiscussionTimeoutMs = CAIC_DISCUSSION_TIMEOUT_MS,
    snowDepthTimeoutMs = SNOW_DEPTH_TIMEOUT_MS,
    snowSeasonTimeoutMs = SNOW_SEASON_TIMEOUT_MS,
    historyTimeoutMs = HISTORY_TIMEOUT_MS,
    snowStationsTimeoutMs = SNOW_STATIONS_TIMEOUT_MS,
    accuracyTimeoutMs = ACCURACY_TIMEOUT_MS,
    areasTimeoutMs = AREAS_TIMEOUT_MS,
    createAreaTimeoutMs = CREATE_AREA_TIMEOUT_MS,
    devicesTimeoutMs = DEVICES_TIMEOUT_MS,
    log = () => {},
    token,
  } = options;
  const headers: Record<string, string> = { accept: "application/json" };
  if (token) headers.authorization = `Bearer ${token}`;
  const baseUrl = options.baseUrl?.trim();
  const audience = options.audience?.trim();

  /** The API URL for `path`, or undefined (logged) when MEDI_API_URL is missing or invalid. */
  function apiUrl(path: string): URL | undefined {
    if (!baseUrl) {
      log("MEDI_API_URL is not set; cannot call the API");
      return undefined;
    }
    try {
      return new URL(path, baseUrl);
    } catch {
      log("MEDI_API_URL is not a valid URL");
      return undefined;
    }
  }

  /** Calls the API. `name` starts each log line, such as "weather forecast". */
  async function send(
    url: URL | undefined,
    name: string,
    wait: number,
    init: {
      method?: string;
      body?: string;
      signal?: AbortSignal | undefined;
      /** For an answer that isn't JSON: its type, and how to read it. */
      picture?: { type: string; read: (response: Response) => Promise<unknown> };
    } = {},
  ): Promise<Answer> {
    if (!url) return { kind: "none" };
    const callHeaders: Record<string, string> =
      init.body === undefined ? { ...headers } : { ...headers, "content-type": "application/json" };
    if (init.picture) callHeaders.accept = init.picture.type;
    if (audience) {
      // No identity token, no call: the private API would refuse it anyway.
      const identity = await getIdentityToken(audience, { fetch, log });
      if (!identity) {
        log(`${name} not sent: no identity token`);
        return { kind: "none" };
      }
      callHeaders["x-serverless-authorization"] = `Bearer ${identity}`;
    }
    let response: Response;
    try {
      response = await fetch(url.toString(), {
        method: init.method ?? "GET",
        headers: callHeaders,
        ...(init.body === undefined ? {} : { body: init.body }),
        cache: "no-store",
        signal: init.signal
          ? AbortSignal.any([init.signal, AbortSignal.timeout(wait)])
          : AbortSignal.timeout(wait),
      });
    } catch (error) {
      // The caller dropped it: nothing failed.
      if (init.signal?.aborted) return { kind: "none" };
      log(`${name} request failed: ${error instanceof Error ? error.name : "unknown"}`);
      return { kind: "none" };
    }
    if (!response.ok) {
      const code = await errorCode(response);
      // Every route answers 401 without a valid sign-in (ADR-0062). That is not a load failure. A 401
      // without the API's own code is Cloud Run refusing the identity token, which is one.
      if (response.status === 401 && code === "unauthenticated") throw new SignedOutError();
      if (response.status === 403 && code === "not_invited") {
        throw new SignedOutError("not-invited");
      }
      return {
        kind: "error",
        status: response.status,
        code,
        retryAfterSeconds: parseRetryAfter(response.headers.get("retry-after")),
      };
    }
    // DELETE answers 204 with no body.
    if (response.status === 204) return { kind: "body", body: null };
    try {
      const body: unknown = await (init.picture ? init.picture.read(response) : response.json());
      return { kind: "body", body };
    } catch {
      if (init.signal?.aborted) return { kind: "none" };
      log(`${name} returned a body that is not ${init.picture?.type ?? "JSON"}`);
      return { kind: "none" };
    }
  }

  /** Every area's alert choices, from a GET or from a PUT of the same choices to all of them. */
  async function alertChoicesOfAll(
    name: string,
    init?: { method: string; body: string },
  ): Promise<AlertChoicesResult> {
    const answer = await send(apiUrl("/areas/alert-choices"), name, areasTimeoutMs, init);
    if (answer.kind === "none") return { ok: false };
    // 429 rate_limited is said as such. 503 areas_unavailable, a 400 and anything else: no answer.
    if (answer.kind === "error") {
      log(`${name} returned HTTP ${answer.status}`);
      return rateLimited(answer) ?? { ok: false };
    }
    const choices = toChoicesByArea(answer.body);
    if (!choices) {
      log(`${name} returned an unexpected shape`);
      return { ok: false };
    }
    return { ok: true, choices };
  }

  /** Calls one of the device routes. `read` checks the body, and undefined is an odd one. */
  async function sendDevice<T>(
    name: string,
    path: string,
    read: (body: unknown) => T | undefined,
    init?: { method: string; body?: string },
    wait = devicesTimeoutMs,
  ): Promise<DeviceAnswer<T>> {
    const answer = await send(apiUrl(path), name, wait, init);
    if (answer.kind === "none") return UNAVAILABLE;
    if (answer.kind === "error") {
      const failure = DEVICE_FAILURES.find((code) => code === answer.code);
      if (failure) return { ok: false, failure };
      log(`${name} returned HTTP ${answer.status}`);
      return rateLimited(answer) ?? UNAVAILABLE;
    }
    const value = read(answer.body);
    if (value === undefined) {
      log(`${name} returned an unexpected shape`);
      return UNAVAILABLE;
    }
    return { ok: true, ...value };
  }

  /** Why the API refused a change to the invite list. The log never holds the email. */
  function inviteFailure(
    name: string,
    answer: { status: number; code: string | undefined },
  ): InviteFailure {
    const refusals: Record<number, InviteFailure[]> = {
      400: ["invalid_email", "own_invite"],
      404: ["invite_not_found"],
      409: ["invite_limit", "caic_limit", "caic_setting"],
    };
    const refusal = refusals[answer.status]?.find((code) => code === answer.code);
    if (!refusal) log(`${name} returned HTTP ${answer.status}`);
    return refusal ?? "unavailable";
  }

  /** A change to the invite list that answers 204. */
  async function changeInvite(
    name: string,
    path: string,
    body: { email: string; on?: boolean },
  ): Promise<InviteChangeResult> {
    const answer = await send(apiUrl(path), name, INVITES_TIMEOUT_MS, {
      method: "POST",
      body: JSON.stringify(body),
    });
    if (answer.kind === "none") return { ok: false, failure: "unconfirmed" };
    if (answer.kind === "error") return { ok: false, failure: inviteFailure(name, answer) };
    return { ok: true };
  }

  /** Invites, or sends the welcome email again: both send an email and answer alike. */
  async function sendInvite(name: string, path: string, email: string): Promise<InviteResult> {
    const answer = await send(apiUrl(path), name, INVITE_TIMEOUT_MS, {
      method: "POST",
      body: JSON.stringify({ email }),
    });
    if (answer.kind === "none") return { ok: false, failure: "unconfirmed" };
    if (answer.kind === "error") return { ok: false, failure: inviteFailure(name, answer) };
    const welcome = isRecord(answer.body) ? answer.body.welcome : undefined;
    // The person is invited whatever this says, so an odd value only means no email to speak of.
    return { ok: true, welcome: WELCOMES.find((w) => w === welcome) ?? "failed" };
  }

  /** The official places near a point, each with its distance, from either route's answer. */
  async function sharedPlaces(
    asked: Promise<Answer>,
    name: string,
    most: number,
  ): Promise<SharedPlacesResult> {
    const answer = await asked;
    if (answer.kind === "none") return { ok: false };
    if (answer.kind === "error") {
      log(`${name} returned HTTP ${answer.status}`);
      return rateLimited(answer) ?? { ok: false };
    }
    const places = toSharedPlaces(answer.body, most);
    if (!places) {
      log(`${name} returned an unexpected shape`);
      return { ok: false };
    }
    return { ok: true, places };
  }

  /** GET `path` for the point, at `elevationFeet` when it is given (MEDI-350). */
  function get(
    path: string,
    coordinates: Coordinates,
    name: string,
    wait: number,
    elevationFeet: number | null = null,
    signal?: AbortSignal,
  ) {
    const url = apiUrl(path);
    url?.searchParams.set("latitude", String(coordinates.latitude));
    url?.searchParams.set("longitude", String(coordinates.longitude));
    if (elevationFeet !== null && Number.isFinite(elevationFeet)) {
      url?.searchParams.set("elevationFeet", String(Math.round(elevationFeet)));
    }
    return send(url, name, wait, { signal });
  }

  return {
    async getWeatherForecast(
      coordinates: Coordinates,
      elevationFeet: number | null = null,
    ): Promise<ForecastResult> {
      const unavailable = { ok: false, failure: "unavailable" } as const;
      const name = "weather forecast";
      const answer = await get("/weather/forecast", coordinates, name, timeoutMs, elevationFeet);
      if (answer.kind === "none") return unavailable;

      // 404 {"code":"not_covered"}: outside the US and Canada. 503 {"code":"daily_limit"}: the
      // API's daily Open-Meteo cap is reached. Any other failure, 400 included, is "unavailable":
      // the page checks the coordinates before it calls.
      if (answer.kind === "error") {
        if (answer.status === 404 && answer.code === "not_covered") {
          return { ok: false, failure: "not_covered" };
        }
        if (answer.status === 503 && answer.code === "daily_limit") {
          return { ok: false, failure: "daily_limit" };
        }
        log(`${name} returned HTTP ${answer.status}`);
        // 429 {"code":"rate_limited"}: the user's per-minute limit (MEDI-487).
        return rateLimited(answer) ?? unavailable;
      }

      const forecast = toApiForecast(answer.body);
      if (!forecast) {
        log(`${name} returned an unexpected shape`);
        return unavailable;
      }
      return { ok: true, forecast };
    },

    async getForecastDiscussion(coordinates: Coordinates): Promise<DiscussionResult> {
      const unavailable = { ok: false, failure: "unavailable" } as const;
      const name = "forecast discussion";
      const answer = await get("/weather/discussion", coordinates, name, discussionTimeoutMs);
      if (answer.kind === "none") return unavailable;

      // 404 {"code":"not_covered"}: NWS doesn't cover the point. 502 {"code":"source_failed"}
      // and any other failure: "unavailable".
      if (answer.kind === "error") {
        if (answer.status === 404 && answer.code === "not_covered") {
          return { ok: false, failure: "not_covered" };
        }
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? unavailable;
      }

      const discussion = toApiDiscussion(answer.body);
      if (!discussion) {
        log(`${name} returned an unexpected shape`);
        return unavailable;
      }
      return { ok: true, discussion };
    },

    async getWeatherProbabilities(
      coordinates: Coordinates,
      elevationFeet: number | null = null,
    ): Promise<ProbabilityResult> {
      const unavailable = { ok: false, failure: "unavailable" } as const;
      const name = "weather probabilities";
      const answer = await get(
        "/weather/probabilities",
        coordinates,
        name,
        probabilitiesTimeoutMs,
        elevationFeet,
      );
      if (answer.kind === "none") return unavailable;

      // The same errors as the forecast: 404 not_covered, 503 daily_limit, anything else
      // "unavailable".
      if (answer.kind === "error") {
        if (answer.status === 404 && answer.code === "not_covered") {
          return { ok: false, failure: "not_covered" };
        }
        if (answer.status === 503 && answer.code === "daily_limit") {
          return { ok: false, failure: "daily_limit" };
        }
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? unavailable;
      }

      const probabilities = toApiProbabilities(answer.body);
      if (!probabilities) {
        log(`${name} returned an unexpected shape`);
        return unavailable;
      }
      return { ok: true, probabilities };
    },

    async getTownForecast(coordinates: Coordinates): Promise<TownForecastResult> {
      const unavailable = { ok: false, failure: "unavailable" } as const;
      const name = "town forecast";
      const answer = await get("/weather/town-forecast", coordinates, name, townForecastTimeoutMs);
      if (answer.kind === "none") return unavailable;

      // 404 {"code":"not_covered"}: the API doesn't count the point as Canadian. 502
      // {"code":"source_failed"} (both parts failed) and any other failure: "unavailable".
      if (answer.kind === "error") {
        if (answer.status === 404 && answer.code === "not_covered") {
          return { ok: false, failure: "not_covered" };
        }
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? unavailable;
      }

      const townForecast = toApiTownForecast(answer.body);
      if (!townForecast) {
        log(`${name} returned an unexpected shape`);
        return unavailable;
      }
      return { ok: true, townForecast };
    },

    async getAvalancheForecast(coordinates: Coordinates): Promise<AvalancheResult> {
      const unavailable = { ok: false, failure: "unavailable" } as const;
      const name = "avalanche forecast";
      const answer = await get("/avalanche/forecast", coordinates, name, avalancheTimeoutMs);
      if (answer.kind === "none") return unavailable;

      // 404 {"code":"no_zone" | "off_season" | "no_forecast"}: nothing to show for the point. 502
      // {"code":"source_failed"} and any other failure: "unavailable".
      if (answer.kind === "error") {
        const code = answer.code;
        if (
          answer.status === 404 &&
          (code === "no_zone" || code === "off_season" || code === "no_forecast")
        ) {
          return { ok: false, failure: code };
        }
        log(`${name} returned HTTP ${answer.status}`);
        // 429 {"code":"rate_limited"}: the user's per-minute limit (MEDI-487).
        return rateLimited(answer) ?? unavailable;
      }

      const forecast = toApiAvalancheForecast(answer.body);
      if (!forecast) {
        log(`${name} returned an unexpected shape`);
        return unavailable;
      }
      return { ok: true, forecast };
    },

    async getPublicReports(coordinates: Coordinates): Promise<PublicReportsResult> {
      const name = "public avalanche reports";
      const answer = await get("/avalanche/reports", coordinates, name, reportsTimeoutMs);
      if (answer.kind === "none") return { ok: false };
      // 502 {"code":"source_failed"} and any other failure: the section says it couldn't load.
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false };
      }
      const reports = toApiPublicReports(answer.body);
      if (!reports) {
        log(`${name} returned an unexpected shape`);
        return { ok: false };
      }
      return { ok: true, reports };
    },

    async getAvalancheActivity(
      coordinates: Coordinates,
      days: ActivityDays,
    ): Promise<ActivityResult> {
      const name = "avalanche activity";
      const path = `/avalanche/activity?days=${days}`;
      const answer = await get(path, coordinates, name, activityTimeoutMs);
      if (answer.kind === "none") return { ok: false };
      // 503 {"code":"store_unavailable"} and any other failure: the block says it couldn't load.
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false };
      }
      const activity = toApiActivity(answer.body);
      if (!activity) {
        log(`${name} returned an unexpected shape`);
        return { ok: false };
      }
      return { ok: true, activity };
    },

    async getAvalancheMap(
      query: AvalancheMapQuery,
      signal?: AbortSignal,
    ): Promise<AvalancheMapResult> {
      const name = "avalanche map";
      const url = apiUrl("/avalanche/map");
      if (url) url.search = queryParams(query).toString();
      const answer = await send(url, name, AVALANCHE_MAP_TIMEOUT_MS, { signal });
      if (answer.kind === "none") return { ok: false };
      // 400, 503 {"code":"store_unavailable"} and any other failure: the layer says it couldn't load.
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false };
      }
      const map = toAvalancheMap(answer.body);
      if (!map) {
        log(`${name} returned an unexpected shape`);
        return { ok: false };
      }
      return { ok: true, map };
    },

    async getCaicDiscussion(coordinates: Coordinates): Promise<CaicDiscussionResult> {
      const name = "CAIC regional discussion";
      const answer = await get("/avalanche/discussion", coordinates, name, caicDiscussionTimeoutMs);
      if (answer.kind === "none") return { ok: false };
      // 404 {"code":"not_caic"} and any other failure: the section shows the link and says so.
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false };
      }
      const parsed = toApiCaicDiscussion(answer.body);
      if (!parsed) {
        log(`${name} returned an unexpected shape`);
        return { ok: false };
      }
      return { ok: true, answer: parsed };
    },

    async getSnowDepth(coordinates: Coordinates): Promise<SnowDepthResult> {
      const unavailable = { ok: false, failure: "unavailable" } as const;
      const name = "snow depth";
      const answer = await get("/snow/depth", coordinates, name, snowDepthTimeoutMs);
      if (answer.kind === "none") return unavailable;
      // 404 {"code":"no_station"}: no SNOTEL station within 25 miles. 502 {"code":"source_failed"}
      // and any other failure: "unavailable".
      if (answer.kind === "error") {
        if (answer.status === 404 && answer.code === "no_station") {
          return { ok: false, failure: "no_station" };
        }
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? unavailable;
      }
      const depth = toApiSnowDepth(answer.body);
      if (!depth) {
        log(`${name} returned an unexpected shape`);
        return unavailable;
      }
      return { ok: true, depth };
    },

    async getSnowSeason(coordinates: Coordinates): Promise<SnowSeasonResult> {
      const unavailable = { ok: false, failure: "unavailable" } as const;
      const name = "snow season";
      const answer = await get("/snow/season", coordinates, name, snowSeasonTimeoutMs);
      if (answer.kind === "none") return unavailable;
      // 404 {"code":"no_station"}: no station with a recent reading and a normal within 50 miles.
      // 502 {"code":"source_failed"} and any other failure: "unavailable".
      if (answer.kind === "error") {
        if (answer.status === 404 && answer.code === "no_station") {
          return { ok: false, failure: "no_station" };
        }
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? unavailable;
      }
      const season = toApiSnowSeason(answer.body);
      if (!season) {
        log(`${name} returned an unexpected shape`);
        return unavailable;
      }
      return { ok: true, season };
    },

    async getHistory(coordinates: Coordinates, { from, to }: DaySpan): Promise<HistoryResult> {
      const unavailable = { ok: false, failure: "unavailable" } as const;
      const name = "history";
      const path = `/history?from=${from}&to=${to}`;
      const answer = await get(path, coordinates, name, historyTimeoutMs);
      if (answer.kind === "none") return unavailable;
      // 503 {"code":"daily_limit"}: the day's reads for everyone are used up. 503
      // {"code":"history_unavailable"}, a 400 and any other failure: "unavailable".
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        if (answer.status === 503 && answer.code === "daily_limit") {
          return { ok: false, failure: "daily_limit" };
        }
        return rateLimited(answer) ?? unavailable;
      }
      const days = toApiHistoryDays(answer.body);
      if (!days || days[0]?.date !== from || days.at(-1)?.date !== to) {
        log(`${name} returned an unexpected shape`);
        return unavailable;
      }
      return { ok: true, days };
    },

    async getNearbyStations(coordinates: Coordinates): Promise<NearbyStationsResult> {
      const name = "snow stations";
      const answer = await get("/snow/stations", coordinates, name, snowStationsTimeoutMs);
      if (answer.kind === "none") return { ok: false };
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false };
      }
      const stations = toNearbyStations(answer.body);
      if (!stations) {
        log(`${name} returned an unexpected shape`);
        return { ok: false };
      }
      return { ok: true, ...stations };
    },

    async getMapStations(
      coordinates: Coordinates,
      signal?: AbortSignal,
    ): Promise<MapStationsResult> {
      const name = "snow stations for the map";
      const answer = await get(
        "/snow/stations/map",
        coordinates,
        name,
        snowStationsTimeoutMs,
        null,
        signal,
      );
      if (answer.kind === "none") return { ok: false };
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false };
      }
      const stations = toMapStations(answer.body);
      if (!stations) {
        log(`${name} returned an unexpected shape`);
        return { ok: false };
      }
      return { ok: true, ...stations };
    },

    async getSnowPoint(coordinates: Coordinates, signal?: AbortSignal): Promise<SnowPointResult> {
      const name = "snow map point";
      const wait = SNOW_MAP_TIMEOUT_MS;
      const answer = await get("/snow/map/point", coordinates, name, wait, null, signal);
      if (answer.kind === "none") return { ok: false };
      // 502 {"code":"source_failed"}: NOAA didn't answer.
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false };
      }
      const point = toSnowPoint(answer.body);
      if (!point) {
        log(`${name} returned an unexpected shape`);
        return { ok: false };
      }
      return { ok: true, point };
    },

    async getSnowTile({ layer, z, x, y }: SnowTile, signal?: AbortSignal): Promise<SnowTileResult> {
      const name = "snow map tile";
      const answer = await send(
        apiUrl(`/snow/map/${layer}/${z}/${x}/${y}`),
        name,
        SNOW_MAP_TIMEOUT_MS,
        { signal, picture: { type: "image/png", read: readPng } },
      );
      if (answer.kind === "none") return { ok: false };
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false };
      }
      return { ok: true, png: answer.body as Uint8Array<ArrayBuffer> };
    },

    async getNearbyPlaces(coordinates: Coordinates): Promise<NearbyPlacesResult> {
      const name = "nearby places";
      const answer = await get("/places/around", coordinates, name, NEARBY_PLACES_TIMEOUT_MS);
      if (answer.kind === "none") return { ok: false };
      // 503 search_unavailable and anything else: the list says the places didn't load.
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false };
      }
      const places = toNearbyPlaces(answer.body);
      if (!places) {
        log(`${name} returned an unexpected shape`);
        return { ok: false };
      }
      return { ok: true, places };
    },

    getSharedPlaces(coordinates: Coordinates): Promise<SharedPlacesResult> {
      const name = "shared places";
      const asked = get("/places/nearby", coordinates, name, SHARED_PLACES_TIMEOUT_MS);
      return sharedPlaces(asked, name, SHARED_PLACES_MAX);
    },

    getOfficialPlacesNear(coordinates: Coordinates, miles: number): Promise<SharedPlacesResult> {
      const name = "official places near a point";
      const url = apiUrl("/places/official");
      url?.searchParams.set("latitude", String(coordinates.latitude));
      url?.searchParams.set("longitude", String(coordinates.longitude));
      url?.searchParams.set("radiusMiles", String(miles));
      const asked = send(url, name, OFFICIAL_PLACES_TIMEOUT_MS);
      return sharedPlaces(asked, name, OFFICIAL_PLACES_MAX);
    },

    async getOfficialPlaces(): Promise<OfficialPlacesResult> {
      const name = "official places";
      const answer = await send(apiUrl("/places/official"), name, OFFICIAL_PLACES_TIMEOUT_MS);
      if (answer.kind === "none") return { ok: false };
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false };
      }
      const places = toOfficialPlaces(answer.body);
      if (!places) {
        log(`${name} returned an unexpected shape`);
        return { ok: false };
      }
      return { ok: true, places };
    },

    async getForecastAccuracy(coordinates: Coordinates): Promise<AccuracyResult> {
      const unavailable = { ok: false, failure: "unavailable" } as const;
      const name = "forecast accuracy";
      const answer = await get("/weather/accuracy", coordinates, name, accuracyTimeoutMs);
      if (answer.kind === "none") return unavailable;
      // 404 {"code":"no_station"}: no SNOTEL station within 25 miles. 404
      // {"code":"not_enough_data"}: too few scored days. Anything else, a 404 with no code
      // included (the API has no such route), is "unavailable": the page asks only when the
      // section is switched on, so a missing route is a fault to show, not a state to hide.
      if (answer.kind === "error") {
        if (answer.status === 404) {
          if (answer.code === "no_station" || answer.code === "not_enough_data") {
            return { ok: false, failure: answer.code };
          }
        }
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? unavailable;
      }
      const accuracy = toApiForecastAccuracy(answer.body);
      if (!accuracy) {
        log(`${name} returned an unexpected shape`);
        return unavailable;
      }
      return { ok: true, accuracy };
    },

    async getBenchmarkScores(): Promise<BenchmarkResult> {
      const unavailable = { ok: false, failure: "unavailable" } as const;
      const name = "benchmark scores";
      const answer = await send(apiUrl("/forecast-scores/benchmark"), name, BENCHMARK_TIMEOUT_MS);
      if (answer.kind === "none") return unavailable;
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? unavailable;
      }
      const scores = toBenchmarkScores(answer.body);
      if (!scores) {
        log(`${name} returned an unexpected shape`);
        return unavailable;
      }
      return { ok: true, scores };
    },

    async listAreas(): Promise<AreasResult> {
      const name = "saved areas";
      const answer = await send(apiUrl("/areas"), name, areasTimeoutMs);
      if (answer.kind === "none") return { ok: false };
      // 429 {"code":"rate_limited"}: the user's per-minute limit, said as such (MEDI-487). 503
      // {"code":"areas_unavailable"} and any other failure: the page says they didn't load.
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false };
      }
      const areas = toApiAreas(answer.body);
      if (!areas) {
        log(`${name} returned an unexpected shape`);
        return { ok: false };
      }
      return { ok: true, areas };
    },

    async createArea(input: NewAreaInput): Promise<CreateAreaResult> {
      const name = "new area";
      const body = JSON.stringify({
        name: input.name,
        latitude: input.latitude,
        longitude: input.longitude,
        // JSON leaves out the ones that aren't there.
        placeId: input.placeId,
        elevations: input.elevations,
      });
      const answer = await send(apiUrl("/areas"), name, createAreaTimeoutMs, {
        method: "POST",
        body,
      });
      if (answer.kind === "none") return { ok: false, failure: "unavailable" };
      // 400 invalid_name, invalid_point or place_not_found, or one of three codes for elevations it
      // won't take; 409 area_limit or place_already_saved; 422 not_covered. 502 (the point's
      // lookup failed), 503 areas_unavailable and anything else: "unavailable".
      if (answer.kind === "error") {
        if (answer.status === 400 && ELEVATION_REFUSALS.some((code) => code === answer.code)) {
          return { ok: false, failure: "invalid_elevation" };
        }
        const refusals: Record<number, CreateAreaFailure[]> = {
          400: ["invalid_name", "invalid_point", "place_not_found"],
          409: ["area_limit", "place_already_saved"],
          422: ["not_covered"],
        };
        const failure = refusals[answer.status]?.find((code) => code === answer.code);
        if (failure) return { ok: false, failure };
        log(`${name} returned HTTP ${answer.status}`);
        return { ok: false, failure: "unavailable" };
      }
      const area = toApiArea(answer.body);
      if (!area) {
        log(`${name} returned an unexpected shape`);
        return { ok: false, failure: "unavailable" };
      }
      return { ok: true, area };
    },

    async renameArea(id: string, newName: string): Promise<RenameAreaResult> {
      const name = "area rename";
      // An id that isn't plain could change the URL's path ("..": another route), so it is no area.
      if (!AREA_ID.test(id)) return { ok: false, failure: "not_found" };
      const answer = await send(apiUrl(`/areas/${id}`), name, areasTimeoutMs, {
        method: "PATCH",
        body: JSON.stringify({ name: newName }),
      });
      if (answer.kind === "none") return { ok: false, failure: "unavailable" };
      // 400 invalid_name, 404 not_found. 503 areas_unavailable and anything else: "unavailable".
      if (answer.kind === "error") {
        if (answer.status === 404 && answer.code === "not_found") {
          return { ok: false, failure: "not_found" };
        }
        if (answer.status === 400 && answer.code === "invalid_name") {
          return { ok: false, failure: "invalid_name" };
        }
        log(`${name} returned HTTP ${answer.status}`);
        return { ok: false, failure: "unavailable" };
      }
      const area = toApiArea(answer.body);
      if (!area) {
        log(`${name} returned an unexpected shape`);
        return { ok: false, failure: "unavailable" };
      }
      return { ok: true, area };
    },

    async setAreaElevations(
      id: string,
      elevations: ElevationRequest[],
    ): Promise<SetElevationsResult> {
      const name = "area elevations";
      if (!AREA_ID.test(id)) return { ok: false, failure: "not_found" };
      const answer = await send(apiUrl(`/areas/${id}/elevations`), name, areasTimeoutMs, {
        method: "PUT",
        body: JSON.stringify({ elevations }),
      });
      if (answer.kind === "none") return { ok: false, failure: "unavailable" };
      // 400 too_many_elevations, invalid_elevation or invalid_elevation_label; 404 not_found; 409
      // no_own_elevation. 503 areas_unavailable and anything else: "unavailable".
      if (answer.kind === "error") {
        const refusals: Record<number, SetElevationsFailure[]> = {
          400: ELEVATION_REFUSALS,
          404: ["not_found"],
          409: ["no_own_elevation"],
        };
        const refusal = refusals[answer.status]?.find((code) => code === answer.code);
        if (refusal) return { ok: false, failure: refusal };
        log(`${name} returned HTTP ${answer.status}`);
        return { ok: false, failure: "unavailable" };
      }
      const area = toApiArea(answer.body);
      if (!area) {
        log(`${name} returned an unexpected shape`);
        return { ok: false, failure: "unavailable" };
      }
      return { ok: true, area };
    },

    async setDefaultElevation(id: string, feet: number): Promise<SetDefaultResult> {
      const name = "area default elevation";
      if (!AREA_ID.test(id)) return { ok: false, failure: "not_found" };
      const answer = await send(apiUrl(`/areas/${id}`), name, areasTimeoutMs, {
        method: "PATCH",
        body: JSON.stringify({ defaultElevationFeet: feet }),
      });
      if (answer.kind === "none") return { ok: false, failure: "unavailable" };
      // 400 not_an_area_elevation, 404 not_found. 409 no_own_elevation (an area with no elevations,
      // which the page offers no default for), 503 and anything else: "unavailable".
      if (answer.kind === "error") {
        if (answer.status === 404 && answer.code === "not_found") {
          return { ok: false, failure: "not_found" };
        }
        if (answer.status === 400 && answer.code === "not_an_area_elevation") {
          return { ok: false, failure: "not_an_area_elevation" };
        }
        log(`${name} returned HTTP ${answer.status}`);
        return { ok: false, failure: "unavailable" };
      }
      const area = toApiArea(answer.body);
      if (!area) {
        log(`${name} returned an unexpected shape`);
        return { ok: false, failure: "unavailable" };
      }
      return { ok: true, area };
    },

    async getAlertChoices(): Promise<AlertChoicesResult> {
      return alertChoicesOfAll("alert choices");
    },

    async setAlertChoices(id: string, choices: AlertChoices): Promise<SetAlertChoicesResult> {
      const name = "area alert choices";
      if (!AREA_ID.test(id)) return { ok: false, failure: "not_found" };
      const answer = await send(apiUrl(`/areas/${id}/alert-choices`), name, areasTimeoutMs, {
        method: "PUT",
        body: JSON.stringify({ choices }),
      });
      if (answer.kind === "none") return { ok: false, failure: "unavailable" };
      // 404 not_found: the area is gone. 429 rate_limited is said as such. 503 areas_unavailable, a
      // 400 for choices the page never sends, and anything else: "unavailable".
      if (answer.kind === "error") {
        if (answer.status === 404 && answer.code === "not_found") {
          return { ok: false, failure: "not_found" };
        }
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false, failure: "unavailable" };
      }
      const saved = isRecord(answer.body) ? readAlertChoices(answer.body.choices) : null;
      if (!saved) {
        log(`${name} returned an unexpected shape`);
        return { ok: false, failure: "unavailable" };
      }
      return { ok: true, choices: saved };
    },

    async setAllAlertChoices(choices: AlertChoices): Promise<AlertChoicesResult> {
      return alertChoicesOfAll("alert choices for every area", {
        method: "PUT",
        body: JSON.stringify({ choices }),
      });
    },

    async getPushKey() {
      return sendDevice("push key", "/push/key", (body) => {
        const key = isRecord(body) ? body.publicKey : undefined;
        // A P-256 public key is 65 bytes: 87 characters in base64url.
        return typeof key === "string" && /^[A-Za-z0-9_-]{87}$/.test(key)
          ? { publicKey: key }
          : undefined;
      });
    },

    async listDevices() {
      return sendDevice("devices", "/push/devices", (body) => {
        const devices = isRecord(body) ? toDevices(body.devices) : undefined;
        return devices && { devices };
      });
    },

    async addDevice({ endpoint, keys }: Subscription, label: string) {
      return sendDevice(
        "device sign-up",
        "/push/devices",
        (body) => {
          const device = toDevice(body);
          return device && { device };
        },
        { method: "POST", body: JSON.stringify({ endpoint, keys, label }) },
      );
    },

    async removeDevice(id: string): Promise<DeviceAnswer> {
      if (!DEVICE_ID.test(id)) return { ok: true };
      const path = `/push/devices/${id}`;
      const answer = await sendDevice("device removal", path, () => ({}), { method: "DELETE" });
      return !answer.ok && answer.failure === "not_found" ? { ok: true } : answer;
    },

    async testDevice(id: string): Promise<DeviceAnswer> {
      if (!DEVICE_ID.test(id)) return { ok: false, failure: "not_found" };
      return sendDevice(
        "device test",
        `/push/devices/${id}/test`,
        () => ({}),
        { method: "POST" },
        DEVICE_TEST_TIMEOUT_MS,
      );
    },

    async deleteArea(id: string): Promise<DeleteAreaResult> {
      const name = "area delete";
      if (!AREA_ID.test(id)) return { ok: false, failure: "not_found" };
      const answer = await send(apiUrl(`/areas/${id}`), name, areasTimeoutMs, {
        method: "DELETE",
      });
      if (answer.kind === "none") return { ok: false, failure: "unavailable" };
      if (answer.kind === "error") {
        if (answer.status === 404 && answer.code === "not_found") {
          return { ok: false, failure: "not_found" };
        }
        log(`${name} returned HTTP ${answer.status}`);
        return { ok: false, failure: "unavailable" };
      }
      return { ok: true };
    },

    async listInvites(): Promise<InvitesResult> {
      const name = "invite list";
      const answer = await send(apiUrl("/invites"), name, INVITES_TIMEOUT_MS);
      if (answer.kind === "none") return { ok: false, failure: "unavailable" };
      if (answer.kind === "error") {
        if (answer.status === 403 && answer.code === "not_owner") {
          return { ok: false, failure: "not_owner" };
        }
        log(`${name} returned HTTP ${answer.status}`);
        return { ok: false, failure: "unavailable" };
      }
      const list = toInviteList(answer.body);
      if (!list) {
        log(`${name} returned an unexpected shape`);
        return { ok: false, failure: "unavailable" };
      }
      return { ok: true, ...list };
    },

    async invite(email: string): Promise<InviteResult> {
      return sendInvite("invite", "/invites", email);
    },

    async sendWelcome(email: string): Promise<InviteResult> {
      return sendInvite("welcome email", "/invites/welcome", email);
    },

    async removeInvite(email: string): Promise<InviteChangeResult> {
      return changeInvite("invite removal", "/invites/remove", { email });
    },

    async setCaicReader(email: string, on: boolean): Promise<InviteChangeResult> {
      return changeInvite("CAIC reader change", "/invites/caic-discussion", { email, on });
    },

    async getAdminStatus(): Promise<AdminStatusResult> {
      const name = "admin status";
      const answer = await send(apiUrl("/admin/status"), name, ADMIN_STATUS_TIMEOUT_MS);
      if (answer.kind === "none") return { ok: false };
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        return { ok: false };
      }
      const status = toAdminStatus(answer.body);
      if (!status) {
        log(`${name} returned an unexpected shape`);
        return { ok: false };
      }
      return { ok: true, ...status };
    },

    async searchPlaces(query: string): Promise<PlaceSearchResult> {
      const name = "place search";
      const unavailable = { ok: false, failure: "unavailable" } as const;
      const url = apiUrl("/places/search");
      url?.searchParams.set("q", query);
      const answer = await send(url, name, PLACES_TIMEOUT_MS);
      if (answer.kind === "none") return unavailable;
      // 429 rate_limited: the per-user limit. 503 search_unavailable, 400 invalid_query and anything
      // else: the search didn't work.
      if (answer.kind === "error") {
        if (answer.status === 429 && answer.code === "rate_limited") {
          return { ok: false, failure: "rate_limited" };
        }
        log(`${name} returned HTTP ${answer.status}`);
        return unavailable;
      }
      const found = toPlacesFound(answer.body);
      if (!found) {
        log(`${name} returned an unexpected shape`);
        return unavailable;
      }
      return found;
    },

    async getAreaGlance(id: string): Promise<GlanceResult> {
      const name = "area glance";
      if (!AREA_ID.test(id)) return { ok: false };
      const answer = await send(apiUrl(`/areas/${id}/glance`), name, AREA_GLANCE_TIMEOUT_MS);
      if (answer.kind === "none") return { ok: false };
      // 404 not_found (the area is gone), 503 areas_unavailable and anything else: the row says
      // its conditions didn't load.
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false };
      }
      const glance = toApiGlance(answer.body);
      if (!glance) {
        log(`${name} returned an unexpected shape`);
        return { ok: false };
      }
      return { ok: true, glance };
    },

    async getAvalancheZones(): Promise<ZonesResult> {
      const name = "avalanche zones";
      const answer = await send(apiUrl("/avalanche/zones"), name, AVALANCHE_ZONES_TIMEOUT_MS);
      if (answer.kind === "none") return { ok: false };
      // 503 source_unavailable (both sources failed) and anything else: the map says the danger is
      // unavailable and still shows the pins.
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false };
      }
      const zones = toMapZones(answer.body);
      if (!zones) {
        log(`${name} returned an unexpected shape`);
        return { ok: false };
      }
      return { ok: true, ...zones };
    },

    async lookupPlace(coordinates: Coordinates): Promise<PlaceLookupResult> {
      const name = "place lookup";
      const unavailable = { ok: false, failure: "unavailable" } as const;
      const answer = await get(
        "/location/forecast-point",
        coordinates,
        name,
        PLACE_LOOKUP_TIMEOUT_MS,
      );
      if (answer.kind === "none") return unavailable;
      // 404 not_covered: outside the US and Canada. 400, 500 and anything else: unavailable.
      if (answer.kind === "error") {
        if (answer.status === 404 && answer.code === "not_covered") {
          return { ok: false, failure: "not_covered" };
        }
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? unavailable;
      }
      const place = toPlaceFacts(answer.body);
      if (!place) {
        log(`${name} returned an unexpected shape`);
        return unavailable;
      }
      return { ok: true, place };
    },

    async getAreaSummary(id: string): Promise<SummaryResult> {
      const name = "area summary";
      if (!AREA_ID.test(id)) return { ok: false };
      const answer = await send(apiUrl(`/areas/${id}/summary`), name, AREA_SUMMARY_TIMEOUT_MS);
      if (answer.kind === "none") return { ok: false };
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false };
      }
      const summary = toApiSummary(answer.body);
      if (!summary) {
        log(`${name} returned an unexpected shape`);
        return { ok: false };
      }
      return { ok: true, summary };
    },

    async getAreaVideoSummary(id: string): Promise<VideoSummaryResult> {
      const name = "area video summary";
      if (!AREA_ID.test(id)) return { ok: false };
      const answer = await send(
        apiUrl(`/areas/${id}/video-summary`),
        name,
        AREA_SUMMARY_TIMEOUT_MS,
      );
      if (answer.kind === "none") return { ok: false };
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false };
      }
      const summary = toApiVideoSummary(answer.body);
      if (!summary) {
        log(`${name} returned an unexpected shape`);
        return { ok: false };
      }
      return summary;
    },

    async getModelNotes(areaId: string): Promise<ModelNotesResult> {
      const name = "model notes";
      if (!AREA_ID.test(areaId)) return { ok: false };
      const answer = await send(apiUrl(`/areas/${areaId}/model-notes`), name, areasTimeoutMs);
      if (answer.kind === "none") return { ok: false };
      if (answer.kind === "error") {
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false };
      }
      const notes = toModelNotes(answer.body);
      if (!notes) {
        log(`${name} returned an unexpected shape`);
        return { ok: false };
      }
      return { ok: true, notes };
    },

    async addModelNote(areaId: string, draft: NoteDraft): Promise<AddNoteResult> {
      const name = "model note save";
      if (!AREA_ID.test(areaId)) return { ok: false, failure: "not_found" };
      const { model, date, text } = draft;
      const answer = await send(apiUrl(`/areas/${areaId}/model-notes`), name, areasTimeoutMs, {
        method: "POST",
        body: JSON.stringify({ model, date, text }),
      });
      if (answer.kind === "none") return { ok: false, failure: "unavailable" };
      if (answer.kind === "error") {
        const refusal = NOTE_REFUSALS.find((code) => code === answer.code);
        if (refusal) return { ok: false, failure: refusal };
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false, failure: "unavailable" };
      }
      const note = modelNoteOf(answer.body);
      if (!note) {
        log(`${name} returned an unexpected shape`);
        return { ok: false, failure: "unavailable" };
      }
      return { ok: true, note };
    },

    async deleteModelNote(areaId: string, noteId: string): Promise<DeleteNoteResult> {
      const name = "model note delete";
      // The API's note ids have the same plain shape as its area ids.
      if (!AREA_ID.test(areaId) || !AREA_ID.test(noteId)) {
        return { ok: false, failure: "not_found" };
      }
      const url = apiUrl(`/areas/${areaId}/model-notes/${noteId}`);
      const answer = await send(url, name, areasTimeoutMs, { method: "DELETE" });
      if (answer.kind === "none") return { ok: false, failure: "unavailable" };
      if (answer.kind === "error") {
        if (answer.status === 404 && answer.code === "not_found") {
          return { ok: false, failure: "not_found" };
        }
        log(`${name} returned HTTP ${answer.status}`);
        return rateLimited(answer) ?? { ok: false, failure: "unavailable" };
      }
      return { ok: true };
    },
  };
}

/** The most models a note can be about. The forecast has eight. */
const NOTE_MODELS_MAX = 50;

function modelNoteOf(value: unknown): ModelNote | undefined {
  if (!isRecord(value)) return undefined;
  const { id, date, text: words } = value;
  const model = shortText(value.model);
  const modelName = shortText(value.modelName);
  if (typeof id !== "string" || !AREA_ID.test(id) || !model || !modelName) return undefined;
  if (typeof date !== "string" || !isDay(date)) return undefined;
  // The API counts characters; an emoji is two of a string's units.
  if (typeof words !== "string" || words.length > 2 * NOTE_MAX) return undefined;
  return { id, model, modelName, date, text: words };
}

/** The API's notes on the models at one area, or undefined when any of it is odd (MEDI-429). */
export function toModelNotes(body: unknown): ModelNotes | undefined {
  if (!isRecord(body)) return undefined;
  const timeZone = shortText(body.timeZone);
  const notes = everyOf(body.notes, NOTES_MAX, modelNoteOf);
  const models = everyOf(body.models, NOTE_MODELS_MAX, (value) => {
    if (!isRecord(value)) return undefined;
    const id = shortText(value.id);
    const name = shortText(value.name);
    return id && name ? { id, name } : undefined;
  });
  return notes && models && timeZone ? { notes, models, timeZone } : undefined;
}

const WEATHER_STATUSES = new Set(["ok", "daily_limit", "not_covered", "failed"]);
const GLANCE_AVALANCHE_STATUSES = new Set<string>(AVALANCHE_STATUSES);

/** Inches or mph that a forecast can hold: finite and not below zero. */
function amount(value: unknown): number | undefined {
  const n = finite(value);
  return n !== undefined && n >= 0 ? n : undefined;
}

function glanceWeatherOf(value: unknown): ApiGlanceWeather | undefined {
  if (!isRecord(value) || typeof value.status !== "string" || !WEATHER_STATUSES.has(value.status)) {
    return undefined;
  }
  const status = value.status as ApiGlanceWeather["status"];
  let snow: ApiGlanceWeather["snow"] = null;
  if (isRecord(value.snow)) {
    const low = amount(value.snow.low);
    const middle = amount(value.snow.middle);
    const high = amount(value.snow.high);
    if (low === undefined || middle === undefined || high === undefined) return undefined;
    if (!(low <= middle && middle <= high)) return undefined;
    snow = { low, middle, high };
  } else if (value.snow != null) return undefined;
  const gustMph = value.gustMph == null ? null : amount(value.gustMph);
  if (gustMph === undefined) return undefined;
  return {
    status,
    snow,
    noSnow: value.noSnow === true,
    modelsDisagree: value.modelsDisagree === true,
    gustMph,
    next24h: snowRangeOf(value.next24h),
    next3d: snowRangeOf(value.next3d),
    next7d: snowRangeOf(value.next7d),
    next14d: longSnowRangeOf(value.next14d),
    days: Array.isArray(value.days) ? value.days.slice(0, GLANCE_DAYS).map(glanceDayOf) : [],
  };
}

/** Today, tomorrow and the day after. */
const GLANCE_DAYS = 3;

/** One of the glance's days (MEDI-640). A value that is missing or malformed is null alone. */
function glanceDayOf(value: unknown): ApiGlanceDay {
  const day = isRecord(value) ? value : {};
  const { sky, gust } = day;
  const word = isRecord(sky) ? SKY_WORDS.find((w) => w === sky.word) : undefined;
  return {
    date: calendarDate(day.date),
    highF: likelyRangeOf(day.high, finite),
    lowF: likelyRangeOf(day.low, finite),
    sky: word ?? null,
    gust: dayGustOf(gust),
    windMph: likelyRangeOf(day.wind, amount),
    freezingFt: likelyRangeOf(day.freezing, finite),
  };
}

/** A YYYY-MM-DD date, or "". */
function calendarDate(value: unknown): string {
  return typeof value === "string" &&
    /^\d{4}-\d{2}-\d{2}$/.test(value) &&
    Number.isFinite(Date.parse(value))
    ? value
    : "";
}

function dayGustOf(value: unknown): ApiDayGust | null {
  const range = likelyRangeOf(value, amount);
  if (!range || !isRecord(value)) return null;
  // The API's time is local with its offset, so its own digits are the hour on the area's clock.
  const hour =
    typeof value.peaksAt === "string"
      ? /^\d{4}-\d{2}-\d{2}T([01]\d|2[0-3]):\d{2}/.exec(value.peaksAt)?.[1]
      : undefined;
  const from = amount(value.windFromDeg);
  return {
    ...range,
    peakHour: hour === undefined ? null : Number(hour),
    windFromDeg: from === undefined || from > 360 ? null : from,
  };
}

/**
 * Null for a value the API left out or sent as null (an older API, or one it couldn't work out), else
 * the value checked by `of`: undefined when it is there but malformed.
 */
function nullable<T>(value: unknown, of: (v: unknown) => T | undefined): T | null | undefined {
  return value === undefined || value === null ? null : of(value);
}

/**
 * A value across the models, or null when no model has it or its average is missing or malformed:
 * that cell shows a dash and the row still loads. A likely range that is off is left out alone.
 * `number` checks each number: `amount` for one that can't be below zero, else `finite`.
 */
function likelyRangeOf(
  value: unknown,
  number: (v: unknown) => number | undefined,
): ApiLikelyRange | null {
  if (!isRecord(value)) return null;
  const average = number(value.average);
  if (average === undefined) return null;
  const low = number(value.likelyLow);
  const high = number(value.likelyHigh);
  const likely = low === undefined || high === undefined || low > high ? null : { low, high };
  return { average, likely };
}

function snowRangeOf(value: unknown): ApiSnowRange | null {
  const range = likelyRangeOf(value, amount);
  return range && { ...range, modelsSplit: isRecord(value) && value.modelsSplit === true };
}

/** The 14-day period (MEDI-766), only with how many models it rests on: the API sends none from under 2. */
function longSnowRangeOf(value: unknown): ApiSnowRange | null {
  const range = snowRangeOf(value);
  const models = isRecord(value) ? finite(value.models) : undefined;
  if (!range || models === undefined || !Number.isInteger(models) || models < 2) return null;
  return { ...range, models };
}

/** A level on the danger scale, 1 to 5, or undefined. */
function dangerLevelOf(value: unknown): number | undefined {
  const n = finite(value);
  return n !== undefined && Number.isInteger(n) && n >= 1 && n <= 5 ? n : undefined;
}

function bandDangersOf(value: unknown): ApiBandDangers | undefined {
  if (!isRecord(value)) return undefined;
  const band = (v: unknown) => nullable(v, dangerLevelOf);
  const above = band(value.above);
  const near = band(value.near);
  const below = band(value.below);
  if (above === undefined || near === undefined || below === undefined) return undefined;
  return { above, near, below };
}

/** The forecast's problem names: at most 10, each short text. Missing is an empty list. */
function problemNamesOf(value: unknown): string[] | undefined {
  if (value === undefined || value === null) return [];
  if (!Array.isArray(value) || value.length > 10) return undefined;
  const names: string[] = [];
  for (const item of value) {
    const name = shortText(item, 100);
    if (name === undefined) return undefined;
    names.push(name);
  }
  return names;
}

function glanceStationOf(value: unknown): ApiGlanceStation | undefined {
  if (!isRecord(value)) return undefined;
  const name = shortText(value.name, AREA_TEXT_MAX_CHARS);
  const distanceMiles = amount(value.distanceMiles);
  const date = shortText(value.date ?? "", 20);
  const newSnow24hInches = nullable(value.newSnow24hInches, amount);
  const depthInches = nullable(value.depthInches, amount);
  if (
    name === undefined ||
    distanceMiles === undefined ||
    date === undefined ||
    newSnow24hInches === undefined ||
    depthInches === undefined
  ) {
    return undefined;
  }
  return { name, distanceMiles, date, newSnow24hInches, depthInches };
}

/**
 * When the forecast that rated today ended, as the area's local time with its offset. An odd one makes
 * the part unreadable: without it, today's rating would read as the new forecast's (MEDI-885).
 */
function glanceEndedTodayOf(value: unknown): ApiGlanceAvalanche["endedToday"] | undefined {
  if (!isRecord(value)) return undefined;
  const { endedAt, until } = value;
  if (typeof endedAt !== "string" || typeof until !== "string") return undefined;
  if (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:/.test(endedAt)) return undefined;
  return timeOrNull(endedAt) && timeOrNull(until) ? { endedAt, until } : undefined;
}

function glanceAvalancheOf(value: unknown): ApiGlanceAvalanche | undefined {
  if (
    !isRecord(value) ||
    typeof value.status !== "string" ||
    !GLANCE_AVALANCHE_STATUSES.has(value.status)
  ) {
    return undefined;
  }
  const today = nullable(value.today, bandDangersOf);
  const tomorrow = nullable(value.tomorrow, bandDangersOf);
  const problems = problemNamesOf(value.problems);
  const endedToday = nullable(value.endedToday, glanceEndedTodayOf);
  if (today === undefined || tomorrow === undefined || problems === undefined) return undefined;
  if (endedToday === undefined) return undefined;
  return {
    status: value.status as ApiGlanceAvalanche["status"],
    level: dangerLevelOf(value.level) ?? null,
    day: shortText(value.day ?? "", 20) ?? "",
    dayName: shortText(value.dayName ?? "", 40) || shortText(value.date ?? "", 20) || "",
    center: shortText(value.center ?? "", AREA_TEXT_MAX_CHARS) ?? "",
    warning: value.warning === true,
    bulletin: value.bulletin === "watch" || value.bulletin === "special" ? value.bulletin : null,
    centerShortName: shortText(value.centerShortName ?? "", 40) ?? "",
    today,
    tomorrow,
    endedToday,
    problems,
    issuedDate: shortText(value.issuedDate ?? "", 10) ?? "",
    expiresAt: timeOrNull(value.expiresAt ?? null) ?? null,
  };
}

/** GET /areas/{id}/glance's answer, which is untrusted input: every field checked, or undefined. */
export function toApiGlance(body: unknown): ApiGlance | undefined {
  if (!isRecord(body)) return undefined;
  const weather = glanceWeatherOf(body.weather);
  const avalanche = glanceAvalancheOf(body.avalanche);
  const elevationFeet = nullable(body.elevationFeet, finite);
  const station = nullable(body.station, glanceStationOf);
  const elevations = glanceElevationsOf(body.elevations);
  if (!weather || !avalanche || elevationFeet === undefined || station === undefined)
    return undefined;
  if (!elevations) return undefined;
  // The parts the table can do without: a malformed one is dropped, never the row.
  const snowpack = nullable(body.snowpack, glanceSnowpackOf) ?? null;
  const thaw = isRecord(body.thawNote) ? shortText(body.thawNote.text)?.trim() : undefined;
  return {
    elevationFeet,
    weather,
    avalanche,
    station,
    elevations,
    snowpack,
    snowpackStatus: snowpackStatusOf(body, snowpack),
    goodSnow: nullable(body.goodSnow, glanceGoodSnowOf) ?? null,
    thawNote: thaw ? { text: thaw } : null,
    rowDanger: dangerLevelOf(body.rowDanger) ?? null,
  };
}

/** The good snow's inches and day (MEDI-899). Medi writes the sentence, so the API's own isn't read. */
function glanceGoodSnowOf(value: unknown): ApiGlance["goodSnow"] | undefined {
  if (!isRecord(value)) return undefined;
  const averageInches = amount(value.averageInches);
  const lastDay = WEEKDAYS.find((day) => day === value.lastDay);
  return averageInches === undefined || !lastDay ? undefined : { averageInches, lastDay };
}

/**
 * A whole number, 0 or more, such as a percent. No ceiling: the API sets none, and an early storm
 * can pass 1,000%.
 */
function wholeNumber(value: unknown): number | undefined {
  const n = amount(value);
  return n !== undefined && Number.isInteger(n) ? n : undefined;
}

/** Why the glance has no snowpack (MEDI-816): one that can't be read didn't load. */
function snowpackStatusOf(
  body: Record<string, unknown>,
  snowpack: ApiGlanceSnowpack | null,
): NonNullable<ApiGlance["snowpackStatus"]> | null {
  if (snowpack) return "ok";
  if (body.snowpackStatus === "no_station") return "no_station";
  // An API before MEDI-816 sends no status.
  return body.snowpackStatus == null && body.snowpack == null ? null : "failed";
}

/** The glance's snowpack (MEDI-475), or undefined when any field is off. */
function glanceSnowpackOf(value: unknown): ApiGlanceSnowpack | undefined {
  if (!isRecord(value)) return undefined;
  const percentOfNormal = nullable(value.percentOfNormal, wholeNumber);
  const percentReason = nullable(value.percentReason, (v) => shortText(v, 40));
  const percentOfPeak = nullable(value.percentOfPeak, wholeNumber);
  const waterInches = amount(value.waterInches);
  const normalInches = amount(value.normalInches);
  const date = shortText(value.date ?? "", 20);
  const stationName = shortText(value.stationName, AREA_TEXT_MAX_CHARS);
  const distanceMiles = amount(value.distanceMiles);
  const source = isRecord(value.source) ? value.source : {};
  const sourceName = shortText(source.name ?? "", AREA_TEXT_MAX_CHARS);
  const sourceUrl = source.url == null || source.url === "" ? "" : httpsUrl(source.url);
  const attribution = shortText(source.attribution ?? "", 500);
  if (
    percentOfNormal === undefined ||
    percentReason === undefined ||
    percentOfPeak === undefined ||
    waterInches === undefined ||
    normalInches === undefined ||
    date === undefined ||
    !stationName ||
    distanceMiles === undefined ||
    sourceName === undefined ||
    sourceUrl === undefined ||
    attribution === undefined
  ) {
    return undefined;
  }
  return {
    percentOfNormal,
    percentReason,
    waterInches,
    normalInches,
    percentOfPeak,
    date,
    stationName,
    distanceMiles,
    source: { name: sourceName, url: sourceUrl, attribution },
  };
}

/** The glance's elevations (MEDI-350): missing from an older API means none; at most 3. */
function glanceElevationsOf(value: unknown): ApiGlanceElevation[] | undefined {
  if (value === undefined || value === null) return [];
  if (!Array.isArray(value) || value.length > MAX_AREA_ELEVATIONS) return undefined;
  const out: ApiGlanceElevation[] = [];
  for (const item of value) {
    const elevation = areaElevationOf(item);
    if (!elevation || !isRecord(item)) return undefined;
    out.push({
      ...elevation,
      ...(item.default === true ? { default: true } : {}),
      next24h: snowRangeOf(item.next24h),
      next3d: snowRangeOf(item.next3d),
      next7d: snowRangeOf(item.next7d),
      next14d: longSnowRangeOf(item.next14d),
    });
  }
  return out;
}

/** The most elevations an area follows (docs/features/area-elevations.md). */
const MAX_AREA_ELEVATIONS = 3;

/** One {label, feet} from the API: a short label and feet in the API's range, or undefined. */
function areaElevationOf(value: unknown): AreaElevation | undefined {
  if (!isRecord(value)) return undefined;
  const label = shortText(value.label, AREA_TEXT_MAX_CHARS);
  const feet = finite(value.feet);
  if (label === undefined || feet === undefined || feet < 0 || feet > 20_500) return undefined;
  return { label, feet };
}

/** An area's elevations: missing from an older API means none; one odd entry makes the area odd. */
function areaElevationsOf(value: unknown): AreaElevation[] | undefined {
  if (value === undefined || value === null) return [];
  if (!Array.isArray(value) || value.length > MAX_AREA_ELEVATIONS) return undefined;
  const out: AreaElevation[] = [];
  for (const item of value) {
    const elevation = areaElevationOf(item);
    if (!elevation) return undefined;
    out.push(elevation);
  }
  return out;
}

function summaryListOf<T>(value: unknown, of: (item: unknown) => T | undefined): T[] | undefined {
  if (value === undefined || value === null) return [];
  if (!Array.isArray(value) || value.length > SUMMARY_MAX_ITEMS) return undefined;
  const out: T[] = [];
  for (const item of value) {
    const parsed = of(item);
    if (parsed === undefined) return undefined;
    out.push(parsed);
  }
  return out;
}

function oneOrMoreOf<T extends string>(value: unknown, allowed: readonly T[]): T[] | undefined {
  if (!Array.isArray(value) || value.length === 0 || value.length > allowed.length)
    return undefined;
  const known = (item: unknown): item is T => (allowed as readonly unknown[]).includes(item);
  return value.every(known) ? value : undefined;
}

function placeOf(value: unknown): ApiSummaryPlace | undefined {
  if (!isRecord(value)) return undefined;
  const aspects = oneOrMoreOf(value.aspects, SUMMARY_ASPECTS);
  const bands = oneOrMoreOf(value.bands, SUMMARY_BANDS);
  return aspects && bands ? { aspects, bands } : undefined;
}

function suggestionOf(value: unknown): ApiSummarySuggestion | undefined {
  if (!isRecord(value)) return undefined;
  const title = shortText(value.title, SUMMARY_TEXT_MAX_CHARS);
  const where = shortText(value.where, SUMMARY_TEXT_MAX_CHARS);
  const reason = shortText(value.reason, SUMMARY_TEXT_MAX_CHARS);
  const places = summaryListOf(value.places, placeOf);
  if (title === undefined || where === undefined || reason === undefined || !places)
    return undefined;
  return title || where ? { title, where, places, reason } : undefined;
}

function textList(value: unknown): string[] | undefined {
  return summaryListOf(value, (item) => shortText(item, SUMMARY_TEXT_MAX_CHARS));
}

/** GET /areas/{id}/summary's answer, which is untrusted input: every field checked, or undefined. */
export function toApiSummary(body: unknown): ApiSummary | undefined {
  if (!isRecord(body) || typeof body.status !== "string") return undefined;
  if (!(SUMMARY_STATUSES as readonly string[]).includes(body.status)) return undefined;
  const status = body.status as ApiSummary["status"];
  const summary = shortText(body.summary ?? "", SUMMARY_TEXT_MAX_CHARS);
  if (summary === undefined) return undefined;
  const suggestions = body.suggestions ?? {};
  if (!isRecord(suggestions)) return undefined;
  const ride = summaryListOf(suggestions.ride, suggestionOf);
  const avoid = summaryListOf(suggestions.avoid, suggestionOf);
  const watch = textList(body.watch);
  const gaps = textList(body.gaps);
  if (!ride || !avoid || !watch || !gaps) return undefined;
  const createdAt = body.createdAt == null ? null : timeOrNull(body.createdAt);
  if (createdAt === undefined) return undefined;
  // A bad link drops only itself: the summary is still worth showing.
  const forecastUrl = webUrl(body.forecastUrl) ?? "";
  return { status, summary, ride, avoid, watch, gaps, createdAt, forecastUrl };
}

/** GET /areas/{id}/video-summary's answer, which is untrusted input: undefined for another shape. */
export function toApiVideoSummary(body: unknown): VideoSummaryAnswer | undefined {
  if (!isRecord(body)) return undefined;
  // A bad link to the newest video drops only itself. An API from before MEDI-907 sends none.
  const newest = videoOf(body.newestVideo) ?? null;
  if (body.video === null) return { ok: true, video: null, newest };
  const from = videoOf(body.video);
  // The API leaves the takeaway out when it failed its check and only lines are left (MEDI-772).
  const summary = shortText(body.summary ?? "", SUMMARY_TEXT_MAX_CHARS);
  if (summary === undefined || !from) return undefined;
  // A line that is missing or odd drops only itself: the rest is still worth showing.
  const line = (value: unknown) => shortText(value, SUMMARY_TEXT_MAX_CHARS) ?? "";
  const video = {
    summary,
    storms: summaryListOf(body.storms, videoStormOf) ?? [],
    amounts: line(body.amounts),
    dependsOn: line(body.dependsOn),
    changed: line(body.changed),
    windAndTemperature: line(body.windAndTemperature),
    restOfState: line(body.restOfState),
    state: line(body.state),
    video: from,
  };
  return summary || videoLines(video).length > 0 ? { ok: true, video, newest } : undefined;
}

function videoOf(value: unknown): ApiVideo | undefined {
  if (!isRecord(value)) return undefined;
  const title = shortText(value.title, SUMMARY_TEXT_MAX_CHARS);
  const url = httpsUrl(value.url);
  const publishedAt = timeOrNull(value.publishedAt);
  return title === undefined || !url || !publishedAt ? undefined : { title, url, publishedAt };
}

function videoStormOf(value: unknown): ApiVideoSummary["storms"][number] | undefined {
  if (!isRecord(value)) return undefined;
  const when = shortText(value.when, SUMMARY_TEXT_MAX_CHARS);
  const what = shortText(value.what, SUMMARY_TEXT_MAX_CHARS);
  return when && what ? { when, what } : undefined;
}

/** One area from the API, which is untrusted input: every field checked, or undefined. */
export function toApiArea(value: unknown): ApiArea | undefined {
  if (!isRecord(value)) return undefined;
  const id = shortText(value.id, 100);
  const name = shortText(value.name, AREA_TEXT_MAX_CHARS);
  const placeName = shortText(value.placeName ?? "", AREA_TEXT_MAX_CHARS);
  const latitude = finite(value.latitude);
  const longitude = finite(value.longitude);
  const { createdAt } = value;
  if (!id || !name || placeName === undefined) return undefined;
  if (latitude === undefined || Math.abs(latitude) > 90) return undefined;
  if (longitude === undefined || Math.abs(longitude) > 180) return undefined;
  if (typeof createdAt !== "string" || !Number.isFinite(Date.parse(createdAt))) return undefined;
  const elevations = areaElevationsOf(value.elevations);
  if (!elevations) return undefined;
  const area: ApiArea = { id, name, latitude, longitude, placeName, createdAt, elevations };
  // An API before MEDI-842 sends no `official`, and the id of a place that is no official one.
  const placeId = shortText(value.placeId, AREA_ID_MAX);
  if (value.official === true && placeId) area.placeId = placeId;
  // Missing from an API before MEDI-652, and null for an area with no elevations yet.
  const defaultElevationFeet = finite(value.defaultElevationFeet);
  return defaultElevationFeet === undefined ? area : { ...area, defaultElevationFeet };
}

/**
 * The API's list of areas. One odd area, or more than AREAS_MAX, makes the whole list unreadable,
 * so the page says it didn't load instead of quietly leaving an area out.
 */
export function toApiAreas(body: unknown): ApiArea[] | undefined {
  if (!isRecord(body) || !Array.isArray(body.areas) || body.areas.length > AREAS_MAX) {
    return undefined;
  }
  const areas: ApiArea[] = [];
  for (const item of body.areas) {
    const area = toApiArea(item);
    if (!area) return undefined;
    areas.push(area);
  }
  return areas;
}

/** One of the person's devices, or undefined when a part of it is odd. */
function toDevice(value: unknown): Device | undefined {
  if (!isRecord(value)) return undefined;
  const { id, createdAt } = value;
  const label = shortText(value.label, LABEL_MAX);
  if (typeof id !== "string" || !DEVICE_ID.test(id) || !label) return undefined;
  if (typeof createdAt !== "string" || !Number.isFinite(Date.parse(createdAt))) return undefined;
  return { id, label, createdAt };
}

/** The person's devices, or undefined when any is odd, so none is left out quietly. */
function toDevices(value: unknown): Device[] | undefined {
  if (!Array.isArray(value) || value.length > DEVICES_MAX) return undefined;
  const devices = value.map(toDevice);
  return devices.every((device) => device !== undefined) ? devices : undefined;
}

/** The API's alert choices as a map by area id, or undefined when any entry is malformed. */
function toChoicesByArea(body: unknown): ChoicesByArea | undefined {
  if (!isRecord(body) || !Array.isArray(body.areas) || body.areas.length > AREAS_MAX) {
    return undefined;
  }
  const byArea = new Map<string, AlertChoices>();
  for (const item of body.areas) {
    if (!isRecord(item) || typeof item.areaId !== "string" || !AREA_ID.test(item.areaId)) {
      return undefined;
    }
    const choices = readAlertChoices(item.choices);
    if (!choices) return undefined;
    byArea.set(item.areaId, choices);
  }
  return byArea;
}

/** A GeoJSON ring of `[longitude, latitude]` points, each in range, or undefined. */
function ringOf(value: unknown): LonLat[] | undefined {
  if (!Array.isArray(value)) return undefined;
  const ring: LonLat[] = [];
  for (const item of value) {
    if (!Array.isArray(item) || item.length < 2) return undefined;
    const longitude = finite(item[0]);
    const latitude = finite(item[1]);
    if (longitude === undefined || Math.abs(longitude) > 180) return undefined;
    if (latitude === undefined || Math.abs(latitude) > 90) return undefined;
    ring.push([longitude, latitude]);
  }
  return ring;
}

/** A zone's MultiPolygon coordinates, or undefined. */
function polygonsOf(geometry: unknown): LonLat[][][] | undefined {
  if (!isRecord(geometry) || geometry.type !== "MultiPolygon") return undefined;
  if (!Array.isArray(geometry.coordinates)) return undefined;
  const polygons: LonLat[][][] = [];
  for (const polygon of geometry.coordinates) {
    if (!Array.isArray(polygon)) return undefined;
    const rings: LonLat[][] = [];
    for (const item of polygon) {
      const ring = ringOf(item);
      if (!ring) return undefined;
      rings.push(ring);
    }
    polygons.push(rings);
  }
  return polygons;
}

function dangerOf(value: unknown): DangerLevel | null | undefined {
  if (value === null) return null;
  return value === 1 || value === 2 || value === 3 || value === 4 || value === 5
    ? value
    : undefined;
}

function zoneOf(value: unknown): MapZone | undefined {
  if (!isRecord(value) || !isRecord(value.properties)) return undefined;
  const { properties } = value;
  const id = shortText(value.id);
  const zone = shortText(properties.zone);
  const center = shortText(properties.center);
  const danger = dangerOf(properties.danger);
  const polygons = polygonsOf(value.geometry);
  if (id === undefined || zone === undefined || center === undefined) return undefined;
  if (danger === undefined || !polygons) return undefined;
  // A later day's rating must be named: a date that can't be read would pass it off as today's.
  const date = properties.ratingDate ?? null;
  if (date === null) return { id, zone, center, danger, polygons };
  if (typeof date !== "string" || !isDay(date)) return undefined;
  return { id, zone, center, danger, polygons, ratingDate: date };
}

function zoneSourceOf(value: unknown): ZoneSourceCredit | undefined {
  if (!isRecord(value)) return undefined;
  const name = shortText(value.name);
  const url = httpsUrl(value.url);
  const { status } = value;
  if (!name || !url) return undefined;
  if (status !== "ok" && status !== "stale" && status !== "failed") return undefined;
  return { name, url, status };
}

/**
 * GET /avalanche/zones, which is untrusted input: every zone and point checked, or undefined.
 * One odd zone, more than ZONES_MAX zones or more than ZONE_POINTS_MAX points makes the whole answer
 * unreadable, so the map never shades a zone wrongly or grows without bound.
 */
export function toMapZones(
  body: unknown,
): { zones: MapZone[]; sources: ZoneSourceCredit[] } | undefined {
  if (!isRecord(body) || body.type !== "FeatureCollection") return undefined;
  if (!Array.isArray(body.features) || body.features.length > ZONES_MAX) return undefined;
  const zones: MapZone[] = [];
  let points = 0;
  for (const feature of body.features) {
    const zone = zoneOf(feature);
    if (!zone) return undefined;
    points += zone.polygons.flat().reduce((sum, ring) => sum + ring.length, 0);
    if (points > ZONE_POINTS_MAX) return undefined;
    zones.push(zone);
  }
  const sources = Array.isArray(body.sources) ? listOf(body.sources, zoneSourceOf) : [];
  return sources ? { zones, sources } : undefined;
}

/** GET /location/forecast-point's place name and elevation, or undefined. */
export function toPlaceFacts(
  body: unknown,
): { name: string; elevationFeet: number | null } | undefined {
  if (!isRecord(body)) return undefined;
  const location = isRecord(body.location) ? body.location : {};
  const name = shortText(location.name ?? "");
  if (name === undefined) return undefined;
  const feet = isRecord(body.elevation) ? finite(body.elevation.feet) : undefined;
  return { name, elevationFeet: feet ?? null };
}

/**
 * The invite list from the API: every email checked, or undefined. An API from before `people` sends
 * only `emails`, which reads as no record of use, and so does a day that isn't one. A CAIC choice this
 * page doesn't know reads as null.
 */
function toInviteList(body: unknown): { people: InvitedPerson[]; owner: string } | undefined {
  if (!isRecord(body)) return undefined;
  const list = body.people ?? body.emails;
  if (!Array.isArray(list) || list.length > INVITES_MAX) return undefined;
  const owner = shortText(body.owner, MAX_EMAIL_LENGTH);
  if (!owner) return undefined;
  const people: InvitedPerson[] = [];
  for (const item of list) {
    const person: Record<string, unknown> = isRecord(item) ? item : { email: item };
    const email = shortText(person.email, MAX_EMAIL_LENGTH);
    if (!email) return undefined;
    const day = shortText(person.lastUsedOn, 10);
    const lastUsedOn = day && isDay(day) ? day : null;
    const caic = CAIC_ACCESS.find((access) => access === person.caicDiscussion) ?? null;
    people.push({ email, lastUsedOn, notUsedYet: person.notUsedYet === true, caic });
  }
  return { people, owner };
}

/** The candidate official places, or null when the API left the list out or any row is odd. */
function toPlaceCandidates(value: unknown): PlaceCandidate[] | null {
  if (!Array.isArray(value) || value.length > CANDIDATES_MAX) return null;
  const places: PlaceCandidate[] = [];
  for (const item of value) {
    if (!isRecord(item)) return null;
    const name = shortText(item.name);
    const latitude = finite(item.latitude);
    const longitude = finite(item.longitude);
    const users = finite(item.users);
    if (!name || latitude === undefined || longitude === undefined || users === undefined) {
      return null;
    }
    const elevationFeet = finite(item.elevationFeet) ?? null;
    places.push({ name, latitude, longitude, elevationFeet, users });
  }
  return places;
}

/** The status from the API: every line the page shows, each one that is missing or odd as unknown. */
function toAdminStatus(body: unknown):
  | {
      jobs: JobStatus[];
      caps: CapStatus[];
      dayEndsAt: string | null;
      candidates: PlaceCandidate[] | null;
      tomerVideo: TomerVideo | null;
    }
  | undefined {
  if (!isRecord(body) || !Array.isArray(body.jobs) || !Array.isArray(body.caps)) return undefined;
  const jobs = body.jobs.filter(isRecord);
  const caps = body.caps.filter(isRecord);
  return {
    jobs: JOBS.map((job): JobStatus => {
      const line = jobs.find((item) => item.job === job);
      if (line?.state === "no_record") return { job, state: "no_record" };
      const finishedAt = momentOf(line?.finishedAt);
      if ((line?.state !== "worked" && line?.state !== "failed") || !finishedAt) {
        return { job, state: "unknown" };
      }
      return { job, state: line.state, finishedAt, late: line.late === true };
    }),
    caps: CAPS.map((name): CapStatus => {
      const line = caps.find((item) => item.name === name);
      const used = finite(line?.used);
      const limit = finite(line?.limit);
      if (used === undefined || limit === undefined || used < 0 || limit < 0) {
        return { name, use: null };
      }
      return { name, use: { used, limit, reached: line?.reached === true } };
    }),
    dayEndsAt: momentOf(body.dayEndsAt) ?? null,
    candidates: toPlaceCandidates(body.candidates),
    tomerVideo: toTomerVideo(body.tomerVideo),
  };
}

/** How far the newest video's summaries are; null for a missing or odd part. */
function toTomerVideo(value: unknown): TomerVideo | null {
  if (!isRecord(value) || !Array.isArray(value.refused)) return null;
  const written = finite(value.written);
  const publishedAt = value.publishedAt === undefined ? null : momentOf(value.publishedAt);
  const refused = value.refused.map((item: unknown) => {
    const rule = isRecord(item) ? shortText(item.rule, 300) : undefined;
    const counties = isRecord(item) ? finite(item.counties) : undefined;
    return rule && counties !== undefined ? { rule, counties } : undefined;
  });
  if (written === undefined || publishedAt === undefined || !refused.every((item) => item)) {
    return null;
  }
  return { publishedAt, written, refused: refused.filter((item) => item !== undefined) };
}

/** A time the page can format, as the API sent it. */
function momentOf(value: unknown): string | undefined {
  return typeof value === "string" && Number.isFinite(Date.parse(value)) ? value : undefined;
}

const CAIC_STATUSES = new Set(["shown", "link_only", "paused", "none", "failed"]);

function regionalDiscussionOf(value: unknown): ApiRegionalDiscussion | undefined {
  if (!isRecord(value)) return undefined;
  const title = shortText(value.title, 200);
  const content =
    typeof value.content === "string" && value.content.length <= CAIC_DISCUSSION_MAX_CHARS
      ? value.content
      : undefined;
  const { issuedAt, expiresAt, expired } = value;
  if (title === undefined || content === undefined || typeof expired !== "boolean") {
    return undefined;
  }
  if (typeof issuedAt !== "string" || !Number.isFinite(Date.parse(issuedAt))) return undefined;
  // Go sends a missing time as year 1.
  let expires: string | null = null;
  if (typeof expiresAt === "string" && Number.isFinite(Date.parse(expiresAt))) {
    expires = Date.parse(expiresAt) > Date.parse("1971-01-01T00:00:00Z") ? expiresAt : null;
  } else if (expiresAt !== null && expiresAt !== undefined) {
    return undefined;
  }
  return { title, issuedAt, expiresAt: expires, expired: expired || expires === null, content };
}

/**
 * The API's Regional Discussion JSON is untrusted input. An unknown status, or text that isn't the
 * expected shape, is undefined. Only "shown" keeps a discussion.
 */
export function toApiCaicDiscussion(body: unknown): ApiCaicDiscussion | undefined {
  if (!isRecord(body) || typeof body.status !== "string" || !CAIC_STATUSES.has(body.status)) {
    return undefined;
  }
  const status = body.status as ApiCaicDiscussion["status"];
  if (status !== "shown") return { status, discussion: null };
  const discussion = regionalDiscussionOf(body.discussion);
  return discussion ? { status, discussion } : undefined;
}

function reportedAvalancheOf(value: unknown): ApiReportedAvalanche | undefined {
  if (!isRecord(value)) return undefined;
  const size = shortText(value.size ?? "", 20);
  // All eight compass points, or several triggers, joined.
  const aspect = shortText(value.aspect ?? "", 60);
  const elevation = shortText(value.elevation ?? "", 40);
  const trigger = shortText(value.trigger ?? "", 100);
  const problem = shortText(value.problem ?? "", 40);
  if (
    size === undefined ||
    aspect === undefined ||
    elevation === undefined ||
    trigger === undefined ||
    problem === undefined
  ) {
    return undefined;
  }
  return { size, aspect, elevation, trigger, problem };
}

const codeList = (value: unknown) => listOf(value, (c) => shortText(c, 40));

function publicReportOf(value: unknown): ApiPublicReport | undefined {
  if (!isRecord(value)) return undefined;
  const id = shortText(value.id, 100);
  const date = shortText(value.date, 20);
  const distanceMiles = finite(value.distanceMiles);
  const title = shortText(value.title ?? "", REPORT_TITLE_MAX_CHARS);
  const region = shortText(value.region ?? "", 200);
  const comments = shortText(value.comments ?? "", REPORT_COMMENTS_MAX_CHARS);
  const activities = codeList(value.activities);
  const instability = codeList(value.instability);
  const avalanches = listOf(value.avalanches, reportedAvalancheOf);
  if (
    id === undefined ||
    date === undefined ||
    !LOCAL_DATE.test(date) ||
    distanceMiles === undefined ||
    distanceMiles < 0 ||
    title === undefined ||
    region === undefined ||
    comments === undefined ||
    typeof value.sawAvalanche !== "boolean" ||
    !activities ||
    !instability ||
    !avalanches
  ) {
    return undefined;
  }
  return {
    id,
    date,
    distanceMiles,
    title,
    region,
    activities,
    sawAvalanche: value.sawAvalanche,
    instability,
    comments,
    avalanches,
  };
}

/**
 * The API's public reports JSON is untrusted input: each report's text is a stranger's. A report
 * that isn't the expected shape, or whose title or comments are too long, is left out; a body that
 * isn't a list of at most REPORTS_MAX reports is undefined.
 */
export function toApiPublicReports(body: unknown): ApiPublicReports | undefined {
  if (!isRecord(body) || !Array.isArray(body.reports) || body.reports.length > REPORTS_MAX) {
    return undefined;
  }
  const total = finite(body.total);
  if (total === undefined || total < 0) return undefined;
  const reports = body.reports
    .map(publicReportOf)
    .filter((r): r is ApiPublicReport => r !== undefined);
  return { reports, total };
}

/** A whole number of 0 or more, or undefined. */
function countOf(value: unknown): number | undefined {
  return typeof value === "number" && Number.isInteger(value) && value >= 0 ? value : undefined;
}

/** A destructive size, null when not known, or undefined for anything that isn't one. */
function sizeOf(value: unknown): number | null | undefined {
  if (value === null || value === undefined) return null;
  const size = finite(value);
  return size !== undefined && size > 0 && size <= 5 ? size : undefined;
}

function activityAvalancheOf(value: unknown): ApiActivityAvalanche | undefined {
  if (!isRecord(value)) return undefined;
  const size = sizeOf(value.size);
  const trigger = shortText(value.trigger ?? "", 40);
  const aspects = codeList(value.aspects);
  const elevations = codeList(value.elevations);
  if (size === undefined || trigger === undefined || !aspects || !elevations) return undefined;
  return { size, trigger, aspects, elevations };
}

/**
 * A stranger's words, cut to `max` characters, or empty for anything but text. Never a reason to drop a
 * report: its avalanches are counted either way.
 */
function wordsOf(value: unknown, max: number): string {
  return typeof value === "string" ? value.slice(0, max) : "";
}

/** The signs Medi knows; anything else says nothing. */
function activitySignsOf(value: unknown): ApiActivitySign[] {
  if (!Array.isArray(value)) return [];
  return value.slice(0, ACTIVITY_MAX_SIGNS).flatMap((item) => {
    if (!isRecord(item)) return [];
    const sign = SIGNS.find((s) => s === item.sign);
    return sign ? [{ sign, strength: wordsOf(item.strength, ACTIVITY_STRENGTH_MAX_CHARS) }] : [];
  });
}

function activityReportOf(value: unknown): ApiActivityReport | undefined {
  if (!isRecord(value)) return undefined;
  const source = shortText(value.source, 40);
  const id = shortText(value.id, 100);
  const url = httpsUrl(value.url);
  const date = shortText(value.date, 20);
  const distanceMiles = finite(value.distanceMiles);
  const avalanches = listOf(value.avalanches, activityAvalancheOf);
  if (source === undefined || id === undefined || !url || !avalanches) return undefined;
  if (date === undefined || !LOCAL_DATE.test(date)) return undefined;
  if (distanceMiles === undefined || distanceMiles < 0) return undefined;
  return {
    source,
    id,
    url,
    date,
    distanceMiles,
    title: wordsOf(value.title, REPORT_TITLE_MAX_CHARS),
    region: wordsOf(value.region, ACTIVITY_REGION_MAX_CHARS),
    text: wordsOf(value.text, REPORT_COMMENTS_MAX_CHARS),
    sawAvalanche: value.sawAvalanche === true,
    instability: activitySignsOf(value.instability),
    approximateLocation: value.approximateLocation === true,
    avalanches,
  };
}

function roseCountOf(value: unknown): ApiRoseCount | undefined {
  if (!isRecord(value)) return undefined;
  const aspect = shortText(value.aspect, 20);
  const elevation = shortText(value.elevation, 40);
  const count = countOf(value.count);
  if (aspect === undefined || elevation === undefined || count === undefined) return undefined;
  return { aspect, elevation, count };
}

/** Every item of a list of at most `max`, or undefined when it isn't one or any item is odd. */
function everyOf<T>(
  value: unknown,
  max: number,
  of: (item: unknown) => T | undefined,
): T[] | undefined {
  if (!Array.isArray(value) || value.length > max) return undefined;
  const items = value.map(of).filter((item): item is T => item !== undefined);
  return items.length === value.length ? items : undefined;
}

function activitySourceOf(value: unknown): ApiActivitySource | undefined {
  if (!isRecord(value)) return undefined;
  const id = shortText(value.id, 40);
  const name = shortText(value.name);
  const url = httpsUrl(value.url);
  const status = ACTIVITY_STATUSES.find((s) => s === value.status);
  const collectedAt = setTimeOrNull(value.collectedAt ?? null);
  if (id === undefined || !name || !url || !status || collectedAt === undefined) return undefined;
  return { id, name, url, status, collectedAt };
}

/**
 * The API's avalanche activity JSON is untrusted input. A report that isn't the expected shape is left
 * out. Odd counts, or a source without its credit, make the whole answer undefined. A report's title,
 * region and text are a stranger's words: plain text, cut to a length.
 */
export function toApiActivity(body: unknown): ApiActivity | undefined {
  if (!isRecord(body) || !isRecord(body.summary) || !Array.isArray(body.reports)) return undefined;
  if (body.reports.length > ACTIVITY_MAX_REPORTS) return undefined;
  const avalanches = countOf(body.summary.avalanches);
  const largestSize = sizeOf(body.summary.largestSize);
  const personTriggered = countOf(body.summary.personTriggered);
  const reportCount = countOf(body.summary.reports);
  const reportsWithCracking = countOf(body.summary.reportsWithCracking);
  const reportsWithCollapsing = countOf(body.summary.reportsWithCollapsing);
  if (
    avalanches === undefined ||
    largestSize === undefined ||
    personTriggered === undefined ||
    reportCount === undefined ||
    reportsWithCracking === undefined ||
    reportsWithCollapsing === undefined
  ) {
    return undefined;
  }
  const rose = everyOf(body.summary.rose ?? [], ACTIVITY_MAX_ROSE, roseCountOf);
  const sources = listOf(body.sources, activitySourceOf);
  if (!rose || !sources) return undefined;
  const reports = body.reports
    .map(activityReportOf)
    .filter((r): r is ApiActivityReport => r !== undefined);
  return {
    reports,
    summary: {
      avalanches,
      largestSize,
      personTriggered,
      rose,
      reports: reportCount,
      reportsWithCracking,
      reportsWithCollapsing,
    },
    sources,
  };
}

function mapAvalancheOf(value: unknown): MapAvalanche | undefined {
  const avalanche = activityAvalancheOf(value);
  if (!avalanche || !isRecord(value)) return undefined;
  const id = shortText(value.id, 120);
  const source = shortText(value.source, 40);
  const url = httpsUrl(value.url);
  const date = shortText(value.date, 20);
  const point = pointOf(value);
  const problem = shortText(value.problem ?? "", 40);
  const text = shortText(value.text ?? "", AVALANCHE_MAP_TEXT_MAX_CHARS);
  if (!id || source === undefined || !url || !point) return undefined;
  if (date === undefined || !LOCAL_DATE.test(date)) return undefined;
  if (problem === undefined || text === undefined) return undefined;
  return { ...avalanche, ...point, id, source, url, date, problem, text };
}

function mapGroupOf(value: unknown): MapGroup | undefined {
  if (!isRecord(value)) return undefined;
  const point = pointOf(value);
  const count = countOf(value.count);
  return point && count ? { ...point, count } : undefined;
}

function monthCountOf(value: unknown): { month: number; count: number } | undefined {
  if (!isRecord(value)) return undefined;
  const month = countOf(value.month);
  const count = countOf(value.count);
  if (!month || month > 12 || count === undefined) return undefined;
  return { month, count };
}

/**
 * The API's avalanche map JSON is untrusted input. An avalanche that isn't the expected shape is left
 * out; its text is a stranger's and stays plain text. Odd groups or counts, or a source without its
 * credit, make the whole answer undefined, so the map and its counts can't disagree.
 */
export function toAvalancheMap(body: unknown): AvalancheMap | undefined {
  if (!isRecord(body) || !isRecord(body.summary) || typeof body.grouped !== "boolean") {
    return undefined;
  }
  if (!Array.isArray(body.avalanches) || body.avalanches.length > AVALANCHE_MAP_MAX) {
    return undefined;
  }
  const groups = everyOf(body.groups, AVALANCHE_MAP_MAX_GROUPS, mapGroupOf);
  const avalanches = countOf(body.summary.avalanches);
  const rose = everyOf(body.summary.rose, ACTIVITY_MAX_ROSE, roseCountOf);
  const months = everyOf(body.summary.months, 12, monthCountOf);
  const sources = listOf(body.sources, activitySourceOf);
  if (!groups || avalanches === undefined || !rose || !months || !sources) return undefined;
  return {
    grouped: body.grouped,
    avalanches: body.avalanches
      .map(mapAvalancheOf)
      .filter((a): a is MapAvalanche => a !== undefined),
    groups,
    summary: { avalanches, rose, months },
    sources,
  };
}

/** A string no longer than the avalanche text cap, or undefined. */
function avalancheText(value: unknown): string | undefined {
  return typeof value === "string" && value.length <= AVALANCHE_TEXT_MAX_CHARS ? value : undefined;
}

/** An http or https link, or undefined. Some centers' own pages are still http. */
function webUrl(value: unknown): string | undefined {
  if (typeof value !== "string") return undefined;
  try {
    const { protocol } = new URL(value);
    return protocol === "https:" || protocol === "http:" ? value : undefined;
  } catch {
    return undefined;
  }
}

/** Short text of the center's, such as a rating's words, or undefined. */
function shortText(value: unknown, max = 200): string | undefined {
  return typeof value === "string" && value.length <= max ? value : undefined;
}

/**
 * A rated band, or one with no level (no rating, early season, or a value Medi doesn't know). The
 * level and its word must agree, so the page never shows a number the center didn't give.
 */
function dangerBandOf(value: unknown): ApiDangerBand | undefined {
  if (!isRecord(value)) return undefined;
  const { level, rating } = value;
  const display =
    value.display === undefined || value.display === "" ? null : shortText(value.display, 100);
  if (display === undefined) return undefined;
  if (level === null) {
    if (rating === "noRating" || rating === "earlySeason" || rating === "unknown") {
      return { level: null, state: rating, display };
    }
    return undefined;
  }
  if (typeof level !== "number" || !Number.isInteger(level) || level < 1 || level > 5) {
    return undefined;
  }
  return rating === RATINGS[level - 1] ? { level, state: "rated", display } : undefined;
}

function dangerDayOf(value: unknown): ApiDangerDay | undefined {
  if (!isRecord(value)) return undefined;
  const { day } = value;
  if (day !== "today" && day !== "tomorrow" && day !== "later") return undefined;
  const lower = dangerBandOf(value.lower);
  const middle = dangerBandOf(value.middle);
  const upper = dangerBandOf(value.upper);
  if (!lower || !middle || !upper) return undefined;
  const date =
    typeof value.date === "string" && /^\d{4}-\d{2}-\d{2}$/.test(value.date) ? value.date : null;
  const label = shortText(value.label ?? "", 40) ?? "";
  return { day, date, label, lower, middle, upper };
}

/** A list of the center's texts, each checked by `of`; undefined when any is odd. */
function listOf<T>(value: unknown, of: (item: unknown) => T | undefined): T[] | undefined {
  if (value === undefined || value === null) return [];
  if (!Array.isArray(value) || value.length > AVALANCHE_MAX_LIST) return undefined;
  const out: T[] = [];
  for (const item of value) {
    const parsed = of(item);
    if (parsed === undefined) return undefined;
    out.push(parsed);
  }
  return out;
}

function linkOf(value: unknown): { name: string; url: string } | undefined {
  if (!isRecord(value)) return undefined;
  const name = shortText(value.name);
  const url = webUrl(value.url);
  return name !== undefined && url ? { name, url } : undefined;
}

function problemOf(value: unknown): ApiAvalancheProblem | undefined {
  if (!isRecord(value) || !Array.isArray(value.locations) || value.locations.length > 64) {
    return undefined;
  }
  const name = avalancheText(value.name);
  const rank = finite(value.rank);
  const discussion = avalancheText(value.discussion ?? "");
  if (!name || name.length > 200 || rank === undefined || discussion === undefined) {
    return undefined;
  }
  const likelihood = value.likelihood ?? null;
  const { size } = value;
  if (
    likelihood !== null &&
    (typeof likelihood !== "string" || !/^[A-Za-z]{1,40}$/.test(likelihood))
  ) {
    return undefined;
  }
  let range: ApiAvalancheProblem["size"] = null;
  if (size !== null && size !== undefined) {
    const min = isRecord(size) ? finite(size.min) : undefined;
    const max = isRecord(size) ? finite(size.max) : undefined;
    if (min === undefined || max === undefined) return undefined;
    range = { min, max };
  }
  const locations: string[] = [];
  for (const loc of value.locations) {
    if (!isRecord(loc) || typeof loc.aspect !== "string" || typeof loc.elevation !== "string") {
      return undefined;
    }
    locations.push(`${loc.aspect} ${loc.elevation}`);
  }
  const likelihoodText = value.likelihoodText ?? null;
  if (likelihoodText !== null && shortText(likelihoodText, 80) === undefined) return undefined;
  return {
    name,
    rank,
    likelihood,
    likelihoodText: likelihoodText as string | null,
    size: range,
    locations,
    discussion,
  };
}

function historyProblemOf(value: unknown): ApiHistoryProblem | undefined {
  // The rest of a problem is as in the forecast, so it is checked by the same rules.
  const problem = problemOf(value);
  if (!problem) return undefined;
  return {
    name: problem.name,
    likelihood: problem.likelihood,
    likelihoodText: problem.likelihoodText ?? null,
  };
}

function historyAvalancheOf(value: unknown): ApiHistoryAvalanche | undefined {
  if (!isRecord(value) || !isRecord(value.center)) return undefined;
  const center = linkOf({ name: value.center.name, url: value.url });
  if (!center) return undefined;
  const { danger: bands } = value;
  let danger: ApiHistoryAvalanche["danger"] = null;
  if (bands !== null) {
    if (!isRecord(bands)) return undefined;
    const [upper, middle, lower] = [bands.upper, bands.middle, bands.lower].map(dangerBandOf);
    if (!upper || !middle || !lower) return undefined;
    danger = { upper, middle, lower };
  }
  // Null means Medi didn't read them, which is not the same as none.
  if (value.problems === null) return { center, danger, problems: null };
  if (!Array.isArray(value.problems) || value.problems.length > AVALANCHE_MAX_PROBLEMS) {
    return undefined;
  }
  const problems = listOf(value.problems, historyProblemOf);
  return problems && { center, danger, problems };
}

/**
 * The avalanche part of the API's history JSON, which is untrusted input. Every day must follow the one
 * before, and a rating's number and word must agree. One odd day makes the whole answer unreadable, so the
 * page never shows a rating, or a day without one, that the API didn't give.
 */
export function toApiHistoryDays(body: unknown): ApiHistoryDay[] | undefined {
  if (!isRecord(body) || !Array.isArray(body.days)) return undefined;
  if (body.days.length === 0 || body.days.length > HISTORY_MAX_DAYS) return undefined;
  const days: ApiHistoryDay[] = [];
  for (const value of body.days) {
    if (!isRecord(value) || typeof value.date !== "string" || !isDay(value.date)) return undefined;
    const { date } = value;
    const previous = days.at(-1)?.date;
    if (previous !== undefined && !isNextDay(previous, date)) return undefined;
    const avalanche = value.avalanche === null ? null : historyAvalancheOf(value.avalanche);
    if (avalanche === undefined) return undefined;
    days.push({ date, avalanche });
  }
  return days;
}

/** Today's danger from the forecast that ended: its day needs a date, so it can't pass for another day's. */
function endedTodayOf(value: unknown): ApiAvalancheForecast["endedToday"] | undefined {
  if (!isRecord(value)) return undefined;
  const danger = dangerDayOf(value.danger);
  const endedAt = setTimeOrNull(value.endedAt);
  const until = setTimeOrNull(value.until);
  return danger?.date && endedAt && until ? { danger, endedAt, until } : undefined;
}

/**
 * The API's avalanche forecast JSON is untrusted input. Every danger band must be a level of 1 to
 * 5 with its own word, or no rating; one odd band, day or problem makes the whole answer unreadable,
 * so a rating is never dropped or guessed. Texts stay HTML here: the page parses them with its own
 * short list of tags (app/forecast/center-html.ts). Links must be http or https. The API sends Go's
 * zero time for a missing issue or expiry time; it is read as none.
 */
export function toApiAvalancheForecast(body: unknown): ApiAvalancheForecast | undefined {
  if (!isRecord(body) || !isRecord(body.zone) || !isRecord(body.center)) return undefined;
  const { zone, center, issuedAt, expiresAt, expired, kind, linkOnly } = body;
  const centerName = avalancheText(center.name);
  const centerId = typeof center.id === "string" && center.id.length <= 40 ? center.id : undefined;
  if (!centerName || centerName.length > 200 || centerId === undefined) return undefined;
  const zoneName = avalancheText(zone.name);
  // Some Canadian zone names run past 100 characters.
  if (zoneName === undefined || zoneName.length > 400) return undefined;
  const issued = setTimeOrNull(issuedAt);
  const expires = setTimeOrNull(expiresAt);
  if (issued === undefined || expires === undefined) return undefined;
  if (typeof expired !== "boolean" || typeof linkOnly !== "boolean") return undefined;
  if (kind !== "forecast" && kind !== "summary") return undefined;
  const forecastUrl = webUrl(body.forecastUrl);
  if (!forecastUrl) return undefined;
  const author = avalancheText(body.author ?? "");
  const bottomLine = avalancheText(body.bottomLine ?? "");
  const discussion = avalancheText(body.discussion ?? "");
  if (author === undefined || author.length > 200) return undefined;
  if (bottomLine === undefined || discussion === undefined) return undefined;

  let overallDanger: ApiDangerBand | null = null;
  if (body.overallDanger !== null && body.overallDanger !== undefined) {
    const band = dangerBandOf(body.overallDanger);
    if (!band) return undefined;
    overallDanger = band;
  }
  const rawDanger = body.danger ?? [];
  const rawProblems = body.problems ?? [];
  if (!Array.isArray(rawDanger) || rawDanger.length > AVALANCHE_MAX_DAYS) return undefined;
  if (!Array.isArray(rawProblems) || rawProblems.length > AVALANCHE_MAX_PROBLEMS) return undefined;
  const danger: ApiDangerDay[] = [];
  for (const d of rawDanger) {
    const day = dangerDayOf(d);
    if (!day) return undefined;
    danger.push(day);
  }
  const endedToday = nullable(body.endedToday, endedTodayOf);
  if (endedToday === undefined) return undefined;
  const problems: ApiAvalancheProblem[] = [];
  for (const p of rawProblems) {
    const problem = problemOf(p);
    if (!problem) return undefined;
    problems.push(problem);
  }
  // Fields older answers lack default to an avalanche.org forecast with none of them.
  const source =
    body.source === undefined
      ? { name: "avalanche.org", url: AVALANCHE_ORG_URL }
      : linkOf(body.source);
  if (!source) return undefined;
  let bandNames: ApiAvalancheForecast["bandNames"] = null;
  if (body.bandNames !== null && body.bandNames !== undefined) {
    const names = body.bandNames;
    if (!isRecord(names)) return undefined;
    const upper = shortText(names.upper, 60);
    const middle = shortText(names.middle, 60);
    const lower = shortText(names.lower, 60);
    if (upper === undefined || middle === undefined || lower === undefined) return undefined;
    bandNames = { upper, middle, lower };
  }
  const confidence = body.confidence ?? null;
  if (confidence !== null && shortText(confidence, 100) === undefined) return undefined;
  const travelAdvice = listOf(body.travelAdvice, (a) => avalancheText(a));
  const summaries = listOf(body.summaries, (t) => {
    if (!isRecord(t)) return undefined;
    const title = shortText(t.title);
    const content = avalancheText(t.content);
    return title !== undefined && content !== undefined ? { title, content } : undefined;
  });
  const notices = listOf(body.notices, (n): ApiAvalancheForecast["notices"][number] | undefined => {
    if (!isRecord(n)) return undefined;
    const kind = NOTICE_KINDS.find((k) => k === n.kind);
    const content = avalancheText(n.content);
    return kind === undefined || content === undefined ? undefined : { kind, content };
  });
  const message = avalancheText(body.message ?? "");
  if (!travelAdvice || !summaries || !notices || message === undefined) return undefined;
  let otherForecast: ApiAvalancheForecast["otherForecast"] = null;
  if (body.otherForecast !== null && body.otherForecast !== undefined) {
    const link = linkOf(body.otherForecast);
    if (!link) return undefined;
    otherForecast = link;
  }

  return {
    zone: { name: zoneName, url: webUrl(zone.url) ?? null },
    center: { id: centerId, name: centerName, url: webUrl(center.url) ?? null },
    author,
    issuedAt: issued,
    expiresAt: expires,
    // With no expiry time a forecast never counts as current, whatever the answer says.
    expired: expired || expires === null,
    kind,
    linkOnly,
    overallDanger,
    danger,
    endedToday,
    problems,
    bottomLine,
    discussion,
    forecastUrl,
    source,
    bandNames,
    confidence: confidence as string | null,
    travelAdvice,
    summaries,
    notices,
    message,
    otherForecast,
  };
}

/** A string no longer than the text cap, or undefined. */
function quoted(value: unknown): string | undefined {
  return typeof value === "string" && value.length <= TOWN_TEXT_MAX_CHARS ? value : undefined;
}

/** An ISO time, null for a missing one, or undefined when it is anything else. */
function timeOrNull(value: unknown): string | null | undefined {
  if (value === null || value === undefined) return null;
  return typeof value === "string" && Number.isFinite(Date.parse(value)) ? value : undefined;
}

/** As timeOrNull, but Go's zero time, which the API sends for a time it doesn't have, is null too. */
function setTimeOrNull(value: unknown): string | null | undefined {
  const time = timeOrNull(value);
  return time && Date.parse(time) < Date.parse("1971-01-01T00:00:00Z") ? null : time;
}

function townOf(value: unknown): ApiTown | undefined {
  if (!isRecord(value) || !Array.isArray(value.periods)) return undefined;
  const name = quoted(value.name);
  const distanceKm = finite(value.distanceKm);
  const { issuedAt } = value;
  if (!name || distanceKm === undefined || distanceKm < 0) return undefined;
  if (typeof issuedAt !== "string" || !Number.isFinite(Date.parse(issuedAt))) return undefined;
  const url = httpsUrl(value.url);
  if (!url) return undefined;
  const host = new URL(url).hostname;
  if (host !== "weather.gc.ca" && !host.endsWith(".weather.gc.ca")) return undefined;
  if (value.periods.length === 0 || value.periods.length > TOWN_MAX_PERIODS) return undefined;
  const periods: ApiTownPeriod[] = [];
  for (const p of value.periods) {
    if (!isRecord(p)) return undefined;
    const periodName = quoted(p.name);
    const text = quoted(p.text);
    if (periodName === undefined || text === undefined) return undefined;
    periods.push({ name: periodName, label: quoted(p.label) ?? "", text });
  }
  return { name, region: quoted(value.region) ?? "", distanceKm, issuedAt, url, periods };
}

function alertOf(value: unknown): ApiAlert | undefined {
  if (!isRecord(value)) return undefined;
  const type = quoted(value.type);
  const name = quoted(value.name);
  const text = quoted(value.text);
  const areas = strings(value.areas ?? []);
  const publishedAt = timeOrNull(value.publishedAt);
  const expiresAt = timeOrNull(value.expiresAt);
  if (type === undefined || !name || text === undefined || !areas) return undefined;
  if (publishedAt === undefined || expiresAt === undefined) return undefined;
  return { type, name, text, areas, publishedAt, expiresAt };
}

function alertsOf(value: unknown): ApiTownForecast["alerts"] {
  if (!isRecord(value) || value.status !== "ok" || !Array.isArray(value.items)) {
    return { status: "failed" };
  }
  if (value.items.length > TOWN_MAX_ALERTS) return { status: "failed" };
  const items: ApiAlert[] = [];
  for (const item of value.items) {
    const alert = alertOf(item);
    // One unreadable alert makes the whole list unknown, so no alert is ever dropped unseen.
    if (!alert) return { status: "failed" };
    items.push(alert);
  }
  return { status: "ok", items };
}

function townPartOf(value: unknown): ApiTownForecast["town"] {
  if (!isRecord(value)) return { status: "failed" };
  if (value.status === "none") return { status: "none" };
  if (value.status !== "ok") return { status: "failed" };
  const town = townOf(value.town);
  return town ? { status: "ok", town } : { status: "failed" };
}

/**
 * The API's town forecast JSON is untrusted input. Each part is read on its own: a part with an
 * odd shape counts as failed, so it never hides the other. Links must be https; the town's must be
 * on weather.gc.ca and the Mountain Weather Forecast's on avalanche.ca. Only a body that is not an
 * object is unreadable as a whole. The credit line and licence link are fixed, so the page writes
 * its own and never shows text the API sent in their place.
 */
export function toApiTownForecast(body: unknown): ApiTownForecast | undefined {
  if (!isRecord(body)) return undefined;
  const { townForecast, alerts, mountainWeatherForecast: mwf } = body;
  let mountainWeatherForecast: ApiTownForecast["mountainWeatherForecast"] = null;
  if (isRecord(mwf)) {
    const url = httpsUrl(mwf.url);
    if (url && new URL(url).hostname === "www.avalanche.ca") {
      mountainWeatherForecast = {
        name: text(mwf.name) || "Avalanche Canada Mountain Weather Forecast",
        url,
      };
    }
  }
  return {
    town: townPartOf(townForecast),
    alerts: alertsOf(alerts),
    mountainWeatherForecast,
  };
}

/** How far below zero the low end of a spread or day range may be and still be read as zero. */
const BELOW_ZERO_TOLERANCE = 0.05;

/** A value just below zero as zero (Open-Meteo sends such snowfall, MEDI-618); any other as it is. */
function nearZero(n: number): number {
  return n < 0 && n >= -BELOW_ZERO_TOLERANCE ? 0 : n;
}

/**
 * One percentile spread: five finite numbers in order and a member count, or null. A value just
 * below zero is read as zero.
 */
function spreadOf(value: unknown): ApiSpread | null | undefined {
  if (value === null) return null;
  if (!isRecord(value)) return undefined;
  const p = [value.p10, value.p25, value.p50, value.p75, value.p90].map(finite);
  const members = finite(value.members);
  if (p.some((v) => v === undefined) || members === undefined) return undefined;
  const [p10, p25, p50, p75, p90] = p as number[];
  if (!(p10! <= p25! && p25! <= p50! && p50! <= p75! && p75! <= p90!)) return undefined;
  if (!Number.isInteger(members) || members < 0) return undefined;
  return {
    p10: nearZero(p10!),
    p25: nearZero(p25!),
    p50: nearZero(p50!),
    p75: nearZero(p75!),
    p90: nearZero(p90!),
    members,
  };
}

function spreadsOf(value: unknown, length: number): (ApiSpread | null)[] | undefined {
  if (!Array.isArray(value) || value.length !== length) return undefined;
  const out: (ApiSpread | null)[] = [];
  for (const v of value) {
    const spread = spreadOf(v);
    if (spread === undefined) return undefined;
    out.push(spread);
  }
  return out;
}

function chanceOf(value: unknown): ApiChance | undefined {
  if (!isRecord(value)) return undefined;
  const atLeast = finite(value.atLeast);
  const members = finite(value.members);
  const chance = value.chance === null ? null : finite(value.chance);
  if (atLeast === undefined || members === undefined || chance === undefined) return undefined;
  if (chance !== null && (chance < 0 || chance > 100)) return undefined;
  if (!Number.isInteger(members) || members < 0) return undefined;
  return { atLeast, chance, members };
}

/** A day's chances, or undefined when they aren't a list of them. */
function chancesOf(value: unknown): ApiChance[] | undefined {
  if (!Array.isArray(value)) return undefined;
  const out: ApiChance[] = [];
  for (const c of value) {
    const parsed = chanceOf(c);
    if (!parsed) return undefined;
    out.push(parsed);
  }
  return out;
}

/**
 * One day's snowfall range: three amounts in order with a member count, a low end just below zero
 * read as zero. 0 members (with nulls), null, or no field at all from an older API, is no range.
 */
function daySnowfallOf(value: unknown): ApiDaySnowfall | null | undefined {
  if (value === undefined || value === null) return null;
  if (!isRecord(value)) return undefined;
  const members = finite(value.members);
  if (members === undefined || !Number.isInteger(members) || members < 0) return undefined;
  if (members === 0) {
    return value.p10 === null && value.p50 === null && value.p90 === null ? null : undefined;
  }
  const [p10, p50, p90] = [value.p10, value.p50, value.p90].map(finite);
  if (p10 === undefined || p50 === undefined || p90 === undefined) return undefined;
  if (!(p10 <= p50 && p50 <= p90) || p10 < -BELOW_ZERO_TOLERANCE) return undefined;
  return { p10: nearZero(p10), p50: nearZero(p50), p90: nearZero(p90), members };
}

function probabilityModel(value: unknown, hours: number, dates: string[]) {
  if (!isRecord(value) || typeof value.id !== "string" || typeof value.name !== "string") {
    return undefined;
  }
  const members = finite(value.members);
  const { hourly, daily } = value;
  if (members === undefined || !isRecord(hourly) || !Array.isArray(daily)) return undefined;
  if (daily.length !== dates.length) return undefined;
  const snowTotal = spreadsOf(hourly.snowTotal, hours);
  const precipitationTotal = spreadsOf(hourly.precipitationTotal, hours);
  const gust = spreadsOf(hourly.gust, hours);
  if (!snowTotal || !precipitationTotal || !gust) return undefined;
  // Bad adjusted bands are dropped on their own, like bad adjusted chances below (MEDI-633).
  const adjustedSnowTotal = spreadsOf(hourly.adjustedSnowTotal, hours);
  // So are bad temperatures, or none from an older API: the snow and gust bands still show (MEDI-854).
  const temperature = spreadsOf(hourly.temperature, hours);
  const days: ApiProbabilityModel["daily"] = [];
  for (const [i, day] of daily.entries()) {
    if (!isRecord(day) || day.date !== dates[i]) return undefined;
    const snow = chancesOf(day.snow);
    if (!snow) return undefined;
    const snowfall = daySnowfallOf(day.snowfall);
    if (snowfall === undefined) return undefined;
    // Bad adjusted chances are dropped on their own; the raw ones still show (MEDI-339).
    const adjustedSnow = chancesOf(day.adjustedSnow);
    days.push({ date: dates[i]!, snow, snowfall, ...(adjustedSnow ? { adjustedSnow } : {}) });
  }
  const model: ApiProbabilityModel = {
    id: value.id,
    name: value.name,
    members,
    hourly: {
      snowTotal,
      precipitationTotal,
      gust,
      ...(adjustedSnowTotal ? { adjustedSnowTotal } : {}),
      ...(temperature ? { temperature } : {}),
    },
    daily: days,
  };
  // The same limits as the forecast's factors: a bad one is no factor.
  const factor = finite(value.adjustmentFactor);
  if (factor !== undefined && factor > 0 && factor <= MAX_WATER_FACTOR) {
    model.adjustmentFactor = factor;
  }
  // A kind the page doesn't know is left out rather than failing the answer.
  if (value.kind === "conventional" || value.kind === "ai") model.kind = value.kind;
  return model;
}

/**
 * The API's probabilities JSON is untrusted input: keep only the fields the page shows, each
 * checked for its type, percentiles in order, and every series as long as its times or dates.
 * Anything else makes the whole answer unreadable, so the page never draws half a band.
 */
export function toApiProbabilities(body: unknown): ApiProbabilities | undefined {
  if (!isRecord(body)) return undefined;
  const { hourly, daily, models, combined } = body;
  if (!isRecord(hourly) || !isRecord(daily) || !Array.isArray(models)) return undefined;
  const times = strings(hourly.times);
  const dates = strings(daily.dates);
  if (!times || times.length > PROBABILITIES_MAX_HOURS) return undefined;
  if (!times.every((t) => LOCAL_TIME.test(t))) return undefined;
  if (!dates || !dates.every((d) => LOCAL_DATE.test(d))) return undefined;
  const parsedModels: ApiProbabilityModel[] = [];
  for (const m of models) {
    const parsed = probabilityModel(m, times.length, dates);
    if (!parsed) return undefined;
    parsedModels.push(parsed);
  }
  const all = probabilityModel(combined, times.length, dates);
  if (!all) return undefined;
  const out: ApiProbabilities = { times, dates, models: parsedModels, combined: all };
  const fetchedAt = instantOrNull(body.fetchedAt);
  if (fetchedAt !== null) out.fetchedAt = fetchedAt;
  // Only an adjusted answer that names its station is labelled and explained on the page.
  const { adjustment } = body;
  if (isRecord(adjustment) && adjustment.status === "adjusted") {
    const stationName = text(adjustment.stationName).trim();
    if (stationName) out.adjustment = { stationName };
  }
  return out;
}

/**
 * The API's discussion JSON is untrusted input: every field the page shows must be a string of
 * the right shape, the link https on forecast.weather.gov, and the text no longer than a discussion is. Anything else
 * makes the whole answer unreadable.
 */
export function toApiDiscussion(body: unknown): ApiDiscussion | undefined {
  if (!isRecord(body)) return undefined;
  const { officeId, officeName, productName, issuedAt, text: productText, url } = body;
  if (typeof officeId !== "string" || !/^[A-Z]{3,4}$/.test(officeId)) return undefined;
  if (typeof issuedAt !== "string" || !Number.isFinite(Date.parse(issuedAt))) return undefined;
  if (typeof productText !== "string" || productText.trim() === "") return undefined;
  if (productText.length > DISCUSSION_MAX_CHARS) return undefined;
  const link = httpsUrl(url);
  if (!link || new URL(link).hostname !== "forecast.weather.gov") return undefined;
  return {
    officeId,
    // Without a usable name the page shows the office's code.
    officeName: shortText(officeName ?? "", AREA_TEXT_MAX_CHARS)?.trim() ?? "",
    productName: text(productName) || "Area Forecast Discussion",
    issuedAt,
    text: productText,
    url: link,
  };
}

function snowDayOf(value: unknown): ApiSnowDay | undefined {
  if (!isRecord(value) || typeof value.date !== "string" || !LOCAL_DATE.test(value.date)) {
    return undefined;
  }
  if (value.depth === null) return { date: value.date, depth: null };
  const depth = amount(value.depth);
  if (depth === undefined || depth > SNOW_DEPTH_MAX_INCHES) return undefined;
  return { date: value.date, depth };
}

/** True when `date` is the calendar day right after `previous`; both are "2026-12-26" dates. */
function isNextDay(previous: string, date: string): boolean {
  const next = new Date(`${previous}T00:00:00Z`);
  if (Number.isNaN(next.getTime())) return false;
  next.setUTCDate(next.getUTCDate() + 1);
  return next.toISOString().slice(0, 10) === date;
}

/**
 * The API's snow depth JSON is untrusted input. The station's link must be https on the NRCS site;
 * every day a date, one calendar day after the one before, with a depth in inches or null. Anything else makes the whole answer
 * unreadable, so the chart never draws a guessed day. The API's `latest` is not kept: the page
 * finds the newest reading in the days it draws, so the two can't disagree.
 */
export function toApiSnowDepth(body: unknown): ApiSnowDepth | undefined {
  if (!isRecord(body) || !isRecord(body.station) || !Array.isArray(body.days)) return undefined;
  const { station } = body;
  const id = shortText(station.id, 40);
  const name = shortText(station.name, 200);
  const elevation = finite(station.elevation);
  const distance = amount(station.distance);
  const url = httpsUrl(station.url);
  if (!id || !name?.trim() || elevation === undefined || distance === undefined || !url) {
    return undefined;
  }
  if (new URL(url).hostname !== "wcc.sc.egov.usda.gov") return undefined;
  if (body.days.length === 0 || body.days.length > SNOW_DEPTH_MAX_DAYS) return undefined;
  const days: ApiSnowDay[] = [];
  for (const item of body.days) {
    const day = snowDayOf(item);
    if (!day) return undefined;
    // Oldest first, every calendar day once: the chart and the 7-day change count entries as days.
    if (days.length > 0 && !isNextDay(days[days.length - 1]!.date, day.date)) return undefined;
    days.push(day);
  }
  return { station: { id, name: name.trim(), elevation, distance, url }, days };
}

/** Inches of water a station can report. */
function waterInches(value: unknown): number | undefined {
  const n = amount(value);
  return n !== undefined && n <= SNOW_WATER_MAX_INCHES ? n : undefined;
}

/** Inches of water, or null for a day with none. A field that isn't there at all is not a null. */
function waterOrNull(value: unknown): Value | undefined {
  return value === null ? null : waterInches(value);
}

/** Each network's own site, the only one its links may go to. */
function onNetworkSite(url: string, network: SeasonNetwork): boolean {
  const { hostname } = new URL(url);
  switch (network) {
    case "SNOTEL":
      return hostname === "wcc.sc.egov.usda.gov";
    // The API links the province's dataset page, which Canada's open data site hosts.
    case "BC snow station":
      return (
        hostname === "open.canada.ca" || hostname === "gov.bc.ca" || hostname.endsWith(".gov.bc.ca")
      );
    case "AB snow station":
      return hostname === "rivers.alberta.ca";
  }
}

function seasonNetworkOf(value: unknown): SeasonNetwork | undefined {
  return value === "SNOTEL" || value === "BC snow station" || value === "AB snow station"
    ? value
    : undefined;
}

/** Undefined when it is not a peak; the page writes its date, so the day must be in the month. */
function usualPeakOf(value: unknown): NonNullable<ApiSeasonSummary["usualPeak"]> | undefined {
  if (!isRecord(value)) return undefined;
  const water = waterInches(value.waterInches);
  const month = finite(value.month);
  const day = finite(value.day);
  if (water === undefined || month === undefined || day === undefined) return undefined;
  if (!Number.isInteger(month) || !Number.isInteger(day)) return undefined;
  // 2024 is a leap year, so February 29 passes.
  const date = new Date(Date.UTC(2024, month - 1, day));
  if (month < 1 || date.getUTCMonth() !== month - 1 || date.getUTCDate() !== day) return undefined;
  return { water, month, day };
}

function seasonSummaryOf(value: unknown): ApiSeasonSummary | undefined {
  if (!isRecord(value)) return undefined;
  const date = text(value.date);
  const water = waterInches(value.waterInches);
  const normal = waterInches(value.normalInches);
  const percentOfNormal = nullable(value.percentOfNormal, wholeNumber);
  const usualPeak = nullable(value.usualPeak, usualPeakOf);
  const percentOfPeak = nullable(value.percentOfPeak, wholeNumber);
  if (daysBetween(date, date) === undefined || water === undefined || normal === undefined) {
    return undefined;
  }
  if (percentOfNormal === undefined || usualPeak === undefined || percentOfPeak === undefined) {
    return undefined;
  }
  // The page says "too early" for a missing percent, so that must be why it is missing.
  if (percentOfNormal === null && value.percentReason !== "too_early") return undefined;
  return { date, water, normal, percentOfNormal, usualPeak, percentOfPeak };
}

function seasonDayOf(value: unknown): ApiSeasonDay | undefined {
  if (!isRecord(value)) return undefined;
  const date = text(value.date);
  const water = waterOrNull(value.waterInches);
  const normal = waterOrNull(value.normalInches);
  const p10 = waterOrNull(value.p10Inches);
  const p90 = waterOrNull(value.p90Inches);
  const lowest = waterOrNull(value.lowestInches);
  const highest = waterOrNull(value.highestInches);
  if (water === undefined || normal === undefined) return undefined;
  if (p10 === undefined || p90 === undefined) return undefined;
  if (lowest === undefined || highest === undefined) return undefined;
  return { date, water, normal, p10, p90, lowest, highest };
}

/** How many days the season ending in this year has: 365, or 366 with a February 29. */
function seasonLength(season: number): number | undefined {
  const span = daysBetween(`${season - 1}-10-01`, `${season}-09-30`);
  return span === undefined ? undefined : span + 1;
}

/** A season's label as the API writes it: "2026-27" for 2027. */
function isSeasonLabel(label: unknown, season: number): label is string {
  return label === `${season - 1}-${String(season % 100).padStart(2, "0")}`;
}

function pastSeasonOf(value: unknown): ApiPastSeason | undefined {
  if (!isRecord(value) || !Array.isArray(value.waterInches)) return undefined;
  const season = finite(value.season);
  if (season === undefined || !isSeasonLabel(value.label, season)) return undefined;
  if (value.start !== `${season - 1}-10-01`) return undefined;
  if (value.waterInches.length !== seasonLength(season)) return undefined;
  if (typeof value.highestPeak !== "boolean" || typeof value.lowestPeak !== "boolean") {
    return undefined;
  }
  const water: Value[] = [];
  for (const item of value.waterInches) {
    const inches = waterOrNull(item);
    if (inches === undefined) return undefined;
    water.push(inches);
  }
  const { label, highestPeak, lowestPeak } = value;
  return { season, label, water, highestPeak, lowestPeak };
}

/**
 * The API's season snowpack JSON is untrusted input. The station's and the source's links must be
 * https on the network's own site; the days every date from October 1 to September 30, each value
 * inches or null; each past season whole and listed once. One odd field makes the whole answer
 * unreadable, so the page never draws or writes a guessed number.
 */
export function toApiSnowSeason(body: unknown): ApiSnowSeason | undefined {
  if (!isRecord(body) || !isRecord(body.station) || !isRecord(body.source)) return undefined;
  if (!isRecord(body.normal) || !Array.isArray(body.days) || !Array.isArray(body.pastSeasons)) {
    return undefined;
  }
  const id = shortText(body.station.id, 40);
  const name = shortText(body.station.name, 200)?.trim();
  const network = seasonNetworkOf(body.station.network);
  const elevation = finite(body.station.elevationFeet);
  const distance = amount(body.station.distanceMiles);
  const url = httpsUrl(body.station.url);
  if (!id || !name || !network || !url || elevation === undefined || distance === undefined) {
    return undefined;
  }
  if (!onNetworkSite(url, network) || distance > SEASON_MAX_STATION_MILES) return undefined;

  const sourceName = shortText(body.source.name, 200)?.trim();
  const sourceUrl = httpsUrl(body.source.url);
  const attribution = shortText(body.source.attribution, 500);
  if (!sourceName || !sourceUrl || attribution === undefined) return undefined;
  if (!onNetworkSite(sourceUrl, network)) return undefined;

  const summary = seasonSummaryOf(body.summary);
  const period = shortText(body.normal.period, 100)?.trim();
  const years = nullable(body.normal.years, wholeNumber);
  // The page calls the normal a median, so it must be one.
  if (!summary || body.normal.kind !== "median" || !period || years === undefined) return undefined;
  if (years === 0) return undefined;

  const season = finite(body.season);
  if (season === undefined || !isSeasonLabel(body.seasonLabel, season)) return undefined;
  if (body.days.length !== seasonLength(season)) return undefined;
  const days: ApiSeasonDay[] = [];
  for (const item of body.days) {
    const day = seasonDayOf(item);
    if (!day) return undefined;
    const previous = days[days.length - 1]?.date;
    // October 1 first, then every calendar day once: the chart counts entries as days.
    if (previous ? !isNextDay(previous, day.date) : day.date !== `${season - 1}-10-01`) {
      return undefined;
    }
    days.push(day);
  }

  if (body.pastSeasons.length > SNOW_SEASON_MAX_PAST) return undefined;
  const pastSeasons: ApiPastSeason[] = [];
  for (const item of body.pastSeasons) {
    const past = pastSeasonOf(item);
    if (!past || past.season >= season) return undefined;
    if (pastSeasons.some((p) => p.season === past.season)) return undefined;
    pastSeasons.push(past);
  }
  return {
    station: { id, name, network, elevation, distance, url },
    summary,
    normal: { period, years },
    season,
    label: body.seasonLabel,
    days,
    pastSeasons,
    source: { name: sourceName, url: sourceUrl, attribution },
  };
}

/** A point's latitude and longitude, both in range, or undefined. */
function pointOf(value: Record<string, unknown>): Coordinates | undefined {
  const latitude = finite(value.latitude);
  const longitude = finite(value.longitude);
  if (latitude === undefined || Math.abs(latitude) > 90) return undefined;
  if (longitude === undefined || Math.abs(longitude) > 180) return undefined;
  return { latitude, longitude };
}

/** Inches of snow, or null when the station sent none. A field that isn't there is a null too. */
function snowOrNull(value: unknown): Value | undefined {
  if (value == null) return null;
  const n = amount(value);
  return n !== undefined && n <= SNOW_DEPTH_MAX_INCHES ? n : undefined;
}

/** An ISO 8601 time, or null for anything else. */
function instantOrNull(value: unknown): string | null {
  return typeof value === "string" && Number.isFinite(Date.parse(value)) ? value : null;
}

/** A real calendar day, "2026-12-28". */
function isDay(date: string): boolean {
  return daysBetween(date, date) === 0;
}

function nearbyStationOf(value: unknown): NearbyStation | undefined {
  if (!isRecord(value)) return undefined;
  const id = shortText(value.id, 40);
  const name = shortText(value.name)?.trim();
  const { network } = value;
  if (network !== "SNOTEL" && network !== "BC snow station") return undefined;
  const url = httpsUrl(value.url);
  const point = pointOf(value);
  const elevationFeet = finite(value.elevationFeet);
  const distanceMiles = amount(value.distanceMiles);
  // The day the readings are from: the API keeps a station up to 3 days behind, so the page says
  // the date, and leaves an old reading out of "Right now".
  const date = text(value.date);
  if (!id || !name || !url || !onNetworkSite(url, network) || !point || !isDay(date)) {
    return undefined;
  }
  if (elevationFeet === undefined || distanceMiles === undefined) return undefined;
  // An API from before MEDI-756 sends no time: the page then shows the day alone.
  const readingAt = instantOrNull(value.readingAt);
  const depthInches = snowOrNull(value.depthInches);
  const newSnow24hInches = snowOrNull(value.newSnow24hInches);
  const newSnow3dInches = snowOrNull(value.newSnow3dInches);
  const newSnow7dInches = snowOrNull(value.newSnow7dInches);
  const water = value.waterInches == null ? null : waterInches(value.waterInches);
  const airTempF = value.airTempF == null ? null : finite(value.airTempF);
  if (depthInches === undefined || newSnow24hInches === undefined) return undefined;
  if (newSnow3dInches === undefined || newSnow7dInches === undefined) return undefined;
  if (water === undefined || airTempF === undefined) return undefined;
  if (airTempF !== null && Math.abs(airTempF) > AIR_TEMP_MAX_F) return undefined;
  return {
    id,
    network,
    name,
    elevationFeet,
    distanceMiles,
    ...point,
    url,
    date,
    readingAt,
    depthInches,
    newSnow24hInches,
    newSnow3dInches,
    newSnow7dInches,
    waterInches: water,
    airTempF,
  };
}

/**
 * GET /snow/stations, which is untrusted input. An empty list is no station in range. A missing
 * list, or one station with an odd name, link, place or reading, makes the whole answer unreadable
 * (undefined), so neither the table nor the "Right now" line shows a guessed number.
 */
export function toNearbyStations(body: unknown): NearbyStations | undefined {
  if (!isRecord(body) || !Array.isArray(body.stations)) return undefined;
  if (body.stations.length > NEARBY_STATIONS_MAX) return undefined;
  const stations = listOf(body.stations, nearbyStationOf);
  const unavailable = listOf(body.unavailable ?? [], (station) =>
    isRecord(station) ? shortText(station.name)?.trim() || undefined : undefined,
  );
  const sources = stationSourcesOf(body.sources);
  if (!stations || !unavailable || !sources) return undefined;
  if (unavailable.length > NEARBY_STATIONS_MAX) return undefined;
  return {
    stations,
    unavailable,
    sourceFailed: sources.some((s) => s.failed),
    attributions: attributionsOf(sources, stations),
  };
}

interface StationSource {
  network: string;
  attribution: string;
  failed: boolean;
}

/** The sources a station answer names, or undefined when one is odd. */
function stationSourcesOf(value: unknown): StationSource[] | undefined {
  return listOf(value ?? [], (source) => {
    if (!isRecord(source)) return undefined;
    const attribution = shortText(source.attribution ?? "", 400);
    if (attribution === undefined) return undefined;
    return { network: text(source.network), attribution, failed: source.status === "failed" };
  });
}

/** A licence's statement goes with its stations, so only when one of them shows. */
function attributionsOf(
  sources: readonly StationSource[],
  stations: readonly { network: string }[],
): string[] {
  return sources
    .filter((s) => s.attribution && stations.some((station) => station.network === s.network))
    .map((s) => s.attribution);
}

function mapStationOf(value: unknown): MapStation | undefined {
  if (!isRecord(value)) return undefined;
  const id = shortText(value.id, 40);
  const name = shortText(value.name)?.trim();
  const { network } = value;
  if (network !== "SNOTEL" && network !== "BC snow station") return undefined;
  const url = httpsUrl(value.url);
  const point = pointOf(value);
  const date = text(value.date);
  if (!id || !name || !url || !onNetworkSite(url, network) || !point || !isDay(date)) {
    return undefined;
  }
  const elevationFeet = value.elevationFeet == null ? null : finite(value.elevationFeet);
  const distanceMiles = amount(value.distanceMiles);
  const depthInches = snowOrNull(value.depthInches);
  const newSnow24hInches = snowOrNull(value.newSnow24hInches);
  const water = value.waterInches == null ? null : waterInches(value.waterInches);
  if (elevationFeet === undefined || distanceMiles === undefined) return undefined;
  if (depthInches === undefined || newSnow24hInches === undefined || water === undefined) {
    return undefined;
  }
  return {
    ...{ id, network, name, url, date, elevationFeet, distanceMiles, ...point },
    ...{ depthInches, newSnow24hInches, waterInches: water },
  };
}

/**
 * GET /snow/stations/map, which is untrusted input. A station with an odd name, link, place or reading is
 * left out and the answer says one may be missing, so one bad reading doesn't empty the map.
 */
export function toMapStations(body: unknown): MapStations | undefined {
  if (!isRecord(body) || !Array.isArray(body.stations)) return undefined;
  if (body.stations.length > MAP_STATIONS_MAX) return undefined;
  const stations = body.stations.map(mapStationOf).filter((station) => station !== undefined);
  const sources = stationSourcesOf(body.sources);
  if (!sources) return undefined;
  return {
    stations,
    sourceFailed: stations.length < body.stations.length || sources.some((s) => s.failed),
    attributions: attributionsOf(sources, stations),
  };
}

/** A valid time, which the page writes and the pictures' address holds. */
function validTime(value: unknown): string | undefined {
  const time = typeof value === "string" && value.length <= 40 ? Date.parse(value) : NaN;
  return Number.isFinite(time) ? new Date(time).toISOString() : undefined;
}

/** GET /snow/map/point, untrusted. A missing value is null, never 0. */
export function toSnowPoint(body: unknown): SnowPoint | undefined {
  if (!isRecord(body) || !isRecord(body.source)) return undefined;
  // A field that isn't there is an odd answer, not a place NOAA has no data for.
  if (body.depthInches === undefined || body.waterInches === undefined) return undefined;
  const depthInches = snowOrNull(body.depthInches);
  const water = body.waterInches == null ? null : waterInches(body.waterInches);
  const depthValidAt = validTime(body.depthValidAt);
  const waterValidAt = validTime(body.waterValidAt);
  const name = shortText(body.source.name)?.trim();
  const url = httpsUrl(body.source.url);
  if (depthInches === undefined || water === undefined) return undefined;
  if (!depthValidAt || !waterValidAt || !name || !url) return undefined;
  return { depthInches, waterInches: water, depthValidAt, waterValidAt, source: { name, url } };
}

const PNG_START = [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a];

/** A picture's bytes; it throws for anything that doesn't start as a PNG or is far too long. */
async function readPng(response: Response): Promise<Uint8Array<ArrayBuffer>> {
  const png = new Uint8Array(await response.arrayBuffer());
  if (png.length > SNOW_TILE_MAX_BYTES || PNG_START.some((byte, i) => png[i] !== byte)) {
    throw new Error("not a PNG");
  }
  return png;
}

function nearbyPlaceOf(value: unknown): NearbyPlace | undefined {
  if (!isRecord(value)) return undefined;
  const name = shortText(value.name)?.trim();
  const { kind } = value;
  const point = pointOf(value);
  const elevationFeet = value.elevationFeet === null ? null : finite(value.elevationFeet);
  const distanceMiles = amount(value.distanceMiles);
  const bearingDegrees = finite(value.bearingDegrees);
  if (!name || (kind !== "peak" && kind !== "pass" && kind !== "ski area")) return undefined;
  if (!point || elevationFeet === undefined) return undefined;
  if (distanceMiles === undefined || bearingDegrees === undefined) return undefined;
  return { name, kind, ...point, elevationFeet, distanceMiles, bearingDegrees };
}

/** GET /places/around, untrusted: at most NEARBY_PLACES_MAX places, each checked, or undefined. */
export function toNearbyPlaces(body: unknown): NearbyPlace[] | undefined {
  if (!isRecord(body) || !Array.isArray(body.places)) return undefined;
  if (body.places.length > NEARBY_PLACES_MAX) return undefined;
  return listOf(body.places, nearbyPlaceOf);
}

function sharedPlaceOf(value: unknown): SharedPlace | undefined {
  if (!isRecord(value)) return undefined;
  const id = shortText(value.id, AREA_ID_MAX);
  const name = shortText(value.name)?.trim();
  const point = pointOf(value);
  const elevationFeet = finite(value.elevationFeet);
  const distanceMiles = amount(value.distanceMiles);
  if (!id || !AREA_ID.test(id) || !name || !point) return undefined;
  if (elevationFeet === undefined || distanceMiles === undefined) return undefined;
  // A kind Medi doesn't know yet is still a place.
  const kind = PLACE_KINDS.find((k) => k === value.kind) ?? "other";
  return { id, name, kind, ...point, elevationFeet, distanceMiles };
}

/**
 * GET /places/nearby, or GET /places/official with a point, untrusted: at most `most` places, each
 * checked, or undefined.
 */
export function toSharedPlaces(body: unknown, most = SHARED_PLACES_MAX): SharedPlace[] | undefined {
  if (!isRecord(body) || !Array.isArray(body.places) || body.places.length > most) return undefined;
  const places = body.places.map(sharedPlaceOf);
  return places.every((place) => place !== undefined) ? places : undefined;
}

function officialPlaceOf(value: unknown): OfficialPlace | undefined {
  // The same fields as a shared place, without a distance: no point was asked about.
  const place = isRecord(value) ? sharedPlaceOf({ ...value, distanceMiles: 0 }) : undefined;
  if (!place || !isRecord(value)) return undefined;
  const alsoCalled = listOf(value.alsoCalled, (name) => shortText(name)?.trim() || undefined);
  const region = shortText(value.region)?.trim();
  const state = shortText(value.state)?.trim();
  if (!alsoCalled || !region || !state) return undefined;
  const { id, name, kind, latitude, longitude, elevationFeet } = place;
  return { id, name, alsoCalled, kind, latitude, longitude, elevationFeet, region, state };
}

/**
 * GET /places/official, untrusted: every place checked, or undefined when one is odd. The API always
 * has places, so an empty list is undefined too.
 */
export function toOfficialPlaces(body: unknown): OfficialPlace[] | undefined {
  if (!isRecord(body) || !Array.isArray(body.places)) return undefined;
  if (body.places.length === 0 || body.places.length > OFFICIAL_PLACES_MAX) return undefined;
  const places = body.places.map(officialPlaceOf);
  return places.every((place) => place !== undefined) ? places : undefined;
}

/** Whole days from `from` to `to`, or undefined when either isn't a date. */
function daysBetween(from: string, to: string): number | undefined {
  if (!LOCAL_DATE.test(from) || !LOCAL_DATE.test(to)) return undefined;
  const start = Date.parse(`${from}T00:00:00Z`);
  const end = Date.parse(`${to}T00:00:00Z`);
  if (Number.isNaN(start) || Number.isNaN(end)) return undefined;
  // A real calendar day only: Date.parse rolls "2026-02-30" over to March.
  if (new Date(start).toISOString().slice(0, 10) !== from) return undefined;
  if (new Date(end).toISOString().slice(0, 10) !== to) return undefined;
  return Math.round((end - start) / 86_400_000);
}

function modelScoreOf(value: unknown, periodDays: number): ApiModelScore | undefined {
  if (!isRecord(value)) return undefined;
  const model = shortText(value.model, 100);
  const name = shortText(value.name, 60)?.trim();
  const days = finite(value.days);
  const meanError = finite(value.meanError);
  const meanAbsoluteError = amount(value.meanAbsoluteError);
  if (!model || !name || days === undefined || meanError === undefined) return undefined;
  if (meanAbsoluteError === undefined || meanAbsoluteError > ACCURACY_MAX_INCHES) return undefined;
  if (Math.abs(meanError) > ACCURACY_MAX_INCHES) return undefined;
  if (!Number.isInteger(days) || days < 0 || days > periodDays) return undefined;
  return { model, name, days, meanError, meanAbsoluteError };
}

/**
 * The API's forecast accuracy JSON is untrusted input. The station is checked like the snow
 * depth's: its link https on the NRCS site, or, for a British Columbia station, on open.canada.ca. The period is two real dates, oldest first, at most
 * 60 days and a day of slack; each model's scored days fit in it, each model appears once, and the
 * gaps are finite inches. One odd field makes the whole answer unreadable, so the table never
 * shows a guessed score.
 */
export function toApiForecastAccuracy(body: unknown): ApiForecastAccuracy | undefined {
  if (!isRecord(body) || !isRecord(body.station) || !Array.isArray(body.models)) return undefined;
  const { station } = body;
  const id = shortText(station.id, 40);
  const stationName = shortText(station.name, 200)?.trim();
  const elevation = finite(station.elevation);
  const distance = amount(station.distance);
  const url = httpsUrl(station.url);
  if (!id || !stationName || elevation === undefined || distance === undefined || !url) {
    return undefined;
  }
  // The page tells the user the station is within this distance, so a farther one is not shown.
  if (distance > MAX_STATION_MILES) return undefined;
  // No network is SNOTEL, the answer before British Columbia's stations were added (MEDI-373). Each
  // network's link must be on its own site.
  const network = station.network ?? "SNOTEL";
  if (network !== "SNOTEL" && network !== "BC snow station") return undefined;
  const host = network === "SNOTEL" ? "wcc.sc.egov.usda.gov" : "open.canada.ca";
  if (new URL(url).hostname !== host) return undefined;
  const from = text(body.from);
  const to = text(body.to);
  const span = daysBetween(from, to);
  if (span === undefined || span < 0 || span + 1 > ACCURACY_PERIOD_DAYS + 1) return undefined;
  if (body.models.length > ACCURACY_MAX_MODELS) return undefined;
  const models: ApiModelScore[] = [];
  for (const item of body.models) {
    const score = modelScoreOf(item, span + 1);
    if (!score || models.some((m) => m.model === score.model)) return undefined;
    models.push(score);
  }
  return {
    station: { id, name: stationName, network, elevation, distance, url },
    from,
    to,
    models,
  };
}

/** The most benchmark sites and scores the page lists; a longer answer is not shown. */
const BENCHMARK_MAX_SITES = 50;
const BENCHMARK_MAX_SCORES = 60;

function benchmarkScoreOf(value: unknown): BenchmarkScore | undefined {
  if (!isRecord(value)) return undefined;
  const model = shortText(value.model, 60);
  const daysAhead = value.daysAhead;
  const days = value.days;
  const measuredInches = amount(value.measuredInches);
  const forecastInches = amount(value.forecastInches);
  const ratio = value.ratio === null ? null : amount(value.ratio);
  const correlation = value.correlation === null ? null : finite(value.correlation);
  if (
    !model ||
    typeof daysAhead !== "number" ||
    !Number.isInteger(daysAhead) ||
    typeof days !== "number" ||
    !Number.isInteger(days) ||
    days < 0 ||
    measuredInches === undefined ||
    forecastInches === undefined ||
    ratio === undefined ||
    correlation === undefined ||
    (correlation !== null && Math.abs(correlation) > 1)
  ) {
    return undefined;
  }
  return { model, daysAhead, days, measuredInches, forecastInches, ratio, correlation };
}

/** A benchmark site's station, its link https on its own network's site, as the forecast page's. */
function benchmarkStationOf(value: unknown): BenchmarkStation | undefined {
  if (!isRecord(value)) return undefined;
  const id = shortText(value.id, 40);
  const name = shortText(value.name, 200)?.trim();
  const elevation = finite(value.elevation);
  const distance = amount(value.distance);
  const url = httpsUrl(value.url);
  const network = value.network;
  if (!id || !name || elevation === undefined || distance === undefined || !url) return undefined;
  if (network !== "SNOTEL" && network !== BC_NETWORK) return undefined;
  const host = network === "SNOTEL" ? "wcc.sc.egov.usda.gov" : "open.canada.ca";
  if (new URL(url).hostname !== host || distance > MAX_STATION_MILES) return undefined;
  return { id, name, network, elevation, distance, url };
}

function benchmarkSiteOf(value: unknown): BenchmarkSite | undefined {
  if (!isRecord(value) || !Array.isArray(value.scores)) return undefined;
  const id = shortText(value.id, 60);
  const name = shortText(value.name, 200)?.trim();
  const status = SITE_STATUSES.find((s) => s === value.status);
  if (!id || !name || !status || value.scores.length > BENCHMARK_MAX_SCORES) return undefined;
  let station: BenchmarkStation | null = null;
  if (value.station !== null && value.station !== undefined) {
    const checked = benchmarkStationOf(value.station);
    if (!checked) return undefined;
    station = checked;
  }
  const from = text(value.from);
  const to = text(value.to);
  // A site with a station has a real period, at most the 60 days the API scores.
  if (station) {
    const span = daysBetween(from, to);
    if (span === undefined || span < 0 || span + 1 > ACCURACY_PERIOD_DAYS) return undefined;
  }
  const scores: BenchmarkScore[] = [];
  for (const item of value.scores) {
    const score = benchmarkScoreOf(item);
    if (!score) return undefined;
    scores.push(score);
  }
  const attribution = station?.network === BC_NETWORK ? BC_ATTRIBUTION : null;
  return { id, name, status, station, from, to, scores, attribution };
}

/**
 * GET /forecast-scores/benchmark's answer, which is untrusted input: every site and score checked,
 * or undefined.
 */
export function toBenchmarkScores(body: unknown): BenchmarkScores | undefined {
  if (!isRecord(body) || !Array.isArray(body.sites)) return undefined;
  const minDays = body.minDays;
  const minMeasuredInches = amount(body.minMeasuredInches);
  if (typeof minDays !== "number" || !Number.isInteger(minDays)) return undefined;
  if (minMeasuredInches === undefined || body.sites.length > BENCHMARK_MAX_SITES) return undefined;
  const sites: BenchmarkSite[] = [];
  for (const item of body.sites) {
    const site = benchmarkSiteOf(item);
    if (!site || sites.some((s) => s.id === site.id)) return undefined;
    sites.push(site);
  }
  return { minDays, minMeasuredInches, sites };
}

/** The `code` of an API error body, or undefined when there is none. */
async function errorCode(response: Response): Promise<string | undefined> {
  try {
    const body: unknown = await response.json();
    return isRecord(body) && typeof body.code === "string" ? body.code : undefined;
  } catch {
    return undefined;
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function finite(value: unknown): number | undefined {
  return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}

function text(value: unknown): string {
  return typeof value === "string" ? value : "";
}

/** An array of numbers or nulls, exactly `length` long, or undefined when it is anything else. */
function values(value: unknown, length: number): Value[] | undefined {
  if (!Array.isArray(value) || value.length !== length) return undefined;
  const out: Value[] = [];
  for (const v of value) {
    if (v === null) out.push(null);
    else if (typeof v === "number" && Number.isFinite(v)) out.push(v);
    else return undefined;
  }
  return out;
}

function flags(value: unknown, length: number): boolean[] | undefined {
  if (!Array.isArray(value) || value.length !== length) return undefined;
  return value.every((v) => typeof v === "boolean") ? (value as boolean[]) : undefined;
}

function strings(value: unknown): string[] | undefined {
  if (!Array.isArray(value)) return undefined;
  return value.every((v) => typeof v === "string") ? (value as string[]) : undefined;
}

/** A link the page may render: https only, so the API can't put a script URL in the footer. */
const LOCAL_TIME = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}/;
const MODEL_KINDS: readonly ModelKind[] = ["blend", "conventional", "ai"];
const LOCAL_DATE = /^\d{4}-\d{2}-\d{2}$/;

/**
 * The forecast's adjustment (MEDI-357), or undefined when it is missing or unreadable. A bad one is
 * dropped by itself and never fails the forecast: the page then says no adjustment is available.
 */
function readAdjustment(value: unknown): ApiWaterAdjustment | undefined {
  if (!isRecord(value)) return undefined;
  const status = WATER_ADJUSTMENT_STATUSES.find((s) => s === value.status);
  if (!status) return undefined;
  const modelsWithoutFactor =
    value.modelsWithoutFactor === undefined || value.modelsWithoutFactor === null
      ? []
      : strings(value.modelsWithoutFactor);
  if (!modelsWithoutFactor) return undefined;
  const out: ApiWaterAdjustment = { status, reason: text(value.reason), modelsWithoutFactor };
  if (text(value.stationName)) out.stationName = text(value.stationName);
  if (LOCAL_DATE.test(text(value.from))) out.from = text(value.from);
  if (LOCAL_DATE.test(text(value.to))) out.to = text(value.to);
  return out;
}

/** The largest factor the API uses (ADR-0183); a larger one is a bad answer. */
const MAX_WATER_FACTOR = 10;

/** A model's factor and adjusted hours, all three or nothing: a bad one drops the set, not the model. */
function adjustedValues(
  value: Record<string, unknown>,
  length: number,
): Pick<ApiHourlyModel, "adjustmentFactor" | "adjustedPrecipitation" | "adjustedSnowfall"> {
  const factor = finite(value.adjustmentFactor);
  const adjustedPrecipitation = values(value.adjustedPrecipitation, length);
  const adjustedSnowfall = values(value.adjustedSnowfall, length);
  if (factor === undefined || factor <= 0 || factor > MAX_WATER_FACTOR) return {};
  if (!adjustedPrecipitation || !adjustedSnowfall) return {};
  return { adjustmentFactor: factor, adjustedPrecipitation, adjustedSnowfall };
}

function hourlyModel(value: unknown, length: number, adjusted = false): ApiHourlyModel | undefined {
  if (!isRecord(value) || typeof value.model !== "string") return undefined;
  const fields = [
    "temperature",
    "precipitation",
    "snowWater",
    "rainWater",
    "snowfall",
    "windSpeed",
    "windGust",
    "windDirection",
    "snowDepth",
  ] as const;
  const out: Partial<ApiHourlyModel> = { model: value.model };
  for (const field of fields) {
    const series = values(value[field], length);
    if (!series) return undefined;
    out[field] = series;
  }
  // Optional, since a model may leave it out; when it is there it must be one value per hour.
  if (value.freezingLevel !== undefined) {
    const series = values(value.freezingLevel, length);
    if (!series) return undefined;
    out.freezingLevel = series;
  }
  // Feeds only the Light word, so a bad one leaves this model out of it and never fails the forecast.
  const cloudCover = values(value.cloudCover, length);
  if (cloudCover) out.cloudCover = cloudCover;
  // Adjusted values only count when the forecast's adjustment says "adjusted".
  if (adjusted && value.adjustmentFactor !== undefined) {
    Object.assign(out, adjustedValues(value, length));
  }
  return out as ApiHourlyModel;
}

/** One known ratio source per hour, or null for an unknown value; undefined when it isn't a list. */
function ratioSources(value: unknown, length: number): (SnowRatioSource | null)[] | undefined {
  if (!Array.isArray(value) || value.length !== length) return undefined;
  return value.map((v) =>
    SNOW_RATIO_SOURCES.includes(v as SnowRatioSource) ? (v as SnowRatioSource) : null,
  );
}

function dailyModel(value: unknown, length: number): ApiDailyModel | undefined {
  if (!isRecord(value) || typeof value.model !== "string") return undefined;
  const partial = flags(value.partial, length);
  const snowfall = values(value.snowfall, length);
  if (!partial || !snowfall) return undefined;
  const out: ApiDailyModel = { model: value.model, partial, snowfall };
  // Optional, since an API before MEDI-275 sends none; when there they must be one value per date.
  for (const field of ["high", "low", "maxWindGust"] as const) {
    if (value[field] === undefined) continue;
    const series = values(value[field], length);
    if (!series) return undefined;
    out[field] = series;
  }
  return out;
}

/** One local time or null per date; undefined when it is anything else. */
function localTimes(value: unknown, length: number): (string | null)[] | undefined {
  if (!Array.isArray(value) || value.length !== length) return undefined;
  const out: (string | null)[] = [];
  for (const v of value) {
    if (v === null) out.push(null);
    else if (typeof v === "string" && LOCAL_TIME.test(v)) out.push(v);
    else return undefined;
  }
  return out;
}

/** The conditions' optional series, each one per hour (MEDI-303). */
const CONDITION_SERIES = [
  "apparentTemperature",
  "relativeHumidity",
  "precipitationProbability",
  "cloudCoverLow",
  "cloudCoverMid",
  "cloudCoverHigh",
  "visibility",
] as const satisfies readonly (keyof ApiConditions)[];

/**
 * The point's conditions: the weather code, then each optional series when it is readable.
 * Missing or null: none. Anything else, or a code list that isn't one per hour, makes the answer
 * unreadable like any other bad series. A bad optional series, such as feels-like or cloud cover,
 * is only left out: each feeds one chart or phrase, so it never fails the forecast.
 */
function readConditions(
  value: unknown,
  length: number,
): { ok: true; conditions?: ApiConditions } | { ok: false } {
  if (value === undefined || value === null) return { ok: true };
  if (!isRecord(value)) return { ok: false };
  if (value.weatherCode === undefined) return { ok: true };
  const weatherCode = values(value.weatherCode, length);
  if (!weatherCode) return { ok: false };
  const conditions: ApiConditions = { weatherCode };
  for (const field of CONDITION_SERIES) {
    if (value[field] === undefined || value[field] === null) continue;
    const series = values(value[field], length);
    if (series) conditions[field] = series;
  }
  return { ok: true, conditions };
}

/**
 * Whether the answer was worked out at another elevation (MEDI-348): `derived` true with the place's
 * own elevation and the notes, each note a short plain line. Anything else reads as the place's own.
 */
function readDerived(body: Record<string, unknown>): ApiForecast["derived"] | undefined {
  if (body.derived !== true) return undefined;
  const fromFeet = finite(body.derivedFromElevation);
  if (fromFeet === undefined) return undefined;
  const notes = Array.isArray(body.notes)
    ? body.notes.slice(0, 5).flatMap((n) => {
        const note = shortText(n, 400);
        return note ? [note] : [];
      })
    : [];
  return { fromFeet, notes };
}

/**
 * The API's forecast JSON is untrusted input: keep only the fields the page shows, each checked
 * for its type, and every series checked to be as long as its times or dates. Anything else makes
 * the whole answer unreadable, so the page never draws half a forecast.
 */
export function toApiForecast(body: unknown): ApiForecast | undefined {
  if (!isRecord(body)) return undefined;
  const { point, models, hourly, daily, fetchedAt, source, conditions } = body;
  if (!isRecord(point) || !isRecord(hourly) || !isRecord(daily) || !isRecord(source)) {
    return undefined;
  }
  if (!Array.isArray(models) || !Array.isArray(hourly.models) || !Array.isArray(daily.models)) {
    return undefined;
  }

  const latitude = finite(point.latitude);
  const longitude = finite(point.longitude);
  const elevation = finite(point.elevation);
  if (latitude === undefined || longitude === undefined || elevation === undefined)
    return undefined;
  if (typeof point.timeZone !== "string") return undefined;
  // An API from before MEDI-132 sends no source; its elevation always came from USGS.
  const elevationSource = point.elevationSource ?? "usgs";
  if (elevationSource !== "usgs" && elevationSource !== "open-meteo") return undefined;

  const times = strings(hourly.times);
  const dates = strings(daily.dates);
  if (!times || !times.every((t) => LOCAL_TIME.test(t))) return undefined;
  if (!dates || !dates.every((d) => LOCAL_DATE.test(d))) return undefined;

  // The snow ratio and its source are optional (an older API sends no source), but a value that is
  // there must be one per hour, like every other series.
  const snowRatio =
    hourly.snowRatio === undefined ? undefined : values(hourly.snowRatio, times.length);
  const snowRatioSource =
    hourly.snowRatioSource === undefined
      ? undefined
      : ratioSources(hourly.snowRatioSource, times.length);
  if (hourly.snowRatio !== undefined && !snowRatio) return undefined;
  if (hourly.snowRatioSource !== undefined && !snowRatioSource) return undefined;

  // Sunrise, sunset and the conditions are optional too (MEDI-275), checked the same way.
  const sunrise = daily.sunrise === undefined ? undefined : localTimes(daily.sunrise, dates.length);
  const sunset = daily.sunset === undefined ? undefined : localTimes(daily.sunset, dates.length);
  if ((daily.sunrise !== undefined && !sunrise) || (daily.sunset !== undefined && !sunset)) {
    return undefined;
  }
  const read = readConditions(conditions, times.length);
  if (!read.ok) return undefined;

  const modelList: ApiForecast["models"] = [];
  for (const m of models) {
    if (!isRecord(m) || typeof m.id !== "string" || typeof m.name !== "string") return undefined;
    const kind = MODEL_KINDS.find((k) => k === m.kind);
    modelList.push({
      id: m.id,
      name: m.name,
      primary: m.primary === true,
      ...(kind ? { kind } : {}),
      // Only an explicit false leaves a model out of the spreads; an older API sends nothing.
      inConsensus: m.inConsensus !== false,
    });
  }
  const adjustment = readAdjustment(body.adjustment);
  const hourlyModels: ApiHourlyModel[] = [];
  for (const m of hourly.models) {
    const parsed = hourlyModel(m, times.length, adjustment?.status === "adjusted");
    if (!parsed) return undefined;
    hourlyModels.push(parsed);
  }
  const dailyModels: ApiDailyModel[] = [];
  for (const m of daily.models) {
    const parsed = dailyModel(m, dates.length);
    if (!parsed) return undefined;
    dailyModels.push(parsed);
  }

  const sourceUrl = httpsUrl(source.url);
  const licenceUrl = httpsUrl(source.licenceUrl);
  if (!sourceUrl || !licenceUrl) return undefined;
  const derived = readDerived(body);

  return {
    point: {
      latitude,
      longitude,
      elevation,
      elevationSource,
      name: text(point.name),
      county: text(point.county),
      state: text(point.state),
      country: text(point.country),
      countryCode: text(point.countryCode),
      timeZone: point.timeZone,
    },
    models: modelList,
    hourly: {
      times,
      models: hourlyModels,
      ...(snowRatio ? { snowRatio } : {}),
      ...(snowRatioSource ? { snowRatioSource } : {}),
    },
    daily: {
      dates,
      models: dailyModels,
      ...(sunrise ? { sunrise } : {}),
      ...(sunset ? { sunset } : {}),
    },
    ...(read.conditions ? { conditions: read.conditions } : {}),
    ...(adjustment ? { adjustment } : {}),
    ...(derived ? { derived } : {}),
    fetchedAt: instantOrNull(fetchedAt),
    source: {
      name: text(source.name) || "Open-Meteo",
      url: sourceUrl,
      licence: text(source.licence) || "CC BY 4.0",
      licenceUrl,
    },
  };
}

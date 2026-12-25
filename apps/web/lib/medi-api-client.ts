// Adapter: the Go API's GET /location/forecast-point and GET /weather/forecast, called from the
// Next.js server only. The base URL comes from the caller (app/forecast/load.ts reads MEDI_API_URL);
// fetch is passed in so unit tests run without a network.
import type {
  ApiDailyModel,
  ApiForecast,
  ApiHourlyModel,
  ForecastResult,
  Value,
  WeatherForecastSource,
} from "../app/forecast/forecast";
import type {
  Coordinates,
  ForecastPoint,
  ForecastPointResult,
  ForecastPointSource,
} from "./location-lookup";

// Cap on how long one lookup may wait for the API, so a hung API can't hold a request open.
export const REQUEST_TIMEOUT_MS = 10_000;
// The forecast asks Open-Meteo for seven models after the point lookup, so it gets longer.
export const FORECAST_TIMEOUT_MS = 20_000;

type Fetch = (input: string, init?: RequestInit) => Promise<Response>;

export type MediApiClientOptions = {
  baseUrl: string | undefined;
  fetch: Fetch;
  timeoutMs?: number;
  log?: (message: string) => void;
};

export type MediApiClient = ForecastPointSource & WeatherForecastSource;

export function createMediApiClient(options: MediApiClientOptions): MediApiClient {
  const { fetch, timeoutMs = REQUEST_TIMEOUT_MS, log = () => {} } = options;
  const forecastTimeoutMs = options.timeoutMs ?? FORECAST_TIMEOUT_MS;
  const baseUrl = options.baseUrl?.trim();

  return {
    async getWeatherForecast(coordinates: Coordinates): Promise<ForecastResult> {
      const unavailable = { ok: false, failure: "unavailable" } as const;
      if (!baseUrl) {
        log("MEDI_API_URL is not set; cannot call the API");
        return unavailable;
      }
      let url: URL;
      try {
        url = new URL("/weather/forecast", baseUrl);
      } catch {
        log("MEDI_API_URL is not a valid URL");
        return unavailable;
      }
      url.searchParams.set("latitude", String(coordinates.latitude));
      url.searchParams.set("longitude", String(coordinates.longitude));

      let response: Response;
      try {
        response = await fetch(url.toString(), {
          headers: { accept: "application/json" },
          cache: "no-store",
          signal: AbortSignal.timeout(forecastTimeoutMs),
        });
      } catch (error) {
        log(`weather forecast request failed: ${error instanceof Error ? error.name : "unknown"}`);
        return unavailable;
      }

      // 404 {"code":"not_covered"}: outside the US and Canada. 503 {"code":"daily_limit"}: the
      // API's daily Open-Meteo cap is reached. Any other failure, 400 included, is "unavailable":
      // the page checks the coordinates before it calls.
      if (!response.ok) {
        const code = await errorCode(response);
        if (response.status === 404 && code === "not_covered") {
          return { ok: false, failure: "not_covered" };
        }
        if (response.status === 503 && code === "daily_limit") {
          return { ok: false, failure: "daily_limit" };
        }
        log(`weather forecast returned HTTP ${response.status}`);
        return unavailable;
      }

      let body: unknown;
      try {
        body = await response.json();
      } catch {
        log("weather forecast returned a body that is not JSON");
        return unavailable;
      }
      const forecast = toApiForecast(body);
      if (!forecast) {
        log("weather forecast returned an unexpected shape");
        return unavailable;
      }
      return { ok: true, forecast };
    },

    async getForecastPoint(coordinates: Coordinates): Promise<ForecastPointResult> {
      if (!baseUrl) {
        log("MEDI_API_URL is not set; cannot call the API");
        return { ok: false, failure: "unavailable" };
      }

      let url: URL;
      try {
        url = new URL("/location/forecast-point", baseUrl);
      } catch {
        log("MEDI_API_URL is not a valid URL");
        return { ok: false, failure: "unavailable" };
      }
      url.searchParams.set("latitude", String(coordinates.latitude));
      url.searchParams.set("longitude", String(coordinates.longitude));

      let response: Response;
      try {
        response = await fetch(url.toString(), {
          headers: { accept: "application/json" },
          cache: "no-store",
          signal: AbortSignal.timeout(timeoutMs),
        });
      } catch (error) {
        log(`forecast-point request failed: ${error instanceof Error ? error.name : "unknown"}`);
        return { ok: false, failure: "unavailable" };
      }

      if (response.status === 400) return { ok: false, failure: "rejected" };
      // The API answers 404 with {"code":"not_covered"} for a point outside the US and Canada.
      // Any other 404 (a wrong base URL, say) is a real failure.
      if (response.status === 404 && (await isNotCovered(response))) {
        return { ok: false, failure: "not_covered" };
      }
      if (!response.ok) {
        log(`forecast-point returned HTTP ${response.status}`);
        return { ok: false, failure: "unavailable" };
      }

      let body: unknown;
      try {
        body = await response.json();
      } catch {
        log("forecast-point returned a body that is not JSON");
        return { ok: false, failure: "unavailable" };
      }

      const point = toForecastPoint(body);
      if (!point) {
        log("forecast-point returned an unexpected shape");
        return { ok: false, failure: "unavailable" };
      }
      return { ok: true, point };
    },
  };
}

async function isNotCovered(response: Response): Promise<boolean> {
  return (await errorCode(response)) === "not_covered";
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

// The API's JSON is untrusted input: keep only the fields the page shows, with the right types.
export function toForecastPoint(body: unknown): ForecastPoint | undefined {
  if (!isRecord(body)) return undefined;
  const { coordinates, elevation, location, timeZone } = body;
  if (!isRecord(coordinates) || !isRecord(elevation) || !isRecord(location)) return undefined;

  const latitude = finite(coordinates.latitude);
  const longitude = finite(coordinates.longitude);
  const feet = finite(elevation.feet);
  const meters = finite(elevation.meters);
  if (latitude === undefined || longitude === undefined) return undefined;
  if (feet === undefined || meters === undefined) return undefined;
  if (typeof timeZone !== "string") return undefined;

  return {
    coordinates: { latitude, longitude },
    elevation: { feet, meters },
    location: {
      name: text(location.name),
      county: text(location.county),
      state: text(location.state),
      country: text(location.country),
      countryCode: text(location.country_code),
    },
    timeZone,
  };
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
function httpsUrl(value: unknown): string | undefined {
  if (typeof value !== "string") return undefined;
  try {
    return new URL(value).protocol === "https:" ? value : undefined;
  } catch {
    return undefined;
  }
}

const LOCAL_TIME = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}/;
const LOCAL_DATE = /^\d{4}-\d{2}-\d{2}$/;

function hourlyModel(value: unknown, length: number): ApiHourlyModel | undefined {
  if (!isRecord(value) || typeof value.model !== "string") return undefined;
  const fields = [
    "temperature",
    "precipitation",
    "rain",
    "showers",
    "snowfall",
    "windSpeed",
    "windGust",
    "windDirection",
  ] as const;
  const out: Partial<ApiHourlyModel> = { model: value.model };
  for (const field of fields) {
    const series = values(value[field], length);
    if (!series) return undefined;
    out[field] = series;
  }
  return out as ApiHourlyModel;
}

function dailyModel(value: unknown, length: number): ApiDailyModel | undefined {
  if (!isRecord(value) || typeof value.model !== "string") return undefined;
  const partial = flags(value.partial, length);
  const high = values(value.high, length);
  const low = values(value.low, length);
  const snowfall = values(value.snowfall, length);
  if (!partial || !high || !low || !snowfall) return undefined;
  return { model: value.model, partial, high, low, snowfall };
}

/**
 * The API's forecast JSON is untrusted input: keep only the fields the page shows, each checked
 * for its type, and every series checked to be as long as its times or dates. Anything else makes
 * the whole answer unreadable, so the page never draws half a forecast.
 */
export function toApiForecast(body: unknown): ApiForecast | undefined {
  if (!isRecord(body)) return undefined;
  const { point, models, hourly, daily, fetchedAt, source } = body;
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

  const times = strings(hourly.times);
  const dates = strings(daily.dates);
  if (!times || !times.every((t) => LOCAL_TIME.test(t))) return undefined;
  if (!dates || !dates.every((d) => LOCAL_DATE.test(d))) return undefined;

  const modelList: ApiForecast["models"] = [];
  for (const m of models) {
    if (!isRecord(m) || typeof m.id !== "string" || typeof m.name !== "string") return undefined;
    modelList.push({ id: m.id, name: m.name, primary: m.primary === true });
  }
  const hourlyModels: ApiHourlyModel[] = [];
  for (const m of hourly.models) {
    const parsed = hourlyModel(m, times.length);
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
  const fetched = typeof fetchedAt === "string" && Number.isFinite(Date.parse(fetchedAt));

  return {
    point: {
      latitude,
      longitude,
      elevation,
      name: text(point.name),
      county: text(point.county),
      state: text(point.state),
      country: text(point.country),
      countryCode: text(point.countryCode),
      timeZone: point.timeZone,
    },
    models: modelList,
    hourly: { times, models: hourlyModels },
    daily: { dates, models: dailyModels },
    fetchedAt: fetched ? fetchedAt : null,
    source: {
      name: text(source.name) || "Open-Meteo",
      url: sourceUrl,
      licence: text(source.licence) || "CC BY 4.0",
      licenceUrl,
    },
  };
}

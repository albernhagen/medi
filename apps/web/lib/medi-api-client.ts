// Adapter: the Go API's GET /location/forecast-point, called from the Next.js server only.
// The base URL comes from the caller (app/actions.ts reads MEDI_API_URL); fetch is passed in so
// unit tests run without a network.
import type {
  Coordinates,
  ForecastPoint,
  ForecastPointResult,
  ForecastPointSource,
} from "./location-lookup";

// Cap on how long one lookup may wait for the API, so a hung API can't hold a request open.
export const REQUEST_TIMEOUT_MS = 10_000;

type Fetch = (input: string, init?: RequestInit) => Promise<Response>;

export type MediApiClientOptions = {
  baseUrl: string | undefined;
  fetch: Fetch;
  timeoutMs?: number;
  log?: (message: string) => void;
};

export function createMediApiClient(options: MediApiClientOptions): ForecastPointSource {
  const { fetch, timeoutMs = REQUEST_TIMEOUT_MS, log = () => {} } = options;
  const baseUrl = options.baseUrl?.trim();

  return {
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
  try {
    const body: unknown = await response.json();
    return isRecord(body) && body.code === "not_covered";
  } catch {
    return false;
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

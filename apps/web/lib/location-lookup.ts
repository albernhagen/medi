// Domain: check a typed latitude/longitude and turn the answer from a forecast-point source into
// one of the states the home page shows. No framework, network or environment access here; the
// caller passes the source in (ForecastPointSource is the port, lib/medi-api-client.ts the adapter).

export type Coordinates = { latitude: number; longitude: number };

export type ForecastPoint = {
  coordinates: Coordinates;
  elevation: { feet: number; meters: number };
  location: { name: string; county: string; state: string; country: string; countryCode: string };
  timeZone: string;
};

// Why a source did not return data. "rejected": the API refused the coordinates (HTTP 400).
// "not_covered": the point is outside the US and Canada; nothing is broken.
// "unavailable": anything else (not configured, unreachable, timed out, 5xx, unreadable body).
export type ForecastPointFailure = "rejected" | "not_covered" | "unavailable";

export type ForecastPointResult =
  { ok: true; point: ForecastPoint } | { ok: false; failure: ForecastPointFailure };

export interface ForecastPointSource {
  getForecastPoint(coordinates: Coordinates): Promise<ForecastPointResult>;
}

export type LookupInput = { latitude: string; longitude: string };

export type LookupState =
  | { status: "idle"; input: LookupInput }
  | {
      status: "invalid";
      input: LookupInput;
      errors: { latitude?: string; longitude?: string };
    }
  | { status: "error"; input: LookupInput; message: string }
  | { status: "found"; input: LookupInput; point: ForecastPoint };

export const LATITUDE_MESSAGE = "Enter a latitude from -90 to 90, for example 39.115.";
export const LONGITUDE_MESSAGE = "Enter a longitude from -180 to 180, for example -107.658.";
export const REJECTED_MESSAGE =
  "The forecast service couldn't use these coordinates. Check them and try again.";
export const NOT_COVERED_MESSAGE =
  "Medi covers only the US and Canada. This point is outside both.";
export const UNAVAILABLE_MESSAGE = "We couldn't reach the forecast service. Try again in a minute.";

const FAILURE_MESSAGES: Record<ForecastPointFailure, string> = {
  rejected: REJECTED_MESSAGE,
  not_covered: NOT_COVERED_MESSAGE,
  unavailable: UNAVAILABLE_MESSAGE,
};

// Plain decimal degrees only: "39.1", "-107", ".5". Rejects "", "1e3", "0x10" and "Infinity",
// which Number() would otherwise accept.
const DECIMAL = /^[+-]?(\d+(\.\d*)?|\.\d+)$/;

function parseDegrees(text: string, limit: number): number | undefined {
  const trimmed = text.trim();
  if (!DECIMAL.test(trimmed)) return undefined;
  const value = Number(trimmed);
  return Math.abs(value) <= limit ? value : undefined;
}

export function parseCoordinates(
  input: LookupInput,
):
  | { ok: true; coordinates: Coordinates }
  | { ok: false; errors: { latitude?: string; longitude?: string } } {
  const latitude = parseDegrees(input.latitude, 90);
  const longitude = parseDegrees(input.longitude, 180);
  if (latitude !== undefined && longitude !== undefined) {
    return { ok: true, coordinates: { latitude, longitude } };
  }
  return {
    ok: false,
    errors: {
      ...(latitude === undefined && { latitude: LATITUDE_MESSAGE }),
      ...(longitude === undefined && { longitude: LONGITUDE_MESSAGE }),
    },
  };
}

// Checks the input first and calls the source only when both values are in range.
export async function lookUpLocation(
  input: LookupInput,
  source: ForecastPointSource,
): Promise<LookupState> {
  const parsed = parseCoordinates(input);
  if (!parsed.ok) return { status: "invalid", input, errors: parsed.errors };

  const result = await source.getForecastPoint(parsed.coordinates);
  if (result.ok) return { status: "found", input, point: result.point };
  return { status: "error", input, message: FAILURE_MESSAGES[result.failure] };
}

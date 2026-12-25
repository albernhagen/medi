// Domain: check a typed latitude and longitude. No framework, network or environment access here.

export type Coordinates = { latitude: number; longitude: number };

export type LookupInput = { latitude: string; longitude: string };

export const LATITUDE_MESSAGE = "Enter a latitude from -90 to 90, for example 39.115.";
export const LONGITUDE_MESSAGE = "Enter a longitude from -180 to 180, for example -107.658.";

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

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

// A pasted pair: two plain decimals split by a comma, spaces, or both, such as "39.11, -107.65".
const PAIR = /^\s*([+-]?(?:\d+(?:\.\d*)?|\.\d+))\s*(?:,\s*|\s+)([+-]?(?:\d+(?:\.\d*)?|\.\d+))\s*$/;

/**
 * The point in a latitude and longitude pair typed or pasted into the search box, or null when the
 * text is not one, or a number is out of range (then the text is searched as a place name).
 */
export function parseCoordinatePair(text: string): Coordinates | null {
  const match = PAIR.exec(text);
  if (!match) return null;
  const parsed = parseCoordinates({ latitude: match[1]!, longitude: match[2]! });
  return parsed.ok ? parsed.coordinates : null;
}

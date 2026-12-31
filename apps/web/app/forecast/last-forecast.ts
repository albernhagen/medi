// The last forecast opened on this device (MEDI-645), and where /forecast goes with no point in the
// address. Kept in the browser only. Pure, so it is tested with a fake store; the components pass
// the browser's localStorage.
import type { ChoiceStore } from "../../lib/chart-choices";
import { parseCoordinates } from "../../lib/coordinates";
import { AREA_ID, areaForecastPath, type ApiArea } from "../areas/areas";
import { ELEVATION_PARAM, elevationInput } from "../areas/elevations";
import { forecastPath } from "../sign-in/session";

export interface LastForecast {
  latitude: number;
  longitude: number;
  /** The saved area's id, or null for a place that isn't saved. */
  area: string | null;
  /** The elevation the address named, in feet, or null for the area's default. */
  elevation: number | null;
}

/** What the fallback needs of a saved area. */
export type StartArea = Pick<ApiArea, "id" | "name" | "latitude" | "longitude">;

/** The localStorage key holding the last forecast. */
export const LAST_FORECAST_KEY = "medi.lastForecast";

/** The browser's localStorage, or null on the server or when reading it throws. */
export function deviceStore(): ChoiceStore | null {
  try {
    return typeof localStorage === "undefined" ? null : localStorage;
  } catch {
    return null;
  }
}

/** The remembered forecast, or null: nothing kept, storage off, or a value that isn't one. */
export function readLastForecast(store: ChoiceStore | null): LastForecast | null {
  try {
    const value: unknown = JSON.parse(store?.getItem(LAST_FORECAST_KEY) ?? "null");
    if (typeof value !== "object" || value === null) return null;
    const { latitude, longitude, area, elevation } = value as Record<string, unknown>;
    if (typeof latitude !== "number" || typeof longitude !== "number") return null;
    const point = parseCoordinates({ latitude: String(latitude), longitude: String(longitude) });
    if (!point.ok) return null;
    return {
      ...point.coordinates,
      area: typeof area === "string" && AREA_ID.test(area) ? area : null,
      elevation: typeof elevation === "number" ? elevationInput(String(elevation)) : null,
    };
  } catch {
    return null;
  }
}

/** Keeps the forecast; when storage is missing or throws, nothing is remembered. */
export function writeLastForecast(store: ChoiceStore | null, last: LastForecast): void {
  try {
    store?.setItem(LAST_FORECAST_KEY, JSON.stringify(last));
  } catch {
    // Nothing to do: /forecast falls back to the first saved area.
  }
}

function lastPath({ latitude, longitude, area, elevation }: LastForecast): string {
  const path =
    area === null
      ? forecastPath({ latitude: String(latitude), longitude: String(longitude) })
      : areaForecastPath({ id: area, latitude, longitude });
  return elevation === null
    ? path
    : `${path}&${new URLSearchParams({ [ELEVATION_PARAM]: String(elevation) })}`;
}

/**
 * Where /forecast with no point goes: the remembered forecast, else the first saved area by name (the
 * Areas table's order), else null for "Find a place". A remembered area that isn't saved any more is
 * passed over. `areas` is null when they couldn't be read: then a delete can't be told from a
 * failure, so the remembered forecast opens.
 */
export function startPath(
  last: LastForecast | null,
  areas: readonly StartArea[] | null,
): string | null {
  if (last && (last.area === null || areas === null || areas.some((a) => a.id === last.area))) {
    return lastPath(last);
  }
  const [first] = [...(areas ?? [])].sort((a, b) => a.name.localeCompare(b.name, "en-US"));
  return first ? areaForecastPath(first) : null;
}

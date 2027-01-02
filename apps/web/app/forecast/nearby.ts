// Domain for the forecast page's "Nearby stations and places" section (MEDI-306): the API's
// GET /snow/stations and GET /places/around answers, the station table's rows and the place list's
// lines. The map of them is the Maps view's (maps.ts, MEDI-811). Pure functions only: no React, no fetch, no clock.
// The API's shapes are in docs/features/snow-stations.md and nearby-stations-and-places.md.

import { parseCoordinates, type Coordinates } from "../../lib/coordinates";
import type { RateLimited } from "../../lib/rate-limit";
import {
  distance,
  elevation,
  fullTemperature,
  length,
  UNIT_SYSTEM,
  type UnitSystem,
} from "../../lib/units";
import { placeAreaName, savedAt, type ApiArea } from "../areas/areas";
import type { ForecastState, Value } from "./forecast";
import { dated, type Dated } from "./freshness";
import {
  dayText,
  depthText,
  distanceText,
  stationName,
  type ApiSnowDepth,
  type SnowDepthResult,
} from "./measured-depth";
import { compassWord } from "./right-now";

/** How far the API looks for stations and for places, in miles; the page's sentences say it. */
export const STATION_MILES = 15;
export const PLACE_MILES = 10;

export type StationNetwork = "SNOTEL" | "BC snow station";

/** One nearby station and its newest day's readings; a value the station didn't send is null. */
export interface NearbyStation extends Coordinates {
  id: string;
  network: StationNetwork;
  name: string;
  elevationFeet: number;
  distanceMiles: number;
  /** The station's page (https only). */
  url: string;
  /** The station's day the readings are from, such as "2026-12-28". */
  date: string;
  /** When the readings were taken, ISO 8601; null when the API didn't say. */
  readingAt: string | null;
  /** Inches of snow on the ground. */
  depthInches: Value;
  /** The rise in depth, in inches, never below 0. */
  newSnow24hInches: Value;
  newSnow3dInches: Value;
  newSnow7dInches: Value;
  waterInches: Value;
  airTempF: Value;
}

export interface NearbyStations {
  /** At most 3, nearest first. */
  stations: NearbyStation[];
  /** The names of stations in range that didn't answer this time. */
  unavailable: string[];
  /** Whether any station source failed, so an empty list may not mean "none in range". */
  sourceFailed: boolean;
  /** The statements the shown stations' data licences ask for. */
  attributions: string[];
}

export type NearbyStationsResult = ({ ok: true } & NearbyStations) | { ok: false } | RateLimited;

/** Port: the API's GET /snow/stations. lib/medi-api-client.ts is the adapter. */
export interface SnowStationsSource {
  getNearbyStations(coordinates: Coordinates): Promise<NearbyStationsResult>;
}

export type NearbyPlaceKind = "peak" | "pass" | "ski area";

/** A named peak, pass or ski area near the point. */
export interface NearbyPlace extends Coordinates {
  name: string;
  kind: NearbyPlaceKind;
  /** Null when it isn't known. */
  elevationFeet: number | null;
  distanceMiles: number;
  /** From the point to the place, in degrees clockwise from north. */
  bearingDegrees: number;
}

export type NearbyPlacesResult = { ok: true; places: NearbyPlace[] } | { ok: false } | RateLimited;

/** Port: the API's GET /places/around. lib/medi-api-client.ts is the adapter. */
export interface NearbyPlacesSource {
  getNearbyPlaces(coordinates: Coordinates): Promise<NearbyPlacesResult>;
}

/** The point to ask about, or null when there is no forecast to put the section on. */
function nearbyPoint(state: ForecastState): Coordinates | null {
  if (state.status !== "ready") return null;
  const parsed = parseCoordinates(state.input);
  return parsed.ok ? parsed.coordinates : null;
}

export async function lookUpNearbyStations(
  state: ForecastState,
  source: SnowStationsSource,
): Promise<NearbyStationsResult> {
  const point = nearbyPoint(state);
  return point ? source.getNearbyStations(point) : { ok: false };
}

export async function lookUpNearbyPlaces(
  state: ForecastState,
  source: NearbyPlacesSource,
): Promise<NearbyPlacesResult> {
  const point = nearbyPoint(state);
  return point ? source.getNearbyPlaces(point) : { ok: false };
}

// --- The station table ---

/** "Red Mountain Pass SNOTEL", or a British Columbia station's name with its network. */
export function nearbyStationName(station: Pick<NearbyStation, "name" | "network">): string {
  return station.network === "SNOTEL"
    ? stationName(station.name)
    : `${station.name} BC snow station`;
}

/** One table row, as text. A null cell is a missing value: a dash, never 0. */
export interface StationRow extends Coordinates {
  id: string;
  name: string;
  /** "11,060 ft, 0.5 miles away". */
  where: string;
  distanceMiles: number;
  url: string;
  /** When the latest reading was taken; null when the API gave only its day. */
  readAt: Dated | null;
  /** The latest reading's day, "Sat, Dec 26". */
  day: string;
  /** In the order of STATION_COLUMNS. */
  cells: (string | null)[];
  /** Whether it opens a 30-day depth chart: Medi has that history for SNOTEL stations only. */
  chart: boolean;
}

/** The measurement columns, after the station's own. */
export const STATION_COLUMNS = [
  "Depth",
  "New, 24 hours",
  "New, 3 days",
  "New, 7 days",
  "Water content",
  "Air temperature",
] as const;

/** The table's rows, in the API's order: nearest first. `zone` is the area's, for the reading times. */
export function stationRows(
  stations: readonly NearbyStation[],
  zone: string,
  units: UnitSystem = UNIT_SYSTEM,
): StationRow[] {
  const inches = (value: Value) => (value === null ? null : depthText(value, units));
  return stations.map((s) => ({
    id: s.id,
    name: nearbyStationName(s),
    where: `${elevation(s.elevationFeet, units)}, ${distanceText(s.distanceMiles, units)}`,
    distanceMiles: s.distanceMiles,
    latitude: s.latitude,
    longitude: s.longitude,
    url: s.url,
    readAt:
      s.readingAt === null
        ? null
        : dated(s.network === "SNOTEL" ? "snotelStation" : "bcStation", s.readingAt, zone),
    day: dayText(s.date),
    cells: [
      inches(s.depthInches),
      inches(s.newSnow24hInches),
      inches(s.newSnow3dInches),
      inches(s.newSnow7dInches),
      s.waterInches === null
        ? null
        : length(s.waterInches, { system: units, kind: "water", rounding: "tenths" }),
      s.airTempF === null ? null : fullTemperature(s.airTempF, units),
    ],
    chart: s.network === "SNOTEL",
  }));
}

/** The sentence in the table's place when it has no row. */
export function noStationsText(result: NearbyStations, units: UnitSystem = UNIT_SYSTEM): string {
  if (result.unavailable.length > 0 || result.sourceFailed) return STATIONS_FAILED;
  return `No snow station is within ${distance(STATION_MILES, units)} of this point, so there are no measurements to show.`;
}

export const STATIONS_FAILED =
  "The nearby snow stations didn't answer. Reload the page in a few minutes.";

/** Under the table: the stations in range that are missing from it, or null. */
export function missingStationsText(result: NearbyStations): string | null {
  const { unavailable } = result;
  if (unavailable.length === 0) {
    return result.sourceFailed ? "One source didn't answer, so a station may be missing." : null;
  }
  return `${unavailable.join(" and ")} didn't answer, so ${
    unavailable.length === 1 ? "it isn't" : "they aren't"
  } in the table.`;
}

/**
 * The asked station's own 30 days, or why there are none. The API answers with the station nearest
 * the asked station's place that has readings, so another station's id means this one has none. The
 * distance shown is from the forecast's point, not from the station to itself.
 */
export function ownDepth(
  result: SnowDepthResult,
  row: Pick<StationRow, "id" | "distanceMiles">,
): { ok: true; depth: ApiSnowDepth } | { ok: false; message: string | RateLimited } {
  if (!result.ok) {
    if (result.failure === "rate_limited") return { ok: false, message: result };
    return { ok: false, message: result.failure === "no_station" ? NO_DEPTHS : DEPTH_FAILED };
  }
  const { depth } = result;
  if (depth.station.id !== row.id) return { ok: false, message: NO_DEPTHS };
  return {
    ok: true,
    depth: { ...depth, station: { ...depth.station, distance: row.distanceMiles } },
  };
}

export const NO_DEPTHS = "This station has no depth reading in the last 30 days.";
export const DEPTH_FAILED =
  "The 30-day depth didn't load from SNOTEL. Close the row, then open it again in a few minutes.";

// --- The places ---

/** The API's order, with what the list shows and saves. */
export interface PlaceRow extends Coordinates {
  name: string;
  /** "Peak, 12,890 ft, 1 mile north". */
  about: string;
  /** Whether the user already has an area there. */
  saved: boolean;
}

/** "1.2 miles northeast". */
function direction(place: NearbyPlace, units: UnitSystem): string {
  return `${distanceText(place.distanceMiles, units).replace(/ away$/, "")} ${compassWord(place.bearingDegrees)}`;
}

export function placeRows(
  places: readonly NearbyPlace[],
  areas: readonly ApiArea[],
  units: UnitSystem = UNIT_SYSTEM,
): PlaceRow[] {
  return places.map((place) => ({
    name: placeAreaName(place.name, place),
    about: [
      place.kind.charAt(0).toUpperCase() + place.kind.slice(1),
      ...(place.elevationFeet === null ? [] : [elevation(place.elevationFeet, units)]),
      direction(place, units),
    ].join(", "),
    latitude: place.latitude,
    longitude: place.longitude,
    saved: savedAt(areas, place) !== undefined,
  }));
}

export const noPlacesText = (units: UnitSystem = UNIT_SYSTEM) =>
  `No named peak, pass or ski area is within ${distance(PLACE_MILES, units)} of this point.`;
export const PLACES_FAILED = "The nearby places didn't load. Reload the page in a few minutes.";

// --- The station table's rows on the page ---

/** The id of a station's table row, which its opened chart's id starts with. */
export const stationRowId = (id: string) => `station-${id}`;

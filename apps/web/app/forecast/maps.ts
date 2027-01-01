// Domain for the area page's Maps view (MEDI-811, docs/features/area-maps.md): the ports for NOAA's snow
// analysis and the snow stations round a point, the choices an address holds, the key's colours, the map's
// pins and the view's sentences. The rules for the reported avalanches on it (MEDI-812) are the Areas map's,
// in areas/avalanche-layer.ts. Pure functions only: no React, no fetch, no clock.
// The API's shapes are in docs/features/snow-map.md and docs/features/snow-stations-map.md.
import { type Coordinates } from "../../lib/coordinates";
import { httpsUrl } from "../../lib/https-url";
import type { RateLimited } from "../../lib/rate-limit";
import { tooManyRequestsText } from "../../lib/rate-limit";
import { distance, elevation, length, type UnitSystem } from "../../lib/units";
import { savedAt, type ApiArea } from "../areas/areas";
import { NEAR_RANGES } from "../areas/avalanche-layer";
import { SNOW_ZOOMS, type ZoneMapPin } from "../areas/map-style";
import { AVALANCHE_ORG_URL, observationsLink, type AvalancheResult } from "./avalanche-forecast";
import { MIN_NAME, MIN_URL } from "./avalanche-reports";
import type { ForecastState, Value } from "./forecast";
import { dayText } from "./measured-depth";
import { nearbyStationName, type NearbyPlace, type NearbyStation } from "./nearby";
import { sourceLink, type SourceLink } from "./sources";
import { isCanadian } from "./town-forecast";

// --- The ports and what comes through them ---

export const SNOW_LAYERS = ["depth", "water"] as const;
/** NOAA's two maps: the snow's depth, and the water in it. */
export type SnowLayer = (typeof SNOW_LAYERS)[number];

/** One standard web map tile of a snow map. */
export interface SnowTile {
  layer: SnowLayer;
  z: number;
  x: number;
  y: number;
}

/** What NOAA's daily snow analysis says about a point. */
export interface SnowPoint {
  /** Null where NOAA has no data, never 0. */
  depthInches: Value;
  waterInches: Value;
  /** The time each analysis is for, ISO 8601. */
  depthValidAt: string;
  waterValidAt: string;
  source: { name: string; url: string };
}

export type SnowPointResult = { ok: true; point: SnowPoint } | { ok: false } | RateLimited;
export type SnowTileResult =
  { ok: true; png: Uint8Array<ArrayBuffer> } | { ok: false } | RateLimited;

/** Port: the API's GET /snow/map. lib/medi-api-client.ts is the adapter. */
export interface SnowMapSource {
  getSnowTile(tile: SnowTile, signal?: AbortSignal): Promise<SnowTileResult>;
  getSnowPoint(point: Coordinates, signal?: AbortSignal): Promise<SnowPointResult>;
}

/** A station on the map with its newest day's readings; a value it didn't send is null. */
export type MapStation = Pick<
  NearbyStation,
  | "id"
  | "network"
  | "name"
  | "latitude"
  | "longitude"
  | "distanceMiles"
  | "url"
  | "date"
  | "depthInches"
  | "newSnow24hInches"
  | "waterInches"
> & { elevationFeet: number | null };

export interface MapStations {
  /** Nearest first, within STATION_MILES. */
  stations: MapStation[];
  /** Whether a source failed, so a station may be missing. */
  sourceFailed: boolean;
  /** The statements the shown stations' data licences ask for. */
  attributions: string[];
}

export type MapStationsResult = ({ ok: true } & MapStations) | { ok: false } | RateLimited;

/** Port: the API's GET /snow/stations/map. */
export interface MapStationsSource {
  getMapStations(point: Coordinates, signal?: AbortSignal): Promise<MapStationsResult>;
}

/** How far the API looks for the map's stations, in miles; the view's sentence says it. */
export const STATION_MILES = 50;

const WHOLE_NUMBER = /^\d{1,3}$/;

/** The tile an address names, or null when it isn't one the API has. */
export function readTile(named: Record<"layer" | "z" | "x" | "y", string>): SnowTile | null {
  const layer = SNOW_LAYERS.find((one) => one === named.layer);
  if (!layer || ![named.z, named.x, named.y].every((text) => WHOLE_NUMBER.test(text))) return null;
  const [z, x, y] = [Number(named.z), Number(named.x), Number(named.y)];
  if (z < SNOW_ZOOMS.min || z > SNOW_ZOOMS.max) return null;
  return x < 2 ** z && y < 2 ** z ? { layer, z, x, y } : null;
}

export const TILES_ROUTE = "/forecast/maps/snow";

/**
 * The address the map fills in for each tile. It holds the analysis's time, so a new analysis is a new
 * address and the browser never shows an old picture it kept under the new date.
 */
export function tilesAddress(origin: string, layer: SnowLayer, validAt: string): string {
  return `${origin}${TILES_ROUTE}/${layer}/{z}/{x}/{y}?at=${encodeURIComponent(validAt)}`;
}

// --- The choices, kept in the address ---

export const BACKGROUNDS = ["depth", "water", "danger"] as const;
export type Background = (typeof BACKGROUNDS)[number];

export const BACKGROUND_LABELS: Record<Background, string> = {
  depth: "Snow depth",
  water: "Snow water",
  danger: "Danger",
};

/** What "Show" can add to the map, and whether it is on at first. A new switch adds a line here. */
export const SWITCHES = [
  { name: "stations", label: "Stations", on: true },
  { name: "places", label: "Places", on: false },
  // Last, so the time range they share stands beside them.
  { name: "avalanches", label: "Avalanches", on: true },
  { name: "reports", label: "Field reports", on: false },
] as const;
export type SwitchName = (typeof SWITCHES)[number]["name"];

/** How far back the reported avalanches and field reports go. */
export type MapRange = (typeof NEAR_RANGES)[number][0];
const FIRST_RANGE: MapRange = "30";

export interface MapChoices {
  background: Background;
  shown: Record<SwitchName, boolean>;
  range: MapRange;
}

const BACKGROUND_PARAM = "map";
const RANGE_PARAM = "range";

/** The range a parameter or a select names; anything else is the first. */
export const mapRange = (value: string | null): MapRange =>
  NEAR_RANGES.find(([range]) => range === value)?.[0] ?? FIRST_RANGE;

/** What a link to the map with the reported avalanches takes out of the address: their switch's "off". */
export const MAP_LINK_CHANGES = { avalanches: null } as const;

/** The choices an address holds; anything missing or unknown is as the view first opens. */
export function choicesFrom(query: string): MapChoices {
  const params = new URLSearchParams(query);
  const shown = Object.fromEntries(
    SWITCHES.map(({ name, on }) => {
      const value = params.get(name);
      return [name, value === "on" || (value !== "off" && on)];
    }),
  ) as MapChoices["shown"];
  const background = BACKGROUNDS.find((one) => one === params.get(BACKGROUND_PARAM)) ?? "depth";
  return { background, shown, range: mapRange(params.get(RANGE_PARAM)) };
}

/** The address's parameters for these choices, for forecastHref; null takes one out. */
export function choiceParams({
  background,
  shown,
  range,
}: MapChoices): Record<string, string | null> {
  return {
    [BACKGROUND_PARAM]: background,
    [RANGE_PARAM]: range === FIRST_RANGE ? null : range,
    ...Object.fromEntries(
      SWITCHES.map(({ name, on }) => [
        name,
        shown[name] === on ? null : shown[name] ? "on" : "off",
      ]),
    ),
  };
}

// --- The key ---

/**
 * NOAA's colour steps, from its legend (docs/features/snow-map.md): where each colour starts, in
 * centimetres of snow or millimetres of water. Below the first one its pictures are clear.
 */
const STEPS: Record<SnowLayer, readonly (readonly [number, string])[]> = {
  depth: [
    [1, "#abc1bf"],
    [5, "#66c1c4"],
    [10, "#63a9cb"],
    [25, "#5079c8"],
    [50, "#3c3fc2"],
    [100, "#5720c3"],
    [150, "#7d01bb"],
    [250, "#b404b1"],
    [500, "#a91377"],
    [750, "#992b50"],
    [1000, "#8b4545"],
  ],
  water: [
    [1, "#80a5c0"],
    [5, "#5f7eb5"],
    [10, "#4448ab"],
    [25, "#462ca7"],
    [50, "#501490"],
    [100, "#8722a4"],
    [150, "#9b3394"],
    [250, "#bd589a"],
    [500, "#bd7290"],
    [750, "#c38e96"],
    [1000, "#b39e99"],
  ],
};

const PER_INCH: Record<SnowLayer, number> = { depth: 2.54, water: 25.4 };

/** NOAA's own rounding in inches: "0.04", "0.39", "3.9", "39". */
function stepNumber(metric: number, layer: SnowLayer, system: UnitSystem): string {
  if (system === "metric") return String(metric);
  const inches = metric / PER_INCH[layer];
  return String(Number(inches.toFixed(inches < 1 ? 2 : inches < 9.95 ? 1 : 0)));
}

/** The unit a key's numbers are in, in words. */
export function keyUnit(layer: SnowLayer, system: UnitSystem): string {
  if (system === "imperial") return "inches";
  return layer === "depth" ? "centimetres" : "millimetres";
}

export interface KeyStep {
  colour: string;
  /** Where the colour starts, as the key writes it. */
  from: string;
  /** "3.9 to 9.8", or "394 or more": what a screen reader hears. */
  words: string;
}

export function keySteps(layer: SnowLayer, system: UnitSystem): KeyStep[] {
  const steps = STEPS[layer];
  const numbers = steps.map(([at]) => stepNumber(at, layer, system));
  return steps.map(([, colour], i) => ({
    colour,
    from: numbers[i]!,
    words: i + 1 < numbers.length ? `${numbers[i]} to ${numbers[i + 1]}` : `${numbers[i]} or more`,
  }));
}

/** What no colour means: NOAA's pictures are clear for both, so the map can't tell them apart. */
export function noColourText(layer: SnowLayer, system: UnitSystem): string {
  const { from } = keySteps(layer, system)[0]!;
  const units = keyUnit(layer, system);
  const unit = from === "1" ? units.slice(0, -1) : units;
  return `No colour: less than ${from} ${unit}, or no NOAA data. Select a place to see which.`;
}

// --- What NOAA has at the area's own point ---

/** Whether NOAA has nothing at the point, so neither of its maps is offered. */
export function hasNoSnowData({ depthInches, waterInches }: SnowPoint): boolean {
  return depthInches === null && waterInches === null;
}

/** NOAA's grid ends at about 54° north. An area with no data well south of that isn't too far north. */
const NEAR_THE_EDGE = 52;

export function noSnowDataText({ latitude }: Coordinates): string {
  return latitude >= NEAR_THE_EDGE
    ? "NOAA's snow map doesn't reach this far north."
    : "NOAA's snow map has no data here.";
}

export const SNOW_LOADING = "Loading NOAA's snow map.";
export const SNOW_FAILED = "NOAA's snow map didn't load.";
export const SNOW_GAPS =
  "Part of NOAA's snow map didn't load, so a place with no colour may still have snow.";
export const SNOW_NEEDS_BASE_MAP =
  "Snow depth and Snow water are off, because they need the background map.";

/** A failed answer's own sentence, or the wait past the rate limit. */
export function failedText(result: { ok: false } | RateLimited, sentence: string): string {
  return "failure" in result ? tooManyRequestsText(result.retryAfterSeconds) : sentence;
}

const snowText = (inches: number, system: UnitSystem) => length(inches, { system });
const waterText = (inches: number, system: UnitSystem) =>
  length(inches, { system, kind: "water", rounding: "tenths" });

/** "NOAA's estimate: 34″ of snow, holding 11.7″ of water." Missing data is never said as no snow. */
export function estimateText(point: SnowPoint, system: UnitSystem): string {
  const { depthInches: depth, waterInches: water } = point;
  if (depth === null && water === null) return "NOAA has no snow data at this place.";
  if (depth === null) {
    return `NOAA's estimate: ${waterText(water!, system)} of water in the snow. It has no depth here.`;
  }
  if (depth === 0) return "NOAA's estimate: no snow on the ground.";
  const held = water === null ? "" : `, holding ${waterText(water, system)} of water`;
  return `NOAA's estimate: ${snowText(depth, system)} of snow${held}.`;
}

// --- The stations ---

/** A station this near the area's point has its measured depth on the first card. */
const BESIDE_MILES = 2;

/** "Measured at Red Mountain Pass SNOTEL, 0.5 miles away: 48″ on Sat, Dec 26.", or null with none near. */
export function measuredBesideText(
  stations: readonly MapStation[],
  system: UnitSystem,
): string | null {
  const near = stations.find((s) => s.distanceMiles <= BESIDE_MILES && s.depthInches !== null);
  if (!near) return null;
  const away = distance(near.distanceMiles, system);
  return `Measured at ${nearbyStationName(near)}, ${away} away: ${snowText(near.depthInches!, system)} on ${dayText(near.date)}.`;
}

/** A station card's measurements; a null value is shown as a dash, never 0. */
export function stationFacts(
  station: MapStation,
  system: UnitSystem,
): { name: string; value: string | null }[] {
  const said = (value: Value, text: (n: number, s: UnitSystem) => string) =>
    value === null ? null : text(value, system);
  return [
    { name: "Depth", value: said(station.depthInches, snowText) },
    { name: "New, 24 hours", value: said(station.newSnow24hInches, snowText) },
    { name: "Water content", value: said(station.waterInches, waterText) },
    { name: "Elevation", value: said(station.elevationFeet, elevation) },
    { name: "Date", value: dayText(station.date) },
  ];
}

export const STATIONS_FAILED = "The snow stations didn't load.";

/** What to say about the stations under the map, or null when they are all there. */
export function stationsNote(result: MapStations, system: UnitSystem): string | null {
  if (result.sourceFailed) {
    return result.stations.length === 0
      ? STATIONS_FAILED
      : "One source of snow stations didn't answer, so some may be missing.";
  }
  return result.stations.length === 0
    ? `No snow station is within ${distance(STATION_MILES, system)} of this area.`
    : null;
}

// --- The map ---

/** How far across the first view is, in miles. */
export const MAP_MILES = 25;

/** The pin of the area's own point. */
export const AREA_PIN = "point";
const STATION_PIN = "station:";

/** The station a pressed pin stands for, or null for any other pin. */
export function stationOfPin(pinId: string): string | null {
  return pinId.startsWith(STATION_PIN) ? pinId.slice(STATION_PIN.length) : null;
}

const at = ({ latitude, longitude }: Coordinates): Coordinates => ({ latitude, longitude });

/**
 * The map's pins: the area's point, marked; a square per station with its depth; the user's other saved
 * areas, wherever they are; and an open dot per nearby place that isn't saved.
 */
export function mapPins({
  point,
  name,
  stations,
  places,
  areas,
  chosenStation,
  system,
}: {
  point: Coordinates;
  name: string;
  stations: readonly MapStation[];
  places: readonly NearbyPlace[];
  areas: readonly ApiArea[];
  chosenStation: string | null;
  system: UnitSystem;
}): ZoneMapPin[] {
  const here = savedAt(areas, point);
  return [
    {
      id: AREA_PIN,
      name,
      ...at(point),
      chosen: true,
      about: name,
      does: "show its snow and danger",
    },
    ...stations.map((s): ZoneMapPin => ({
      id: `${STATION_PIN}${s.id}`,
      name: s.name,
      ...at(s),
      mark: "station",
      chosen: s.id === chosenStation,
      snow: s.depthInches === null ? "" : snowText(s.depthInches, system),
      about: `${nearbyStationName(s)}, ${
        s.depthInches === null ? "no depth reading" : `${snowText(s.depthInches, system)} of snow`
      }`,
      does: "show its measurements",
      // The list under the map has a button for each.
      listed: true,
    })),
    ...areas
      .filter((a) => a.id !== here?.id)
      .map((a): ZoneMapPin => ({
        id: `area:${a.id}`,
        name: a.name,
        ...at(a),
        about: `${a.name}, saved`,
        does: "show its snow and danger",
        facts: { name: a.name, elevationFeet: a.elevations?.[0]?.feet ?? null },
      })),
    ...places.flatMap((p, i): ZoneMapPin[] =>
      savedAt(areas, p)
        ? []
        : [
            {
              id: `place:${i}`,
              name: p.name,
              ...at(p),
              mark: "place",
              about: `${p.name}, ${p.kind}`,
              does: "show its snow and danger",
              facts: { name: p.name, elevationFeet: p.elevationFeet },
            },
          ],
    ),
  ];
}

// --- Where else the reported avalanches are listed ---

/**
 * The center's own list of reports, or its site when Medi knows of no list; Avalanche Canada's public
 * reports in Canada; and avalanche.org when the center isn't known.
 */
export function reportsList(
  state: ForecastState,
  avalanche: AvalancheResult | null,
): { text: string; url: string } {
  if (isCanadian(state)) return { text: MIN_NAME, url: MIN_URL };
  const center = avalanche?.ok ? avalanche.forecast.center : null;
  const link = center ? observationsLink(center) : null;
  const url = link ? httpsUrl(link.url) : null;
  if (!url) return { text: "avalanche.org", url: AVALANCHE_ORG_URL };
  return { text: link!.reports ? `${center!.name} field reports` : center!.name, url };
}

// --- "Other maps" ---

const NOAA_MAP_URL = "https://www.nohrsc.noaa.gov/interactive/html/map.html";
const USDA_MAP_URL = "https://nwcc-apps.sc.egov.usda.gov/imap/";
const BC_MAP_URL = "https://aqrt.nrs.gov.bc.ca/Data/Map";

/** NOAA's own map, the area's avalanche center and the map of the stations' own network. */
export function otherMaps(state: ForecastState, avalanche: AvalancheResult | null): SourceLink[] {
  const place = state.status === "ready" ? state.forecast.point : null;
  const center = avalanche?.ok ? avalanche.forecast.center : null;
  const stations =
    place?.countryCode.toLowerCase() === "us"
      ? sourceLink("USDA's snow station map", USDA_MAP_URL)
      : place?.state.trim() === "British Columbia"
        ? sourceLink("British Columbia's snow station map", BC_MAP_URL)
        : null;
  return [
    sourceLink("NOAA's snow map", NOAA_MAP_URL),
    center ? sourceLink(center.name, center.url) : null,
    stations,
  ].filter((link) => link !== null);
}

// Domain for the area page's Maps view (MEDI-811, docs/features/area-maps.md): the API's GET
// /snow/map/point and GET /snow/stations/map answers, which background and marks the address asks for,
// the map's pins and first view, the key and what the cards say. Pure functions only: no React, no fetch,
// no clock. The API's shapes are in docs/features/snow-map.md and snow-stations-map.md.
import { parseCoordinates, type Coordinates } from "../../lib/coordinates";
import type { RateLimited } from "../../lib/rate-limit";
import { length, lengthNumber, unitSuffix, type LengthOptions } from "../../lib/units";
import { savedAt, type ApiArea } from "../areas/areas";
import { viewAcross, type MapView } from "../areas/areas-map";
import type { SnowLayer, ZoneMapPin } from "../areas/map-style";
import type { Value } from "./forecast";
import { dayText, distanceText, inchesText } from "./measured-depth";
import { nearbyStationName, type NearbyPlace, type StationNetwork } from "./nearby";

// --- What the API answers ---

/** NOAA's daily snow analysis at a point. A null value is no data there, never no snow. */
export interface SnowPoint {
  depthInches: Value;
  waterInches: Value;
  /** The times each analysis is for, ISO 8601. */
  depthValidAt: string;
  waterValidAt: string;
}

export type SnowPointResult = { ok: true; snow: SnowPoint } | { ok: false } | RateLimited;

/** A snow station on the map with its newest readings; a value the source didn't send is null. */
export interface MapStation extends Coordinates {
  id: string;
  network: StationNetwork;
  name: string;
  elevationFeet: Value;
  distanceMiles: number;
  depthInches: Value;
  newSnow24hInches: Value;
  waterInches: Value;
  /** The station's day the readings are from, such as "2026-12-28". */
  date: string;
  /** The station's page (https only). */
  url: string;
}

export interface MapStations {
  /** Nearest first. */
  stations: MapStation[];
  /** Whether a source failed, so stations may be missing. */
  sourceFailed: boolean;
  /** The statements the shown stations' data licences ask for. */
  attributions: string[];
}

export type MapStationsResult = ({ ok: true } & MapStations) | { ok: false } | RateLimited;

/** One of the API's snow map tiles. */
export interface SnowTile {
  layer: SnowLayer;
  z: number;
  x: number;
  y: number;
}

export type SnowTileResult = { ok: true; picture: ArrayBuffer } | { ok: false } | RateLimited;

/** Port: the API's three routes for this view. lib/medi-api-client.ts is the adapter. */
export interface SnowMapSource {
  getSnowTile(tile: SnowTile, signal?: AbortSignal): Promise<SnowTileResult>;
  getSnowPoint(coordinates: Coordinates, signal?: AbortSignal): Promise<SnowPointResult>;
  getMapStations(coordinates: Coordinates, signal?: AbortSignal): Promise<MapStationsResult>;
}

/** The zooms the API has tiles for. */
export const TILE_ZOOMS = { min: 4, max: 7 } as const;

/** A tile's address from the browser, or null when it isn't one the API has. */
export function snowTile(params: Record<"layer" | "z" | "x" | "y", string>): SnowTile | null {
  const { layer } = params;
  if (layer !== "depth" && layer !== "water") return null;
  const [z, x, y] = [params.z, params.x, params.y].map((text) =>
    /^\d{1,3}$/.test(text) ? Number(text) : -1,
  ) as [number, number, number];
  if (z < TILE_ZOOMS.min || z > TILE_ZOOMS.max) return null;
  if ([x, y].some((n) => n < 0 || n >= 2 ** z)) return null;
  return { layer, z, x, y };
}

// --- What the reader picked, in the address ---

export const MAP_PARAM = "map";
export const SHOW_PARAM = "show";

export const BACKGROUNDS = [
  { id: "depth", label: "Snow depth" },
  { id: "water", label: "Snow water" },
  { id: "danger", label: "Danger" },
] as const;
export type Background = (typeof BACKGROUNDS)[number]["id"];

/** The Show switches. A later kind of mark adds a line here. */
export const MARKS = [
  { id: "stations", label: "Stations", on: true },
  { id: "places", label: "Places", on: false },
] as const;
export type Mark = (typeof MARKS)[number]["id"];

export interface MapChoices {
  background: Background;
  show: readonly Mark[];
}

/** Between two marks in the address, and the word for none of them. */
const BETWEEN = "-";
const NOTHING = "none";

const shownAtFirst: readonly Mark[] = MARKS.filter((mark) => mark.on).map((mark) => mark.id);

/** The map the address's query asks for. What it doesn't say, or says wrong, is as the view opens. */
export function choicesIn(query: string): MapChoices {
  const params = new URLSearchParams(query);
  const show = params.get(SHOW_PARAM);
  const named = show?.split(BETWEEN) ?? [];
  const marks = MARKS.flatMap((mark) => (named.includes(mark.id) ? [mark.id] : []));
  return {
    background: BACKGROUNDS.find(({ id }) => id === params.get(MAP_PARAM))?.id ?? "depth",
    show: marks.length > 0 || show === NOTHING ? marks : shownAtFirst,
  };
}

/** The address's two parameters for these choices. */
export function choiceParams({ background, show }: MapChoices): Record<string, string> {
  return { [MAP_PARAM]: background, [SHOW_PARAM]: show.join(BETWEEN) || NOTHING };
}

/** The marks shown once one is switched, in the switches' order. */
export function withMark(show: readonly Mark[], mark: Mark, on: boolean): Mark[] {
  return MARKS.map(({ id }) => id).filter((id) => (id === mark ? on : show.includes(id)));
}

// --- Where NOAA has data ---

/** NOAA's grid ends at about 54 degrees; past this nothing is asked, because nothing is there. */
const NORTH_OF_NOAA = 55;
/** From here up, a point with no data is past the grid and not a gap in it. */
const NEAR_THE_TOP = 50;

/** What NOAA says past the top of its grid, known without asking. */
export const beyondNoaa = ({ latitude }: Coordinates) => latitude > NORTH_OF_NOAA;

/** Whether NOAA has neither number at a point. */
export const hasNoSnowData = (snow: SnowPoint) =>
  snow.depthInches === null && snow.waterInches === null;

/** Why the two snow backgrounds are off for an area with no data. */
export const noDataText = ({ latitude }: Coordinates) =>
  latitude >= NEAR_THE_TOP
    ? "NOAA's snow map doesn't reach this far north."
    : "NOAA's snow map has no data for this place.";

export const NEEDS_DETAILED_MAP =
  "Snow depth and Snow water are off, because they are drawn on the detailed map.";
export const SNOW_MAP_LOADING = "Loading NOAA's snow map.";
/** A gap in the colours must not read as bare ground. */
export const SNOW_MAP_FAILED =
  "Part of NOAA's snow map didn't load. Bare map doesn't mean no snow there.";
export const SNOW_POINT_FAILED = "NOAA's snow estimate didn't load. Try again in a few minutes.";
export const STATIONS_FAILED = "The snow stations didn't load. Try again in a few minutes.";
export const STATIONS_MISSING = "One station source didn't answer, so a station may be missing.";
export const NO_STATIONS = "No snow station is within 50 miles of this point.";

// --- The key ---

/** One step of NOAA's colours: from this many inches up, and the value it starts at in the key's unit. */
export interface KeyStep {
  colour: string;
  /** Inches, or null while NOAA's steps for the layer aren't known to Medi. */
  from: number | null;
}

/** NOAA's colours, least snow first (docs/features/snow-map.md). */
const COLOURS = [
  "#abc1bf",
  "#66c1c4",
  "#63a9cb",
  "#5079c8",
  "#3c3fc2",
  "#5720c3",
  "#7d01bb",
  "#b404b1",
  "#a91377",
  "#992b50",
  "#8b4545",
] as const;

/** Where each depth colour starts. NOAA's steps are whole centimetres: 0.39 inches is 1 cm. */
const DEPTH_FROM_CM = [1, 5, 10, 25, 50, 100, 150, 250, 500, 750, 1000] as const;

/**
 * The key's steps. Water has the same colours from other amounts, which NOAA lists only in its map
 * service's legend. They aren't in Medi yet, so its key gives no numbers rather than wrong ones.
 */
export const SNOW_KEY: Record<SnowLayer, readonly KeyStep[]> = {
  depth: COLOURS.map((colour, i) => ({ colour, from: DEPTH_FROM_CM[i]! / 2.54 })),
  water: COLOURS.map((colour) => ({ colour, from: null })),
};

/** The number under each step, and the unit they are in: "0.4", "2", "4" and "″". */
export function keyNumbers(layer: SnowLayer, options: LengthOptions = {}) {
  const from = (step: KeyStep | undefined) =>
    step?.from == null ? null : lengthNumber(step.from, options);
  const steps = SNOW_KEY[layer];
  const unit = unitSuffix(options);
  return steps.map((step, i) => {
    const [low, high] = [from(step), from(steps[i + 1])];
    return {
      colour: step.colour,
      number: low,
      words:
        low === null ? null : high === null ? `${low}${unit} or more` : `${low}–${high}${unit}`,
    };
  });
}

// --- The pins ---

/** How much of the country the map opens on, in miles from side to side. */
export const MILES_ACROSS = 25;

const POINT_PIN = "point";
const STATION_PIN = "station:";

/** The station a pressed pin stands for, or null for the area's own dot. */
export function stationOfPin(pinId: string): string | null {
  return pinId.startsWith(STATION_PIN) ? pinId.slice(STATION_PIN.length) : null;
}

const at = ({ latitude, longitude }: Coordinates): Coordinates => ({ latitude, longitude });

/**
 * The map's pins: the area's own point, marked; the user's other saved areas; and, when they are
 * switched on, a square per station with its depth and an open dot per nearby place that isn't saved.
 */
export function mapPins({
  point,
  name,
  areas,
  stations,
  places,
  chosen,
}: {
  point: Coordinates;
  name: string;
  areas: readonly ApiArea[];
  stations: readonly MapStation[];
  places: readonly NearbyPlace[];
  /** The station whose card is open. */
  chosen: string | null;
}): ZoneMapPin[] {
  const here = savedAt(areas, point);
  return [
    {
      id: POINT_PIN,
      name,
      ...at(point),
      chosen: true,
      about: name,
      does: "show its snow",
    },
    ...stations.map((s): ZoneMapPin => ({
      id: `${STATION_PIN}${s.id}`,
      name: s.name,
      ...at(s),
      mark: "station",
      snow: s.depthInches === null ? "" : inchesText(s.depthInches),
      about: `${nearbyStationName(s)}, ${
        s.depthInches === null ? "no depth reading" : `${inchesText(s.depthInches)} of snow`
      }`,
      does: "show its readings",
      chosen: s.id === chosen,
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
        does: "show its snow",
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
              does: "show its snow",
              facts: { name: p.name, elevationFeet: p.elevationFeet },
            },
          ],
    ),
  ];
}

export const firstView = (point: Coordinates): MapView => viewAcross(point, MILES_ACROSS);

// --- The cards ---

const waterText = (inches: number) => length(inches, { kind: "water", rounding: "tenths" });

/** What NOAA has at a point, a sentence each. Missing data is said, never shown as no snow. */
export function snowLines(snow: SnowPoint): string[] {
  const { depthInches: depth, waterInches: water } = snow;
  if (depth === null && water === null) return ["NOAA has no snow data here."];
  if (depth === 0) return ["NOAA estimates no snow on the ground."];
  return [
    depth === null
      ? "NOAA has no snow depth here."
      : `NOAA estimates ${inchesText(depth) === inchesText(0) ? "a trace" : length(depth)} of snow on the ground.`,
    water === null ? "NOAA has no usable water value here." : `Water in it: ${waterText(water)}.`,
  ];
}

/** How near a station must be for its depth to stand beside NOAA's for the area's own point. */
export const COMPARE_MILES = 2;

/** "Red Mountain Pass SNOTEL, 0.5 miles away, measured 48″ on Sat, Dec 26.", or null with none so near. */
export function measuredNearby(stations: readonly MapStation[]): string | null {
  const near = stations.find((s) => s.distanceMiles <= COMPARE_MILES && s.depthInches !== null);
  if (!near) return null;
  const where = `${nearbyStationName(near)}, ${distanceText(near.distanceMiles)}`;
  return `${where}, measured ${inchesText(near.depthInches!)} on ${dayText(near.date)}.`;
}

const feet = new Intl.NumberFormat("en-US", { maximumFractionDigits: 0 });

/** A station's card: each measurement with its name; a null is a value it didn't send. */
export function stationFacts(station: MapStation): { name: string; value: string | null }[] {
  const { depthInches, newSnow24hInches, waterInches, elevationFeet } = station;
  const inches = (value: Value) => (value === null ? null : inchesText(value));
  return [
    { name: "Depth", value: inches(depthInches) },
    { name: "New snow, 24 hours", value: inches(newSnow24hInches) },
    { name: "Water in it", value: waterInches === null ? null : waterText(waterInches) },
    {
      name: "Elevation",
      value: elevationFeet === null ? null : `${feet.format(elevationFeet)} ft`,
    },
    { name: "Reading from", value: dayText(station.date) },
  ];
}

/** "48″, 0.5 miles away" in the list of stations. */
export const stationLine = (station: MapStation) =>
  [
    station.depthInches === null ? "no depth reading" : inchesText(station.depthInches),
    distanceText(station.distanceMiles),
  ].join(", ");

// --- Other maps ---

const NOAA_MAP = { text: "NOAA's snow map", url: "https://www.nohrsc.noaa.gov/nsa/" };
const USDA_MAP = { text: "USDA's station map", url: "https://nwcc-apps.sc.egov.usda.gov/imap/" };
const BC_MAP = {
  text: "British Columbia's snow station map",
  url: "https://www2.gov.bc.ca/gov/content/environment/air-land-water/water/water-science-data/water-data-tools/snow-survey-data",
};

/** The maps on other sites, at most three: NOAA's, the avalanche center's and the stations' network's. */
export function otherMaps(
  place: { countryCode: string; state: string },
  center: { name: string; url: string } | null,
): { text: string; url: string }[] {
  const country = place.countryCode.toUpperCase();
  const british = /^(british columbia|bc)$/i.test(place.state.trim());
  return [
    NOAA_MAP,
    ...(center ? [{ text: center.name, url: center.url }] : []),
    ...(country === "US" ? [USDA_MAP] : country === "CA" && british ? [BC_MAP] : []),
  ];
}

/** A point from a web route's query, or null for anything that isn't one. */
export function pointInQuery(params: URLSearchParams): Coordinates | null {
  const parsed = parseCoordinates({
    latitude: params.get("latitude") ?? "",
    longitude: params.get("longitude") ?? "",
  });
  return parsed.ok ? parsed.coordinates : null;
}

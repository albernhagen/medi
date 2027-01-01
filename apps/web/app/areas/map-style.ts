// The Areas map's base map style (MEDI-516), as plain data: OpenFreeMap's "liberty" style with
// shaded terrain, the avalanche zones and the saved-area pins added in the right order. No React,
// no map library and no network: the map component fetches the base style, reads the colour
// tokens, and hands both to buildMapStyle. The shapes follow the MapLibre style specification
// (version 8), so the result can be passed to MapLibre as it is.
import type { Coordinates } from "../../lib/coordinates";
import type { SharedPlace } from "./add-place";
import type { DangerLevel, LonLat, MapZone, PinMark, PlaceFacts } from "./areas-map";

/** OpenFreeMap's light vector style: towns, roads, water, borders, peaks and parks. No key. */
export const BASE_STYLE_URL = "https://tiles.openfreemap.org/styles/liberty";

/** Terrain Tiles on AWS: worldwide elevation as PNG, heights packed in the "terrarium" encoding. */
export const TERRAIN_TILE_URL =
  "https://elevation-tiles-prod.s3.amazonaws.com/terrarium/{z}/{x}/{y}.png";

/** The full credit list the terrain tiles ask map makers to link to. */
export const TERRAIN_ATTRIBUTION_URL =
  "https://github.com/tilezen/joerd/blob/master/docs/attribution.md";

/** The terrain credit in the map's corner: a short line that links to the full list. */
export const TERRAIN_ATTRIBUTION = `<a href="${TERRAIN_ATTRIBUTION_URL}">Terrain Tiles</a>: USGS 3DEP, GMTED2010 and SRTM; Canada: Open Government Licence – Canada; ETOPO1: NOAA`;

/** The base map's credit, as OpenFreeMap asks for it, with its links. */
export const BASE_ATTRIBUTION =
  '<a href="https://openfreemap.org" target="_blank">OpenFreeMap</a> <a href="https://www.openmaptiles.org/" target="_blank">© OpenMapTiles</a> Data from <a href="https://www.openstreetmap.org/copyright" target="_blank">OpenStreetMap</a>';

/**
 * The base style's sources, each with Medi's fixed credit in place of the fetched one. The map
 * library writes credits into the page as HTML, so none comes from outside Medi.
 */
export function creditedSources(sources: Record<string, unknown>): Record<string, unknown> {
  return Object.fromEntries(
    Object.entries(sources).map(([id, source]) => [
      id,
      typeof source === "object" && source !== null
        ? { ...source, attribution: BASE_ATTRIBUTION }
        : source,
    ]),
  );
}

/** How strongly a zone's danger colour covers the map: enough to read, light enough for names. */
export const ZONE_FILL_OPACITY = 0.45;

/** The one line under the plain map when the background map can't load. */
export const BASE_MAP_UNAVAILABLE = "The background map couldn't load, so the plain map is shown.";

// The layers and sources Medi adds, by id.
export const TERRAIN_SOURCE = "medi-terrain";
export const ZONES_SOURCE = "medi-zones";
export const PINS_SOURCE = "medi-pins";
export const SNOW_SOURCE = "medi-snow";
export const PICKED_SOURCE = "medi-picked";
export const LAYER = {
  hillshade: "medi-hillshade",
  snow: "medi-snow",
  zoneFill: "medi-zone-fill",
  zoneOutline: "medi-zone-outline",
  pins: "medi-pins",
  stations: "medi-stations",
  pinLabels: "medi-pin-labels",
  picked: "medi-picked",
} as const;

/** The picture a snow station is drawn with: MapLibre's circles can't be square. */
export const STATION_IMAGE = "medi-station";

/** One layer of a MapLibre style; only the fields Medi reads or writes are named. */
export interface StyleLayer {
  id: string;
  type: string;
  source?: string;
  "source-layer"?: string;
  minzoom?: number;
  filter?: unknown;
  layout?: Record<string, unknown>;
  paint?: Record<string, unknown>;
}

/** A MapLibre style (specification version 8). */
export interface MapStyle {
  version: 8;
  sources: Record<string, unknown>;
  layers: StyleLayer[];
  [key: string]: unknown;
}

/** The colours the map draws with, read from design.md's tokens (CSS variables) at run time. */
export interface MapColours {
  danger: Record<DangerLevel, string>;
  /** Zone outlines: quiet text. */
  outline: string;
  /** Saved-area pins and their names: ink. */
  pin: string;
  /** The ring round a pin and the halo round its name: ground. */
  halo: string;
  /** The temporary pin dropped by a click, and the ring round the chosen area's pin: link. */
  picked: string;
}

/** The CSS variable behind each colour, as globals.css names them. */
export const COLOUR_TOKENS = {
  danger: { 1: "--danger-1", 2: "--danger-2", 3: "--danger-3", 4: "--danger-4", 5: "--danger-5" },
  outline: "--map-quiet",
  pin: "--map-ink",
  halo: "--map-ground",
  picked: "--map-link",
} as const;

/**
 * The map's colours from a lookup of CSS variables, such as getComputedStyle's getPropertyValue.
 * The base map is light in both themes, so its own tokens (--map-*) don't change with the theme.
 */
export function readMapColours(token: (name: string) => string): MapColours {
  const read = (name: string) => token(name).trim();
  const d = COLOUR_TOKENS.danger;
  return {
    danger: { 1: read(d[1]), 2: read(d[2]), 3: read(d[3]), 4: read(d[4]), 5: read(d[5]) },
    outline: read(COLOUR_TOKENS.outline),
    pin: read(COLOUR_TOKENS.pin),
    halo: read(COLOUR_TOKENS.halo),
    picked: read(COLOUR_TOKENS.picked),
  };
}

/** A saved area, snow station or other place on the map. Its name is drawn in the browser and never sent anywhere. */
export interface StylePin extends Coordinates {
  id: string;
  name: string;
  /** A saved area when missing. */
  mark?: PinMark;
  /** An area's 7-day snow range, such as "6.0–14.0″", or a station's depth; missing or "" for none. */
  snow?: string;
  /** Whether its table row is marked too: the pin is drawn larger, with a ring. */
  chosen?: boolean;
  /** What pressing it does, such as "mark its row"; missing for a pin that can't be pressed. */
  does?: string;
}

/** Whether a pin is an official place the user hasn't saved (MEDI-847): no name, and no say in the first view. */
export const isOfficial = (pin: StylePin): boolean => pin.mark === "official";

/** A pin as zone-map.tsx shows it: its drawing, its words, and what a press on it does. */
export interface ZoneMapPin extends StylePin {
  /** What the pin is, for its tooltip and a screen reader. */
  about: string;
  /** The Tab key passes the pin by: the page has a button for it too, or there are hundreds of them. */
  listed?: boolean;
  /** The place's facts: pressing the pin opens its card with them, and no lookup is made. */
  facts?: PlaceFacts;
  /** The official place the pin is, with `facts`: its card saves onto this place (MEDI-847). */
  official?: SharedPlace;
}

/** NOAA's snow as map tiles (MEDI-811): an address with {z}, {x} and {y} in it. */
export interface SnowPictures {
  tiles: string;
}

/** The zooms the API has snow pictures for (docs/features/snow-map.md). */
export const SNOW_ZOOMS = { min: 4, max: 7 } as const;

/** A snow picture's side, in pixels. */
const SNOW_TILE_PX = 1024;

/**
 * The farthest out a map with snow on it goes. MapLibre counts zoom in 512 px tiles, so the 1024 px
 * pictures of zoom 4 are the ones it asks for at 5. Any farther out it would draw none, and a map with no
 * snow on it would look like bare ground.
 */
export const SNOW_MAP_MIN_ZOOM = SNOW_ZOOMS.min + 1;

/** How strongly the snow covers the map: the key's colours have to be told apart on it. */
export const SNOW_OPACITY = 0.72;

export const SNOW_ATTRIBUTION =
  '<a href="https://www.nohrsc.noaa.gov/nsa/">Snow analysis: NOAA NOHRSC</a>';

/** The snow's source. Past the last zoom the map enlarges that zoom's pictures and asks for nothing more. */
export function snowSource({ tiles }: SnowPictures) {
  return {
    type: "raster" as const,
    tiles: [tiles],
    tileSize: SNOW_TILE_PX,
    minzoom: SNOW_ZOOMS.min,
    maxzoom: SNOW_ZOOMS.max,
    attribution: SNOW_ATTRIBUTION,
  };
}

/** The snow's layer. Each 1 km square keeps its one colour: nothing is smoothed between two. */
export function snowLayer() {
  return {
    id: LAYER.snow,
    type: "raster" as const,
    source: SNOW_SOURCE,
    paint: {
      "raster-opacity": SNOW_OPACITY,
      "raster-resampling": "nearest" as const,
      "raster-fade-duration": 0,
    },
  };
}

type Ring = LonLat[];

/** A ring GeoJSON accepts: at least 3 corners, closed (its last point repeats its first). */
function closedRing(ring: readonly LonLat[]): Ring | null {
  if (ring.length < 3) return null;
  const [first, last] = [ring[0]!, ring[ring.length - 1]!];
  const closed = first[0] === last[0] && first[1] === last[1] ? [...ring] : [...ring, first];
  return closed.length >= 4 ? closed : null;
}

/**
 * The zones as GeoJSON features. `danger` is the level, or 0 for "No rating", so a style
 * expression can match on it; holes stay holes. A zone with no usable outline is left out.
 */
export function zonesGeoJson(zones: readonly MapZone[]) {
  return {
    type: "FeatureCollection" as const,
    features: zones.flatMap((zone) => {
      const polygons = zone.polygons
        .map((polygon) => {
          const outer = polygon[0] ? closedRing(polygon[0]) : null;
          if (!outer) return null;
          const holes = polygon.slice(1).flatMap((hole) => {
            const ring = closedRing(hole);
            return ring ? [ring] : [];
          });
          return [outer, ...holes];
        })
        .filter((polygon): polygon is Ring[] => polygon !== null);
      if (polygons.length === 0) return [];
      return [
        {
          type: "Feature" as const,
          properties: {
            id: zone.id,
            zone: zone.zone,
            center: zone.center,
            danger: zone.danger ?? 0,
          },
          geometry: { type: "MultiPolygon" as const, coordinates: polygons },
        },
      ];
    }),
  };
}

/** The pins (or the clicked point) as GeoJSON points. */
export function pinsGeoJson(pins: readonly StylePin[]) {
  return {
    type: "FeatureCollection" as const,
    features: pins.map((pin) => ({
      type: "Feature" as const,
      properties: {
        id: pin.id,
        label: pin.snow ? `${pin.name}\n${pin.snow}` : pin.name,
        chosen: pin.chosen === true,
        mark: pin.mark ?? "area",
      },
      geometry: { type: "Point" as const, coordinates: [pin.longitude, pin.latitude] },
    })),
  };
}

/**
 * The fill colour for each zone: its danger colour, or nothing for "No rating" (outline only).
 * Only the five danger tokens are used (design.md, Avalanche danger).
 */
export function dangerFillColour(colours: MapColours): unknown[] {
  return [
    "match",
    ["get", "danger"],
    1,
    colours.danger[1],
    2,
    colours.danger[2],
    3,
    colours.danger[3],
    4,
    colours.danger[4],
    5,
    colours.danger[5],
    "rgba(0, 0, 0, 0)",
  ];
}

/** Where `layer` goes: before the first layer that matches, or on top when none does. */
function insertBefore(
  layers: StyleLayer[],
  added: StyleLayer[],
  before: (layer: StyleLayer) => boolean,
): StyleLayer[] {
  const at = layers.findIndex(before);
  if (at === -1) return [...layers, ...added];
  return [...layers.slice(0, at), ...added, ...layers.slice(at)];
}

const isSymbol = (layer: StyleLayer) => layer.type === "symbol";
const isWater = (layer: StyleLayer) => layer["source-layer"] === "water";

const isMark = (mark: PinMark) => ["==", ["get", "mark"], mark];
/** The marks drawn as a smaller open dot. */
const isOpenDot = ["any", isMark("place"), isMark("official")];

/** The station square's side and its light edge, in pixels, drawn at twice the size for sharp screens. */
const SQUARE = { side: 14, edge: 2, scale: 2 } as const;

/** "#0a0a0a", or "#fff" as the built styles shorten it, as red, green, blue and full opacity. */
export function rgba(hex: string): number[] {
  const full = hex.length === 4 ? hex.replace(/[0-9a-f]/gi, "$&$&") : hex;
  return [1, 3, 5].map((i) => Number.parseInt(full.slice(i, i + 2), 16) || 0).concat(255);
}

/** The station's picture: a square in the pin colour with an edge in the halo colour. */
export function stationSquare({ pin, halo }: Pick<MapColours, "pin" | "halo">) {
  const size = SQUARE.side * SQUARE.scale;
  const edge = SQUARE.edge * SQUARE.scale;
  const [fill, border] = [rgba(pin), rgba(halo)];
  const inside = (n: number) => n >= edge && n < size - edge;
  const data = new Uint8Array(size * size * 4);
  for (let i = 0; i < size * size; i++) {
    data.set(inside(i % size) && inside(Math.floor(i / size)) ? fill : border, i * 4);
  }
  return { image: { width: size, height: size, data }, pixelRatio: SQUARE.scale };
}

/** The font the base style writes names in, so pin names match its town names. */
export function baseFont(base: MapStyle): unknown {
  const named = base.layers.find(
    (layer) => isSymbol(layer) && layer.layout?.["text-font"] !== undefined,
  );
  return named?.layout?.["text-font"] ?? ["Noto Sans Regular"];
}

/**
 * The style the Areas map draws, bottom to top:
 * 1. the base style's land, up to its first water layer;
 * 2. shaded terrain (from the terrain tiles), so it shades the land but never tints lakes;
 * 3. the rest of the base map's shapes: water, parks, roads, borders, buildings;
 * 4. the avalanche zones at 45% with a 1 px outline, under every label so town names stay readable;
 * 5. the base map's labels;
 * 6. the stations, the pins, their names and snow, and the clicked point, above everything.
 * Without a water layer, the terrain goes just under the labels too.
 */
export function buildMapStyle(
  base: MapStyle,
  {
    zones,
    pins,
    colours,
  }: { zones: readonly MapZone[]; pins: readonly StylePin[]; colours: MapColours },
): MapStyle {
  const hillshade: StyleLayer = {
    id: LAYER.hillshade,
    type: "hillshade",
    source: TERRAIN_SOURCE,
    paint: {
      "hillshade-exaggeration": 0.35,
      "hillshade-shadow-color": "rgba(0, 0, 0, 0.45)",
      "hillshade-highlight-color": "rgba(255, 255, 255, 0.25)",
    },
  };
  const zoneLayers: StyleLayer[] = [
    {
      id: LAYER.zoneFill,
      type: "fill",
      source: ZONES_SOURCE,
      paint: { "fill-color": dangerFillColour(colours), "fill-opacity": ZONE_FILL_OPACITY },
    },
    {
      id: LAYER.zoneOutline,
      type: "line",
      source: ZONES_SOURCE,
      paint: { "line-color": colours.outline, "line-width": 1 },
    },
  ];
  const pinLayers: StyleLayer[] = [
    {
      id: LAYER.stations,
      type: "symbol",
      source: PINS_SOURCE,
      filter: isMark("station"),
      layout: { "icon-image": STATION_IMAGE, "icon-allow-overlap": true },
    },
    {
      id: LAYER.pins,
      type: "circle",
      source: PINS_SOURCE,
      filter: ["!", isMark("station")],
      paint: {
        "circle-radius": [
          "case",
          ["get", "chosen"],
          8,
          isMark("place"),
          4,
          isMark("official"),
          3,
          6,
        ],
        "circle-color": ["case", isOpenDot, colours.halo, colours.pin],
        "circle-stroke-color": [
          "case",
          ["get", "chosen"],
          colours.picked,
          isOpenDot,
          colours.pin,
          colours.halo,
        ],
        "circle-stroke-width": ["case", ["get", "chosen"], 4, isMark("official"), 1.5, 2],
      },
    },
    {
      // A label takes the first side of its pin with room, before any town's name. One that would
      // cover another area's label waits until the map is closer; the chosen area's goes first.
      id: LAYER.pinLabels,
      type: "symbol",
      source: PINS_SOURCE,
      filter: ["!", isMark("official")],
      layout: {
        "text-field": ["get", "label"],
        "text-font": baseFont(base),
        "text-size": 13,
        "text-variable-anchor": ["top", "bottom", "left", "right"],
        "text-radial-offset": 1,
        "text-justify": "auto",
        "symbol-sort-key": ["case", ["get", "chosen"], 0, 1],
      },
      paint: { "text-color": colours.pin, "text-halo-color": colours.halo, "text-halo-width": 1.5 },
    },
    {
      id: LAYER.picked,
      type: "circle",
      source: PICKED_SOURCE,
      paint: {
        "circle-radius": 6,
        "circle-color": colours.picked,
        "circle-stroke-color": colours.halo,
        "circle-stroke-width": 2,
      },
    },
  ];

  const withTerrain = base.layers.some(isWater)
    ? insertBefore(base.layers, [hillshade], isWater)
    : insertBefore(base.layers, [hillshade], isSymbol);
  const withZones = insertBefore(withTerrain, zoneLayers, isSymbol);
  return {
    ...base,
    sources: {
      ...creditedSources(base.sources),
      [TERRAIN_SOURCE]: {
        type: "raster-dem",
        tiles: [TERRAIN_TILE_URL],
        encoding: "terrarium",
        tileSize: 256,
        maxzoom: 15,
        attribution: TERRAIN_ATTRIBUTION,
      },
      [ZONES_SOURCE]: { type: "geojson", data: zonesGeoJson(zones) },
      [PINS_SOURCE]: { type: "geojson", data: pinsGeoJson(pins) },
      [PICKED_SOURCE]: { type: "geojson", data: pinsGeoJson([]) },
    },
    layers: [...withZones, ...pinLayers],
  };
}

/** Whether a fetched base style is one MapLibre can draw; anything else falls back. */
export function isMapStyle(value: unknown): value is MapStyle {
  if (typeof value !== "object" || value === null) return false;
  const style = value as Partial<MapStyle>;
  return (
    style.version === 8 &&
    typeof style.sources === "object" &&
    style.sources !== null &&
    Array.isArray(style.layers) &&
    style.layers.every(
      (layer) =>
        typeof layer === "object" &&
        layer !== null &&
        typeof layer.id === "string" &&
        typeof layer.type === "string",
    )
  );
}

/** Whether the browser can draw a WebGL map; without it the plain map shows. */
export function canDrawWebGl(canvas: { getContext(kind: string): unknown } | null): boolean {
  if (!canvas) return false;
  try {
    return Boolean(canvas.getContext("webgl2") ?? canvas.getContext("webgl"));
  } catch {
    return false;
  }
}

/** The first view as a `[[west, south], [east, north]]` box: every saved area, at least 3 degrees across. */
export function initialBounds(
  points: readonly Coordinates[],
): [[number, number], [number, number]] {
  if (points.length === 0)
    return [
      [-137, 32],
      [-87, 58],
    ];
  const lons = points.map((p) => p.longitude);
  const lats = points.map((p) => p.latitude);
  const [west, east, south, north] = [
    Math.min(...lons),
    Math.max(...lons),
    Math.min(...lats),
    Math.max(...lats),
  ];
  const lonPad = Math.max(0, 3 - (east - west)) / 2;
  const latPad = Math.max(0, 1.8 - (north - south)) / 2;
  return [
    [west - lonPad, south - latPad],
    [east + lonPad, north + latPad],
  ];
}

// The Areas page map's rules (MEDI-323), apart from React, Next.js and the network: the ports for
// the API's GET /avalanche/zones and GET /location/forecast-point, which zone holds a point, how a
// point lands on the map, how the map pans and zooms, and the card's sentences.
// The API's shapes are in docs/features/avalanche-zones.md and docs/features/location-lookup.md.
import type { Coordinates } from "../../lib/coordinates";
import { tooManyRequestsText, type RateLimited } from "../../lib/rate-limit";
import { daysSince, isOver } from "../../lib/kept-pages";
import { DANGER_WORDS } from "./glance";

/** A danger level on the North American Public Avalanche Danger Scale. */
export type DangerLevel = 1 | 2 | 3 | 4 | 5;

/** A `[longitude, latitude]` point, as GeoJSON has it. */
export type LonLat = readonly [number, number];

/** One avalanche forecast zone: its outline (polygons of rings, holes after the outer ring). */
export interface MapZone {
  id: string;
  zone: string;
  center: string;
  /** Today's rating, or null when the center gave none (off-season, expired). */
  danger: DangerLevel | null;
  /** When the rating ends, ISO 8601; null or missing when the source gave no usable time. */
  validUntil?: string | null;
  polygons: LonLat[][][];
}

/** A source the zones came from, to credit under the map. */
export interface ZoneSourceCredit {
  name: string;
  url: string;
  status: "ok" | "stale" | "failed";
}

export type ZonesResult =
  { ok: true; zones: MapZone[]; sources: ZoneSourceCredit[] } | { ok: false } | RateLimited;

/** Port: the API's GET /avalanche/zones. */
export interface AvalancheZonesSource {
  getAvalancheZones(): Promise<ZonesResult>;
}

/** What GET /location/forecast-point says about a point: its place name and elevation. */
export interface PlaceFacts {
  /** May be "" when OpenStreetMap had no name. */
  name: string;
  elevationFeet: number | null;
}

export type PlaceLookupResult =
  | { ok: true; place: PlaceFacts }
  | { ok: false; failure: "not_covered" | "unavailable" }
  | RateLimited;

/** Port: the API's GET /location/forecast-point. */
export interface PlaceLookupSource {
  lookupPlace(point: Coordinates): Promise<PlaceLookupResult>;
}

/** "3 Considerable": the level always comes with its word (design.md, Avalanche danger). */
export function dangerLabel(level: DangerLevel): string {
  return `${level} ${DANGER_WORDS[level - 1]}`;
}

export const DANGER_LEVELS: readonly DangerLevel[] = [1, 2, 3, 4, 5];

/** The map section's id, so a row's "Show on map" can bring it into view on a phone. */
export const MAP_ID = "areas-map";

export const ZONES_UNAVAILABLE =
  "Avalanche danger isn't available right now, so the zones aren't shaded. Reload the page in a few minutes.";

/**
 * The zones as they stand at `now`, for a page kept from earlier, loaded at `loadedAt` (MEDI-651): one
 * whose rating is over has none, and on a later day none has, since each was for that day. A zone has no
 * time zone, so the day is the device's. A null time is a page from the network, which the API has checked.
 */
export function zonesAt(
  zones: ZonesResult,
  now: number | null,
  loadedAt: number | null,
): ZonesResult {
  if (now === null || loadedAt === null || !zones.ok) return zones;
  const laterDay = daysSince(loadedAt, now) !== 0;
  return {
    ...zones,
    zones: zones.zones.map((zone) =>
      laterDay || isOver(zone.validUntil, now) ? { ...zone, danger: null } : zone,
    ),
  };
}

/** Whether the zones were sent with ratings and `shown`, the same ones as they stand now, has none left. */
export function ratingsAreOver(sent: ZonesResult, shown: ZonesResult): boolean {
  const hasRating = (zones: ZonesResult) => zones.ok && zones.zones.some((z) => z.danger !== null);
  return hasRating(sent) && !hasRating(shown);
}

/** Whether `point` is inside a ring, by counting crossings (the ray-casting test). */
function inRing(ring: readonly LonLat[], { latitude: y, longitude: x }: Coordinates): boolean {
  let inside = false;
  for (let i = 0, j = ring.length - 1; i < ring.length; j = i++) {
    const [xi, yi] = ring[i]!;
    const [xj, yj] = ring[j]!;
    if (yi > y !== yj > y && x < ((xj - xi) * (y - yi)) / (yj - yi) + xi) inside = !inside;
  }
  return inside;
}

/** The zone that holds `point`, or undefined. A point in a polygon's hole is outside it. */
export function zoneAt(zones: readonly MapZone[], point: Coordinates): MapZone | undefined {
  return zones.find((zone) =>
    zone.polygons.some(
      (polygon) =>
        polygon.length > 0 &&
        inRing(polygon[0]!, point) &&
        !polygon.slice(1).some((hole) => inRing(hole, point)),
    ),
  );
}

// The map is Web Mercator on a square world WORLD units wide; the drawing's viewBox picks the part
// in view, so panning and zooming never redraw an outline.
export const WORLD = 1000;
const MAX_LATITUDE = 85;
/** The closest zoom: about a quarter of a degree of longitude across. */
export const MIN_WIDTH = (WORLD / 360) * 0.25;
/** The farthest zoom: about 100 degrees of longitude across, most of North America. */
export const MAX_WIDTH = (WORLD / 360) * 100;

/** A point on the map, in world units. */
export type MapPoint = { x: number; y: number };

export function project({ latitude, longitude }: Coordinates): MapPoint {
  const lat = Math.max(-MAX_LATITUDE, Math.min(MAX_LATITUDE, latitude));
  const phi = (lat * Math.PI) / 180;
  return {
    x: ((longitude + 180) / 360) * WORLD,
    y: ((1 - Math.log(Math.tan(Math.PI / 4 + phi / 2)) / Math.PI) / 2) * WORLD,
  };
}

/** The point under a place on the map, rounded to 5 decimals (about a metre). */
export function unproject({ x, y }: MapPoint): Coordinates {
  const longitude = (x / WORLD) * 360 - 180;
  const latitude = (Math.atan(Math.sinh(Math.PI * (1 - (2 * y) / WORLD))) * 180) / Math.PI;
  const round = (n: number) => Math.round(n * 1e5) / 1e5;
  return { latitude: round(latitude), longitude: round(longitude) };
}

/**
 * What is in view: the centre, and the side of the square that always shows whole, in world units.
 * The frame isn't square on every screen; its longer side shows more of the map around the square.
 */
export interface MapView {
  x: number;
  y: number;
  width: number;
}

export function viewBox(view: MapView): string {
  const n = (v: number) => Number(v.toFixed(3));
  const half = view.width / 2;
  return `${n(view.x - half)} ${n(view.y - half)} ${n(view.width)} ${n(view.width)}`;
}

/** A frame's size on the screen, in pixels. */
export interface FrameSize {
  width: number;
  height: number;
}

/** World units per screen pixel: the view's square fills the frame's shorter side. */
export function unitsPerPixel(view: MapView, frame: FrameSize): number {
  return view.width / (Math.min(frame.width, frame.height) || 1);
}

/** The map point under a place on the screen, from the frame's box and the pointer's position. */
export function pointAt(
  view: MapView,
  frame: FrameSize & { left: number; top: number },
  pointer: { x: number; y: number },
): MapPoint {
  const scale = unitsPerPixel(view, frame);
  return {
    x: view.x + (pointer.x - frame.left - frame.width / 2) * scale,
    y: view.y + (pointer.y - frame.top - frame.height / 2) * scale,
  };
}

const clampWidth = (width: number) => Math.max(MIN_WIDTH, Math.min(MAX_WIDTH, width));

/** With no saved areas: the western US and Canada, where most forecast zones are. */
const DEFAULT_VIEW: MapView = {
  ...project({ latitude: 46, longitude: -112 }),
  width: (WORLD / 360) * 50,
};

/** The first view: every saved area with room around it, or the West when there are none. */
export function initialView(points: readonly Coordinates[]): MapView {
  if (points.length === 0) return DEFAULT_VIEW;
  const projected = points.map(project);
  const xs = projected.map((p) => p.x);
  const ys = projected.map((p) => p.y);
  const [minX, maxX, minY, maxY] = [
    Math.min(...xs),
    Math.max(...xs),
    Math.min(...ys),
    Math.max(...ys),
  ];
  // At least 3 degrees across, so a single area shows its neighbouring zones.
  const width = Math.max((maxX - minX) * 1.4, (maxY - minY) * 1.4, (WORLD / 360) * 3);
  return { x: (minX + maxX) / 2, y: (minY + maxY) / 2, width: clampWidth(width) };
}

/** The narrowest a view round one point opens, in degrees of longitude: about 16 miles at 38° north. */
const AROUND_DEGREES = 0.3;

/** The first view round one point (MEDI-306): the point in the middle, and every other in view. */
export function viewAround(point: Coordinates, others: readonly Coordinates[]): MapView {
  const centre = project(point);
  const reach = others
    .map(project)
    .map((p) => Math.max(...[p.x - centre.x, p.y - centre.y].map(Math.abs)));
  // Room past the farthest one for its label.
  const width = Math.max(...reach.map((r) => r * 2 * 1.3), (WORLD / 360) * AROUND_DEGREES);
  return { ...centre, width: clampWidth(width) };
}

/** A view's square as a `[[west, south], [east, north]]` box, for the base map. */
export function viewBounds(view: MapView): [LonLat, LonLat] {
  const half = view.width / 2;
  const southWest = unproject({ x: view.x - half, y: view.y + half });
  const northEast = unproject({ x: view.x + half, y: view.y - half });
  return [
    [southWest.longitude, southWest.latitude],
    [northEast.longitude, northEast.latitude],
  ];
}

/** Zooms by `factor` (2 is in, 0.5 is out) about the centre. */
export function zoom(view: MapView, factor: number): MapView {
  return { ...view, width: clampWidth(view.width / factor) };
}

const clampToWorld = (v: number) => Math.max(0, Math.min(WORLD, v));

/**
 * Moves the view by a distance in world units. The centre stays on the world, so the map can't be
 * dragged off past longitude ±180 or latitude ±85.
 */
export function pan(view: MapView, dx: number, dy: number): MapView {
  return { ...view, x: clampToWorld(view.x + dx), y: clampToWorld(view.y + dy) };
}

/** Whether a map point is on the world: a click outside it has no place to look up. */
export function onWorld({ x, y }: MapPoint): boolean {
  return x >= 0 && x <= WORLD && y >= 0 && y <= WORLD;
}

/**
 * A press that moves farther than this many screen pixels before it ends is a pan, not a click:
 * it never drops a pin or asks for a lookup.
 */
export const CLICK_SLOP_PX = 6;

export function isClick(from: { x: number; y: number }, to: { x: number; y: number }): boolean {
  return Math.hypot(to.x - from.x, to.y - from.y) <= CLICK_SLOP_PX;
}

/**
 * How far from a pin's middle a finger may land and still press it, in screen pixels: a 44 px target
 * (design.md, Accessibility), though the pin is drawn smaller. A mouse has to be on the pin.
 */
export const TOUCH_REACH_PX = 22;

/** The pin a finger at `at` presses: the nearest one in reach, or undefined. All in screen pixels. */
export function touchedPin<Pin extends MapPoint>(
  pins: readonly Pin[],
  at: MapPoint,
): Pin | undefined {
  return pins
    .map((pin) => ({ pin, away: Math.hypot(pin.x - at.x, pin.y - at.y) }))
    .filter(({ away }) => away <= TOUCH_REACH_PX)
    .sort((a, b) => a.away - b.away)[0]?.pin;
}

/** A pin's label on the plain map, in screen pixels: its lines are centred under or over the pin. */
export const LABEL = { size: 13, line: 16, gap: 10, maxChars: 24 } as const;
/** A little over the average width of a character at LABEL.size. */
const LABEL_CHAR = 7;

/** A pin's label, name then snow range; a long name is cut so it can't cross a phone's map. */
export function labelLines(name: string, snow: string): string[] {
  const short =
    name.length > LABEL.maxChars ? `${name.slice(0, LABEL.maxChars - 1).trim()}…` : name;
  return snow ? [short, snow] : [short];
}

/**
 * Where each pin's label goes: how far its top is from the pin, in pixels, by pin id. A label sits
 * under its pin, or over it when it would cover another pin or a label already placed. One with
 * room on neither side is left out (design.md: show fewer labels, never smaller ones), unless its
 * pin is the `chosen` one. `x` and `y` are the pin's place on the screen; pins earlier in the list
 * go first.
 */
export function placeLabels(
  pins: readonly { id: string; x: number; y: number; lines: readonly string[]; chosen?: boolean }[],
): Map<string, number> {
  type Box = { left: number; right: number; top: number; bottom: number };
  const taken: Box[] = pins.map(({ x, y }) => {
    const r = LABEL.gap / 2;
    return { left: x - r, right: x + r, top: y - r, bottom: y + r };
  });
  const placed = new Map<string, number>();
  for (const { id, x, y, lines, chosen } of pins) {
    const half = (Math.max(...lines.map((line) => line.length)) * LABEL_CHAR) / 2;
    const height = lines.length * LABEL.line;
    const boxes = [LABEL.gap, -LABEL.gap - height].map((top) => ({
      left: x - half,
      right: x + half,
      top: y + top,
      bottom: y + top + height,
    }));
    const free = boxes.find((box) =>
      taken.every(
        (t) =>
          box.left >= t.right || box.right <= t.left || box.top >= t.bottom || box.bottom <= t.top,
      ),
    );
    const box = free ?? (chosen ? boxes[0] : undefined);
    if (!box) continue;
    taken.push(box);
    placed.set(id, box.top - y);
  }
  return placed;
}

/** An SVG path for a zone's outline in world units; holes stay holes with `fill-rule: evenodd`. */
export function zonePath(zone: MapZone): string {
  const n = (v: number) => Number(v.toFixed(2));
  return zone.polygons
    .flatMap((polygon) =>
      polygon
        .filter((ring) => ring.length >= 3)
        .map(
          (ring) =>
            "M" +
            ring
              .map(([longitude, latitude]) => {
                const p = project({ latitude, longitude });
                return `${n(p.x)} ${n(p.y)}`;
              })
              .join("L") +
            "Z",
        ),
    )
    .join("");
}

/** What the card says about the avalanche zone at the clicked point. */
export function zoneLine(
  zones: ZonesResult,
  point: Coordinates,
): { zone: string | null; danger: DangerLevel | null; note: string | null } {
  if (!zones.ok) return { zone: null, danger: null, note: "Avalanche danger isn't available." };
  const zone = zoneAt(zones.zones, point);
  if (!zone) return { zone: null, danger: null, note: "Not in an avalanche forecast zone." };
  return {
    zone: `${zone.zone}, ${zone.center}`,
    danger: zone.danger,
    note: zone.danger === null ? "No rating" : null,
  };
}

/** The card's sentence when the place lookup failed. */
export function lookupFailureText(result: Exclude<PlaceLookupResult, { ok: true }>): string {
  if (result.failure === "not_covered") return "Medi covers the US and Canada only.";
  if (result.failure === "rate_limited") return tooManyRequestsText(result.retryAfterSeconds);
  return "Medi couldn't look up this place. Try again in a few minutes.";
}

const feet = new Intl.NumberFormat("en-US", { maximumFractionDigits: 0 });

/** "10,318 ft", or null without an elevation. */
export function elevationText(place: PlaceFacts): string | null {
  return place.elevationFeet === null ? null : `${feet.format(place.elevationFeet)} ft`;
}

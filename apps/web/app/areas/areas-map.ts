// The Areas page map's rules (MEDI-323), apart from React, Next.js and the network: the ports for
// the API's GET /avalanche/zones and GET /location/forecast-point, which zone holds a point, how a
// point lands on the map, how the map pans and zooms, and the card's sentences.
// The API's shapes are in docs/features/avalanche-zones.md and docs/features/location-lookup.md.
import type { Coordinates } from "../../lib/coordinates";
import { tooManyRequestsText, type RateLimited } from "../../lib/rate-limit";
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

export const ZONES_UNAVAILABLE =
  "Avalanche danger isn't available right now, so the zones aren't shaded. Reload the page in a few minutes.";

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
/** Height over width of the map's frame. */
export const ASPECT = 0.6;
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

/** What is in view: the centre and the width, in world units. The height is width * ASPECT. */
export interface MapView {
  x: number;
  y: number;
  width: number;
}

export function viewBox(view: MapView): string {
  const height = view.width * ASPECT;
  const n = (v: number) => Number(v.toFixed(3));
  return `${n(view.x - view.width / 2)} ${n(view.y - height / 2)} ${n(view.width)} ${n(height)}`;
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
  const width = Math.max((maxX - minX) * 1.4, ((maxY - minY) * 1.4) / ASPECT, (WORLD / 360) * 3);
  return { x: (minX + maxX) / 2, y: (minY + maxY) / 2, width: clampWidth(width) };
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

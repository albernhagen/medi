// Domain: place search for the header search box and the /search results page (MEDI-310). The
// types, the port the web server calls the API through, the checks on an untrusted answer, the
// links a result opens and the plain messages. No framework, network or environment access here.
import type { Coordinates } from "../../lib/coordinates";

/** What the API calls each kind of place (docs/features/place-search.md). */
export const PLACE_KINDS = [
  "peak",
  "pass",
  "town",
  "ski area",
  "trailhead",
  "lake",
  "other",
] as const;

export type PlaceKind = (typeof PLACE_KINDS)[number];

export interface Place {
  name: string;
  kind: PlaceKind;
  /**
   * County or district (an official place: its mountain region), state or province, and country;
   * empty for a typed point.
   */
  region: string;
  latitude: number;
  longitude: number;
  /** On Medi's own checked list. Its ID isn't kept: the forecast link needs only its point. */
  official: boolean;
}

/** The places found, the official ones first, each kind best first. */
export interface PlacesFound {
  ok: true;
  places: Place[];
  /** The wider map couldn't be searched, so the places are the official ones only. */
  mapUnavailable?: true;
}

/** A search answer: the places (maybe none), or why there are none. */
export type PlaceSearchResult =
  PlacesFound | { ok: false; failure: "unavailable" | "rate_limited" };

/** The port: the web server's way to ask the API's GET /places/search. */
export interface PlaceSearchSource {
  searchPlaces(query: string): Promise<PlaceSearchResult>;
}

/** The API's own limits on `q`, after spaces are collapsed. */
export const MIN_QUERY_CHARS = 2;
export const MAX_QUERY_CHARS = 80;
/** The most places the box and the results page show; the API sends no more. */
export const MAX_PLACES = 8;
/** How long the box waits after the last key before it searches. */
export const SEARCH_DELAY_MS = 300;

const MAX_TEXT_CHARS = 200;

/** The typed text with spaces collapsed, cut to the API's 80 characters; "" for anything else. */
export function searchQuery(value: unknown): string {
  const text = Array.isArray(value) ? value[0] : value;
  if (typeof text !== "string") return "";
  return text.replace(/\s+/g, " ").trim().slice(0, MAX_QUERY_CHARS);
}

/** Whether the text is long enough to search. */
export function searchable(query: string): boolean {
  return query.length >= MIN_QUERY_CHARS;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function placeOf(value: unknown): Place | undefined {
  if (!isRecord(value)) return undefined;
  const { name, kind, region, latitude, longitude, official } = value;
  if (typeof name !== "string" || name.trim() === "" || name.length > MAX_TEXT_CHARS) {
    return undefined;
  }
  if (typeof region !== "string" || region.length > MAX_TEXT_CHARS) return undefined;
  if (typeof latitude !== "number" || !Number.isFinite(latitude) || Math.abs(latitude) > 90) {
    return undefined;
  }
  if (typeof longitude !== "number" || !Number.isFinite(longitude) || Math.abs(longitude) > 180) {
    return undefined;
  }
  // A kind Medi doesn't know yet is still a place.
  const known = PLACE_KINDS.find((k) => k === kind) ?? "other";
  return {
    name: name.trim(),
    kind: known,
    region: region.trim(),
    latitude,
    longitude,
    official: official === true,
  };
}

/**
 * The places in an untrusted `{"places": [...], "mapUnavailable": false}` body, at most MAX_PLACES,
 * or undefined when the body is not that shape or any place is malformed.
 */
export function toPlacesFound(body: unknown): PlacesFound | undefined {
  if (!isRecord(body) || !Array.isArray(body.places)) return undefined;
  const places: Place[] = [];
  for (const item of body.places.slice(0, MAX_PLACES)) {
    const place = placeOf(item);
    if (!place) return undefined;
    places.push(place);
  }
  // The API's order already. The arrow keys follow this list, so it must match the groups shown.
  places.sort((a, b) => Number(b.official) - Number(a.official));
  return { ok: true, places, ...(body.mapUnavailable === true ? { mapUnavailable: true } : {}) };
}

export const OFFICIAL_HEADING = "Medi places";
export const MAP_HEADING = "Other map results";

/** The sentence under "Other map results" when only Medi's own places could be searched. */
export const MAP_UNAVAILABLE_MESSAGE =
  "Search of the wider map isn't working right now. Try again in a few minutes.";

export interface PlaceGroup {
  /** None when there are only map results: there is nothing to tell them apart from. */
  heading: string | null;
  places: Place[];
  /** Where the group starts in the whole list. */
  start: number;
}

/** The places as the box and the results page show them: Medi's own, then the map's. */
export function placeGroups(places: readonly Place[]): PlaceGroup[] {
  const official = places.filter((place) => place.official);
  const others = places.filter((place) => !place.official);
  return [
    { heading: OFFICIAL_HEADING, places: official, start: 0 },
    { heading: official.length > 0 ? MAP_HEADING : null, places: others, start: official.length },
  ].filter((group) => group.places.length > 0);
}

/** The forecast for a point; `name` carries the place's name for the save offer to use. */
export function pointHref(point: Coordinates, name?: string): string {
  const query = new URLSearchParams({
    latitude: String(point.latitude),
    longitude: String(point.longitude),
  });
  if (name) query.set("name", name);
  return `/forecast?${query}`;
}

/** The forecast a result opens. */
export function placeHref(place: Place): string {
  return pointHref(place, place.name);
}

/** The results page for a query, which works without JavaScript. */
export function resultsHref(query: string): string {
  return `/search?${new URLSearchParams({ q: query })}`;
}

/**
 * The kind and region on one line, such as "pass, San Juan County, Colorado, United States". An
 * official "other" is a touring or sledding zone, which Medi's list calls a riding area.
 */
export function placeDetail(place: Place): string {
  const kind = place.official && place.kind === "other" ? "riding area" : place.kind;
  return place.region ? `${kind}, ${place.region}` : kind;
}

/** The plain sentence for a search that found nothing, failed or hit the rate limit. */
export function searchMessage(
  query: string,
  result: PlaceSearchResult,
): { text: string; alert: boolean } | null {
  if (result.ok) {
    if (result.places.length > 0) return null;
    return {
      text: `No places match "${query}". Check the spelling, or try a nearby town or peak.`,
      alert: false,
    };
  }
  if (result.failure === "rate_limited") {
    return {
      text: "You've searched a lot in the last minute. Wait a minute, then try again.",
      alert: true,
    };
  }
  return {
    text: "Place search isn't working right now. Try again in a few minutes, or paste a latitude and longitude, such as 39.11, -107.65.",
    alert: true,
  };
}

/** The sentence for a query too short to search. */
export const SHORT_QUERY_MESSAGE = `Type at least ${MIN_QUERY_CHARS} letters of a peak, pass, town or ski area.`;

// The official places a user with no areas picks their first one from (MEDI-845), and the Areas map's
// open dots (MEDI-847): the port for the API's GET /places/official, the groups of the list, the filter,
// which places aren't saved yet and the words. Pure rules: no React,
// no Next.js, no fetch. The API's shape is in docs/features/official-places.md.
import type { Coordinates } from "../../lib/coordinates";
import { tooManyRequestsText, type RateLimited } from "../../lib/rate-limit";
import { UNIT_SYSTEM, type UnitSystem } from "../../lib/units";
import type { PlaceKind } from "../search/places";
import type { AreasResult } from "./areas";
import { feetText } from "./elevations";

/** One well-known place from Medi's checked list, such as Red Mountain Pass. */
export interface OfficialPlace extends Coordinates {
  /** Never changes. */
  id: string;
  name: string;
  /** The other names people search by. */
  alsoCalled: string[];
  kind: PlaceKind;
  elevationFeet: number;
  /** The mountain range it is in, such as "San Juans". */
  region: string;
  /** The state or province in full. */
  state: string;
}

/** Every official place (never none), or why they couldn't be read. */
export type OfficialPlacesResult =
  { ok: true; places: OfficialPlace[] } | { ok: false } | RateLimited;

/** Port: the API's GET /places/official. lib/medi-api-client.ts is the adapter. */
export interface OfficialPlacesSource {
  getOfficialPlaces(): Promise<OfficialPlacesResult>;
}

/** The address of the search and map for a place that isn't on the list. */
export const CUSTOM_PLACE_PATH = "/areas?place=custom";

/** Whether the address's `place` asks for that screen. */
export const wantsCustomPlace = (place: string | string[] | undefined) => place === "custom";

/** A state or province, with its places by mountain range. */
export interface StateGroup {
  state: string;
  count: number;
  regions: { region: string; places: OfficialPlace[] }[];
}

const byName = (a: string, b: string) => a.localeCompare(b, "en", { sensitivity: "base" });

function groupBy(places: readonly OfficialPlace[], key: "state" | "region") {
  const groups = new Map<string, OfficialPlace[]>();
  for (const place of places) {
    const group = groups.get(place[key]);
    if (group) group.push(place);
    else groups.set(place[key], [place]);
  }
  return [...groups].sort(([a], [b]) => byName(a, b));
}

/** The places by state or province, then by range, then by name, each A to Z. */
export function groupPlaces(places: readonly OfficialPlace[]): StateGroup[] {
  return groupBy(places, "state").map(([state, inState]) => ({
    state,
    count: inState.length,
    regions: groupBy(inState, "region").map(([region, inRegion]) => ({
      // Some ranges start with a small letter, as in "northern Front Range".
      region: region.charAt(0).toUpperCase() + region.slice(1),
      places: inRegion.sort((a, b) => byName(a.name, b.name)),
    })),
  }));
}

/** A name as the filter compares it: small letters, no accents or punctuation, single spaces. */
const plainName = (text: string) =>
  text
    .normalize("NFD")
    .replace(/[̀-ͯ'’.]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, " ")
    .trim();

/** Whether the typed text filters at all: spaces and punctuation alone don't. */
export const filters = (typed: string) => plainName(typed) !== "";

/** The places with one name, official or other, that holds every typed word. */
export function matchingPlaces(places: readonly OfficialPlace[], typed: string): OfficialPlace[] {
  const words = plainName(typed).split(" ");
  return places.filter((place) =>
    [place.name, ...place.alsoCalled].map(plainName).some((name) => {
      return words.every((word) => name.includes(word));
    }),
  );
}

/**
 * The official places none of the user's areas is on (MEDI-847). None when either list couldn't be read:
 * without the areas, a saved place would be offered as new.
 */
export function unsavedPlaces(list: OfficialPlacesResult, saved: AreasResult): OfficialPlace[] {
  if (!list.ok || !saved.ok) return [];
  const taken = new Set(saved.areas.map(({ placeId }) => placeId));
  return list.places.filter(({ id }) => !taken.has(id));
}

/** "Pass, 11,018 ft". A touring or sledding zone has the kind "other", which says nothing. */
export function officialAbout(
  { kind, elevationFeet }: Pick<OfficialPlace, "kind" | "elevationFeet">,
  units: UnitSystem = UNIT_SYSTEM,
): string {
  const word = kind === "other" ? "riding area" : kind;
  return `${word.charAt(0).toUpperCase()}${word.slice(1)}, ${feetText(elevationFeet, units)}`;
}

/** What the filter found, for the line under it. */
export function matchText(count: number, typed: string): string {
  if (count === 0) {
    return `No place on the list matches "${typed.trim()}". Check the spelling, or search the whole map below.`;
  }
  return count === 1 ? "1 place matches." : `${count} places match.`;
}

/** The one sentence over the search box when the list couldn't be read. */
export function listUnavailableText(result: Exclude<OfficialPlacesResult, { ok: true }>): string {
  return "failure" in result
    ? tooManyRequestsText(result.retryAfterSeconds)
    : "Medi's list of places didn't load, so search for yours here or reload the page in a few minutes.";
}

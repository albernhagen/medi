// Adding a place on one screen (MEDI-349, MEDI-664): whether it is an official place or the user's own,
// the elevations to offer, the save, then the official places nearby to add as extras (MEDI-665,
// MEDI-846). A shared place is an official place, never one a user made (MEDI-842). Pure rules, the
// port for the shared places and the saves themselves: no React, no Next.js, no fetch. The API's shapes
// are in docs/features/place-registry.md, official-places.md and area-elevations.md.
import type { Coordinates } from "../../lib/coordinates";
import type { RateLimited } from "../../lib/rate-limit";
import { distance, UNIT_SYSTEM, type UnitSystem } from "../../lib/units";
import type { PlaceKind } from "../search/places";
import {
  AREA_ID,
  CREATE_MESSAGES,
  NAME_MESSAGE,
  areaForecastPath,
  checkName,
  placeAreaName,
  savedAt,
  shortPlaceName,
  type ApiArea,
  type AreasSource,
} from "./areas";
import {
  checkElevations,
  feetText,
  readRows,
  SUGGESTED_CLIMB_FEET,
  suggestedFeet,
  type ElevationRow,
} from "./elevations";
import { officialAbout } from "./official-places";

/** An official place, such as Wolf Creek Pass, that a new area can be on (MEDI-842). */
export interface SharedPlace extends Coordinates {
  id: string;
  name: string;
  kind: PlaceKind;
  elevationFeet: number;
  distanceMiles: number;
}

/** The official places near a point, nearest first, or why they couldn't be read. */
export type SharedPlacesResult = { ok: true; places: SharedPlace[] } | { ok: false } | RateLimited;

/** Port: the official places near a point. lib/medi-api-client.ts is the adapter. */
export interface SharedPlacesSource {
  /** Within 1 mile, at most 5: the API's GET /places/nearby. */
  getSharedPlaces(coordinates: Coordinates): Promise<SharedPlacesResult>;
  /** Within `miles`: the API's GET /places/official with a point. */
  getOfficialPlacesNear(coordinates: Coordinates, miles: number): Promise<SharedPlacesResult>;
}

/** The most official places offered once an area is saved, and how far from it they can be. */
export const MAX_NEARBY = 8;
export const NEARBY_MILES = 25;

const sameName = (a: string, b: string) => a.trim().toLowerCase() === b.trim().toLowerCase();

/**
 * Whether the Save screen asks which place is meant, and the official place it starts on, or null for
 * the user's own point. `places` are the official ones within 1 mile, nearest first.
 *
 * - At an official place's own point it is that place, and there is nothing to ask.
 * - Near official places the user chooses between them and their own point. It starts on the nearest,
 *   or for a place the user picked by name on the one of that name: one of another name isn't taken
 *   for it (MEDI-488).
 * - Anywhere else it is a place of the user's own.
 */
export function placeToSave(
  places: readonly SharedPlace[],
  point: Coordinates,
  pickedName: string | null,
): { place: SharedPlace | null; ask: boolean } {
  const here = savedAt(places, point);
  if (here) return { place: here, ask: false };
  const start =
    pickedName === null ? places[0] : places.find((place) => sameName(place.name, pickedName));
  return { place: start ?? null, ask: places.length > 0 };
}

function milesText(miles: number, units: UnitSystem): string {
  if (units === "metric") {
    const km = distance(miles, units);
    return km === "0 km" ? "less than 0.1 km" : km;
  }
  return miles < 0.1 ? "less than 0.1 mi" : `${Math.round(miles * 10) / 10} mi`;
}

/** The line under the name when there is nothing to choose. */
export const OFFICIAL_LINE = "Official Medi place";
export const CUSTOM_LINE = "Your own custom place.";

/** The line under the name field for a save on an official place. */
export const OFFICIAL_NAME_NOTE = "Only you see this name.";
/** For a custom place: the owner's Admin page can list it once another user saves it too (MEDI-848). */
export const customNameNote = (units: UnitSystem): string =>
  `Other users don't see this name. If someone else saves a spot within ${units === "metric" ? distance(1, units) : "a mile"} of yours, Medi's owner may see the name and a rough location.`;

/**
 * The "Forecast for" choices in words: the official places, then the pin, whose id is null. The pin's
 * elevation is left out until it is known.
 */
export function forecastForChoices(
  places: readonly SharedPlace[],
  pinFeet: number | null,
  units: UnitSystem = UNIT_SYSTEM,
) {
  return [
    ...places.map((place) => ({
      id: place.id,
      title: `${shortPlaceName(place.name)}, ${feetText(place.elevationFeet, units)}`,
      note: `Official Medi place, ${milesText(place.distanceMiles, units)} from your pin.`,
    })),
    {
      id: null,
      title: pinFeet === null ? "Your pin" : `Your pin, ${feetText(pinFeet, units)}`,
      note: "Custom place.",
    },
  ];
}

/** "Peak, 12,493 ft, 0.9 mi away". */
export function placeAbout(place: SharedPlace, units: UnitSystem = UNIT_SYSTEM): string {
  return `${officialAbout(place, units)}, ${milesText(place.distanceMiles, units)} away`;
}

/**
 * The elevations the screen offers: the place's own elevation, then 1,500 ft above it when that is in
 * range. This is what the API suggests for a saved area; it has no route for a point that isn't
 * saved, and holds no ski area's base or top. The rows are in feet; the second's label, which is saved as
 * its name, is in the account's units: "1,500 ft above" or "457 m above".
 */
export function firstElevations(
  ownFeet: number,
  kind: PlaceKind,
  units: UnitSystem = UNIT_SYSTEM,
): ElevationRow[] {
  const label = kind === "other" ? "Place" : kind.charAt(0).toUpperCase() + kind.slice(1);
  const up = suggestedFeet(ownFeet);
  return [
    { label, feet: String(Math.round(ownFeet)) },
    ...(up ? [{ label: `${feetText(SUGGESTED_CLIMB_FEET, units)} above`, feet: up }] : []),
  ];
}

/** What a nearby official place's Add sends. */
export type NearbyInput = Coordinates & { name: string; placeId: string };

/**
 * What Save area sends. With `placeId`, the point is that shared place's; the name is always the
 * one in the name field.
 */
export type AddPlaceInput = Coordinates & {
  name: string;
  placeId: string | null;
  /** The rows to follow and the place's own feet, or null for the place's own elevation only. */
  elevations: { rows: ElevationRow[]; ownFeet: number } | null;
};

/** What came of Save area. */
export type AddPlaceAnswer =
  | { status: "failed"; message: string }
  // No clear answer came back, so the area may have been saved: a second press could save it twice.
  | { status: "unconfirmed" }
  | ({
      status: "saved";
      name: string;
      href: string;
    } & Coordinates);

/** What came of a nearby place's Add. */
export type AddNearbyAnswer =
  | { status: "added" }
  // The user already had it, so nothing was saved.
  | { status: "already" }
  | { status: "failed"; message: string }
  // As above: it may have been saved, so it isn't offered again.
  | { status: "unconfirmed" };

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** A name and a point in range, from the browser. */
function readPlace(value: Record<string, unknown>): (Coordinates & { name: string }) | null {
  const { name, latitude, longitude } = value;
  if (typeof name !== "string") return null;
  // A comparison with NaN is false, so it is refused too.
  if (typeof latitude !== "number" || !(Math.abs(latitude) <= 90)) return null;
  if (typeof longitude !== "number" || !(Math.abs(longitude) <= 180)) return null;
  return { name: name.slice(0, 200), latitude, longitude };
}

const isPlaceId = (value: unknown): value is string =>
  typeof value === "string" && AREA_ID.test(value);

/** The sheet's input, which comes from the browser and is untrusted, or null when it is odd. */
export function readAddPlace(value: unknown): AddPlaceInput | null {
  const place = isRecord(value) ? readPlace(value) : null;
  if (!isRecord(value) || !place) return null;
  const { placeId, elevations } = value;
  if (placeId !== null && !isPlaceId(placeId)) return null;
  let checked: AddPlaceInput["elevations"] = null;
  if (elevations !== null) {
    const rows = isRecord(elevations) ? readRows(elevations.rows) : null;
    const ownFeet = isRecord(elevations) ? elevations.ownFeet : null;
    if (!rows || typeof ownFeet !== "number" || !Number.isFinite(ownFeet)) return null;
    checked = { rows, ownFeet };
  }
  return { ...place, placeId, elevations: checked };
}

/** A nearby place's Add, which comes from the browser and is untrusted, or null when it is odd. */
export function readNearby(value: unknown): NearbyInput | null {
  const place = isRecord(value) ? readPlace(value) : null;
  if (!isRecord(value) || !place || !isPlaceId(value.placeId)) return null;
  return { ...place, placeId: value.placeId };
}

/** The user's area on this shared place or at its point, or undefined. */
function savedOn(
  areas: readonly ApiArea[],
  place: { id: string } & Coordinates,
): ApiArea | undefined {
  // An area saved before MEDI-842 can be on the place from a point up to a mile away.
  return areas.find((area) => area.placeId === place.id) ?? savedAt(areas, place);
}

/** Saves the place as an area under the name in the field. */
export async function addPlace(input: AddPlaceInput, source: AreasSource): Promise<AddPlaceAnswer> {
  const name = checkName(input.name);
  if (!name) return { status: "failed", message: NAME_MESSAGE };
  const chosen = input.elevations;
  const checked = chosen ? checkElevations(chosen.rows, chosen.ownFeet) : null;
  if (checked && !checked.ok) return { status: "failed", message: checked.message };

  // When the list can't be read, a place can be saved twice; that is better than not at all.
  const list = await source.listAreas();
  const { latitude, longitude, placeId } = input;
  const same =
    placeId === null || !list.ok
      ? undefined
      : savedOn(list.areas, { id: placeId, latitude, longitude });
  if (same) return { status: "failed", message: alreadySavedText(same.name) };

  const saved = await source.createArea({
    name,
    latitude,
    longitude,
    placeId: placeId ?? undefined,
    elevations: checked?.elevations,
  });
  if (!saved.ok) {
    return saved.failure === "unavailable"
      ? { status: "unconfirmed" }
      : { status: "failed", message: CREATE_MESSAGES[saved.failure] };
  }

  const { area } = saved;
  return {
    status: "saved",
    name: area.name,
    href: areaForecastPath(area),
    latitude: area.latitude,
    longitude: area.longitude,
  };
}

/**
 * The official places to offer once an area is saved: near it, nearest first, without the ones the user
 * has. None when either list can't be read: they are extras, and one the user has isn't offered.
 */
export async function nearbyOfficial(
  point: Coordinates,
  source: AreasSource & SharedPlacesSource,
): Promise<SharedPlace[]> {
  const [list, near] = await Promise.all([
    source.listAreas(),
    source.getOfficialPlacesNear(point, NEARBY_MILES),
  ]);
  if (!list.ok || !near.ok) return [];
  return near.places.filter((place) => !savedOn(list.areas, place)).slice(0, MAX_NEARBY);
}

/** Saves a nearby official place as an area. The API refuses one the user already has. */
export async function addNearby(place: NearbyInput, source: AreasSource): Promise<AddNearbyAnswer> {
  const result = await source.createArea({ ...place, name: placeAreaName(place.name, place) });
  if (result.ok) return { status: "added" };
  if (result.failure === "unavailable") return { status: "unconfirmed" };
  if (result.failure === "place_already_saved") return { status: "already" };
  return {
    status: "failed",
    message: result.failure === "place_not_found" ? NEARBY_GONE : CREATE_MESSAGES[result.failure],
  };
}

function alreadySavedText(name: string): string {
  return `You already saved this area as ${name}. Open it from your Areas page.`;
}

/** It went from the official list since the sheet read it. CREATE_MESSAGES names Cancel, which isn't here. */
const NEARBY_GONE = "This place is no longer on Medi's list, so it wasn't added.";
/** As CREATE_MESSAGES.unavailable: it doesn't say that the place wasn't saved. */
export const NEARBY_UNCONFIRMED =
  "Medi couldn't confirm that this place was added. Look for it on your Areas page before you save it again.";

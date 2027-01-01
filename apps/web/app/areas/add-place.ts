// Adding a place on one screen (MEDI-349, MEDI-664): which shared place to use, the elevations to
// offer, the save, then the nearby places to add as extras (MEDI-665). A shared place is an official
// place, never one a user made (MEDI-842). Pure rules, the port for the shared places and the saves
// themselves: no React, no Next.js, no fetch. The API's shapes are in docs/features/place-registry.md,
// nearby-stations-and-places.md and area-elevations.md.
import type { Coordinates } from "../../lib/coordinates";
import { tooManyRequestsText, type RateLimited } from "../../lib/rate-limit";
import { PLACE_MILES, type NearbyPlace } from "../forecast/nearby";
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

/** An official place, such as Wolf Creek Pass, that a new area can be on (MEDI-842). */
export interface SharedPlace extends Coordinates {
  id: string;
  name: string;
  kind: PlaceKind;
  elevationFeet: number;
  distanceMiles: number;
}

/** The shared places within 1 mile of a point, nearest first, or why they couldn't be read. */
export type SharedPlacesResult = { ok: true; places: SharedPlace[] } | { ok: false } | RateLimited;

/** Port: the API's GET /places/nearby. lib/medi-api-client.ts is the adapter. */
export interface SharedPlacesSource {
  getSharedPlaces(coordinates: Coordinates): Promise<SharedPlacesResult>;
}

/** The most nearby places offered. */
export const MAX_NEARBY = 8;

/** A shared place closer than this is the same place, so it is reused without asking. */
const SAME_PLACE_MILES = 0.1;

const sameName = (a: string, b: string) => a.trim().toLowerCase() === b.trim().toLowerCase();

/** The nearby places to offer: ski areas first, then passes and peaks, each nearest first. */
export function nearbyChoices(places: readonly NearbyPlace[]): NearbyPlace[] {
  const rank = (place: NearbyPlace) => (place.kind === "ski area" ? 0 : 1);
  return places
    .filter((place) => place.distanceMiles <= PLACE_MILES)
    .sort((a, b) => rank(a) - rank(b) || a.distanceMiles - b.distanceMiles)
    .slice(0, MAX_NEARBY);
}

/**
 * The shared place the area is saved on, or null for a new one, and whether to ask first.
 *
 * - For a place the user picked by name: the nearest shared place of that name, else one within 0.1
 *   mile. One of another name farther away isn't taken for it (MEDI-488). It never asks.
 * - For a point pressed on a map: the nearest shared place. From 0.1 mile on it can sit much higher
 *   or lower than the point, so the user chooses between the two.
 */
export function placeToSave(
  places: readonly SharedPlace[],
  pickedName: string | null,
): { place: SharedPlace | null; ask: boolean } {
  const nearest = places[0] ?? null;
  const same = nearest !== null && nearest.distanceMiles < SAME_PLACE_MILES;
  if (pickedName === null) return { place: nearest, ask: nearest !== null && !same };
  const named = places.find((p) => sameName(p.name, pickedName));
  return { place: named ?? (same ? nearest : null), ask: false };
}

/** The two "Forecast for" choices in words. The pin's elevation is left out until it is known. */
export function forecastForChoices(place: SharedPlace, pinFeet: number | null) {
  const kind = place.kind === "other" ? "place" : place.kind;
  const miles = Math.round(place.distanceMiles * 10) / 10;
  return {
    place: {
      title: `${shortPlaceName(place.name)}, ${feetText(place.elevationFeet)}`,
      note: `${miles} mi from your pin. Best when you mean the ${kind} itself.`,
    },
    pin: {
      title: pinFeet === null ? "Your pin" : `Your pin, ${feetText(pinFeet)}`,
      note: `Best when the spot sits higher or lower than the ${kind}.`,
    },
  };
}

/** "Peak, 12,493 ft, 0.9 mi away", without an elevation Medi doesn't know. */
export function placeAbout(
  place: Pick<NearbyPlace, "kind" | "elevationFeet" | "distanceMiles">,
): string {
  const miles = Math.round(place.distanceMiles * 10) / 10;
  return [
    place.kind.charAt(0).toUpperCase() + place.kind.slice(1),
    ...(place.elevationFeet === null ? [] : [feetText(place.elevationFeet)]),
    `${miles} mi away`,
  ].join(", ");
}

/**
 * The elevations the screen offers: the place's own elevation, then 1,500 ft above it when that is in
 * range. This is what the API suggests for a saved area; it has no route for a point that isn't
 * saved, and holds no ski area's base or top.
 */
export function firstElevations(ownFeet: number, kind: PlaceKind): ElevationRow[] {
  const label = kind === "other" ? "Place" : kind.charAt(0).toUpperCase() + kind.slice(1);
  const up = suggestedFeet(ownFeet);
  return [
    { label, feet: String(Math.round(ownFeet)) },
    ...(up ? [{ label: `${feetText(SUGGESTED_CLIMB_FEET)} above`, feet: up }] : []),
  ];
}

/** What a nearby place's Add sends. */
export type NearbyInput = Coordinates & { name: string };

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
  // `savedAs` says which place it is when that is a shared place of another name.
  | { status: "added"; savedAs?: string }
  // The user already had it, so nothing was saved.
  | { status: "already" }
  | { status: "failed"; message: string }
  // As above: it may have been saved, so it isn't offered again.
  | { status: "unconfirmed" };

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** A name and a point in range, from the browser. */
function readPlace(value: Record<string, unknown>): NearbyInput | null {
  const { name, latitude, longitude } = value;
  if (typeof name !== "string") return null;
  // A comparison with NaN is false, so it is refused too.
  if (typeof latitude !== "number" || !(Math.abs(latitude) <= 90)) return null;
  if (typeof longitude !== "number" || !(Math.abs(longitude) <= 180)) return null;
  return { name: name.slice(0, 200), latitude, longitude };
}

/** The sheet's input, which comes from the browser and is untrusted, or null when it is odd. */
export function readAddPlace(value: unknown): AddPlaceInput | null {
  const place = isRecord(value) ? readPlace(value) : null;
  if (!isRecord(value) || !place) return null;
  const { placeId, elevations } = value;
  if (placeId !== null && (typeof placeId !== "string" || !AREA_ID.test(placeId))) return null;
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
  return isRecord(value) ? readPlace(value) : null;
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
 * Saves a nearby place as an area of its own. It becomes the nearest shared place within 1 mile that
 * the user doesn't have yet, or an area at its own point when there is none or the shared places can't
 * be read. When that shared place has another name, the answer says which it is; at the very same
 * point the area keeps the name the row shows. A place the user already has isn't saved again: an area
 * at its point, on a shared place within 0.1 mile, or of its name on one within 1 mile. Without their
 * list of areas nothing is saved: Medi can't tell, and this place is an extra.
 */
export async function addNearby(
  place: NearbyInput,
  source: AreasSource & SharedPlacesSource,
): Promise<AddNearbyAnswer> {
  const [list, near] = await Promise.all([source.listAreas(), source.getSharedPlaces(place)]);
  if (!list.ok) {
    const limited = "failure" in list;
    return {
      status: "failed",
      message: limited ? tooManyRequestsText(list.retryAfterSeconds) : NEARBY_NOT_CHECKED,
    };
  }
  const shared = near.ok ? near.places : [];
  // The user's area can have another name than its shared place, so either name counts.
  const isPlace = (s: SharedPlace) =>
    list.areas.some(
      (area) =>
        savedOn([area], s) !== undefined &&
        (s.distanceMiles < SAME_PLACE_MILES ||
          sameName(s.name, place.name) ||
          sameName(area.name, place.name)),
    );
  if (savedAt(list.areas, place) || shared.some(isPlace)) return { status: "already" };
  const closest = shared.find((s) => !savedOn(list.areas, s));
  const reuse = closest && !savedAt([closest], place) ? closest : undefined;
  const at = reuse ?? place;
  const result = await source.createArea({
    name: placeAreaName(at.name, at),
    latitude: at.latitude,
    longitude: at.longitude,
    placeId: closest?.id,
  });
  if (result.ok) {
    return reuse && !sameName(reuse.name, place.name)
      ? { status: "added", savedAs: savedAsText(reuse, place.name) }
      : { status: "added" };
  }
  if (result.failure === "unavailable") return { status: "unconfirmed" };
  if (result.failure === "place_already_saved") return { status: "already" };
  return {
    status: "failed",
    message: result.failure === "place_not_found" ? NEARBY_GONE : CREATE_MESSAGES[result.failure],
  };
}

/** "Saved as US 550, 11,018 ft, 0.8 mi from Trico Peak." */
function savedAsText(shared: SharedPlace, name: string): string {
  const miles =
    shared.distanceMiles < SAME_PLACE_MILES
      ? "less than 0.1"
      : Math.round(shared.distanceMiles * 10) / 10;
  return `Saved as ${shared.name}, ${feetText(shared.elevationFeet)}, ${miles} mi from ${name}.`;
}

function alreadySavedText(name: string): string {
  return `You already saved this area as ${name}. Open it from your Areas page.`;
}

export const NEARBY_NOT_CHECKED =
  "Medi couldn't check your saved areas, so this place wasn't added. Press Add again in a minute.";
/** The shared place it would have used was removed meanwhile; the next press picks again. */
const NEARBY_GONE = "Medi couldn't add this place just now. Press Add again.";
/** As CREATE_MESSAGES.unavailable: it doesn't say that the place wasn't saved. */
export const NEARBY_UNCONFIRMED =
  "Medi couldn't confirm that this place was added. Look for it on your Areas page before you save it again.";

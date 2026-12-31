// Adding a place on one screen (MEDI-349, MEDI-664): which shared place to reuse, the elevations to
// offer, then the save. Pure rules, the port for the shared places and the save itself: no React, no
// Next.js, no fetch. The API's shapes are in docs/features/place-registry.md,
// nearby-stations-and-places.md and area-elevations.md.
//
// The save also takes nearby places to save along with this one (`nearby`, `nearbyChoices`,
// `placeLine`). The screen sends none since MEDI-664; a follow-up offers them after the save.
import type { Coordinates } from "../../lib/coordinates";
import type { RateLimited } from "../../lib/rate-limit";
import { PLACE_MILES, type NearbyPlace } from "../forecast/nearby";
import { PLACE_KINDS, type PlaceKind } from "../search/places";
import {
  AREA_ID,
  CREATE_MESSAGES,
  NAME_MESSAGE,
  areaForecastPath,
  checkName,
  placeAreaName,
  savedAt,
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

/** A place any user saved, that a new area can point at (MEDI-347). */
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
 *   mile. A shared place goes by the location lookup's name, which on a pass is the road ("US 160"),
 *   so one of another name farther away isn't taken for it (MEDI-488). It never asks.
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
  const wanted = pickedName.trim().toLowerCase();
  const named = places.find((p) => p.name.toLowerCase() === wanted);
  return { place: named ?? (same ? nearest : null), ask: false };
}

/** The two "Forecast for" choices in words. The pin's elevation is left out until it is known. */
export function forecastForChoices(place: SharedPlace, pinFeet: number | null) {
  const kind = place.kind === "other" ? "place" : place.kind;
  const miles = Math.round(place.distanceMiles * 10) / 10;
  return {
    place: {
      title: `${place.name}, ${feetText(place.elevationFeet)}`,
      note: `${miles} mi from your pin. Best when you mean the ${kind} itself.`,
    },
    pin: {
      title: pinFeet === null ? "Your pin" : `Your pin, ${feetText(pinFeet)}`,
      note: `Best when the spot sits higher or lower than the ${kind}.`,
    },
  };
}

/** "Red Mountain Pass, pass, 11,018 ft, 0.3 mi away", without a kind or elevation Medi doesn't know. */
export function placeLine(place: {
  name: string;
  kind: PlaceKind;
  elevationFeet: number | null;
  distanceMiles: number;
}): string {
  const miles = Math.round(place.distanceMiles * 10) / 10;
  return [
    place.name,
    ...(place.kind === "other" ? [] : [place.kind]),
    ...(place.elevationFeet === null ? [] : [feetText(place.elevationFeet)]),
    miles === 0 ? "less than 0.1 mi away" : `${miles} mi away`,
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

/** A nearby place to save too. */
export type TickedPlace = Coordinates & { name: string; kind: PlaceKind };

/**
 * What Save area sends. With `placeId`, the point is that shared place's; the name is always the
 * one in the name field.
 */
export type AddPlaceInput = Coordinates & {
  name: string;
  placeId: string | null;
  /** The rows to follow and the place's own feet, or null for the place's own elevation only. */
  elevations: { rows: ElevationRow[]; ownFeet: number } | null;
  nearby: TickedPlace[];
};

/** What came of Save area when it didn't save everything. */
export type AddPlaceAnswer =
  | { status: "failed"; message: string }
  // No clear answer came back, so the area may have been saved: a second press could save it twice.
  | { status: "unconfirmed" }
  // The place was saved, and its typed name or some ticked places weren't.
  | {
      status: "partly";
      name: string;
      href: string;
      unsaved: { name: string; message: string }[];
    };

export type AddPlaceOutcome = AddPlaceAnswer | { status: "saved"; href: string };

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** A name and a point in range, from the browser. */
function readPlace(value: Record<string, unknown>): ({ name: string } & Coordinates) | null {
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
  const { placeId, elevations, nearby } = value;
  if (placeId !== null && (typeof placeId !== "string" || !AREA_ID.test(placeId))) return null;
  let checked: AddPlaceInput["elevations"] = null;
  if (elevations !== null) {
    const rows = isRecord(elevations) ? readRows(elevations.rows) : null;
    const ownFeet = isRecord(elevations) ? elevations.ownFeet : null;
    if (!rows || typeof ownFeet !== "number" || !Number.isFinite(ownFeet)) return null;
    checked = { rows, ownFeet };
  }
  if (!Array.isArray(nearby) || nearby.length > MAX_NEARBY) return null;
  const ticked: TickedPlace[] = [];
  for (const item of nearby as unknown[]) {
    const read = isRecord(item) ? readPlace(item) : null;
    if (!isRecord(item) || !read) return null;
    ticked.push({ ...read, kind: PLACE_KINDS.find((kind) => kind === item.kind) ?? "other" });
  }
  return { ...place, placeId, elevations: checked, nearby: ticked };
}

/**
 * Saves the place, then each ticked place, as areas. The API names an area on a shared place after
 * that place, so when the user's name for it is another, the area is renamed right after. A ticked place becomes the nearest shared
 * place within 1 mile that the user doesn't have yet, or an area under its own name when there is
 * none or it is at the very same point; one the user already has isn't saved again. The place goes
 * first, and nothing else is saved when it isn't. The rest go one at a time: the API refuses one of
 * two saves made at once for one user.
 */
export async function addPlace(
  input: AddPlaceInput,
  source: AreasSource & SharedPlacesSource,
): Promise<AddPlaceOutcome> {
  const name = checkName(input.name);
  if (!name) return { status: "failed", message: NAME_MESSAGE };
  const chosen = input.elevations;
  const checked = chosen ? checkElevations(chosen.rows, chosen.ownFeet) : null;
  if (checked && !checked.ok) return { status: "failed", message: checked.message };

  const [list, ...near] = await Promise.all([
    source.listAreas(),
    ...input.nearby.map((place) => source.getSharedPlaces(place)),
  ]);
  // When the list can't be read, a place can be saved twice; that is better than not at all.
  const areas = list.ok ? list.areas : [];
  const same = input.placeId === null ? undefined : savedAt(areas, input);
  if (same) return { status: "failed", message: alreadySavedText(same.name) };

  const { latitude, longitude } = input;
  const saved = await source.createArea({
    name,
    latitude,
    longitude,
    placeId: input.placeId ?? undefined,
    elevations: checked?.elevations,
  });
  if (!saved.ok) {
    return saved.failure === "unavailable"
      ? { status: "unconfirmed" }
      : { status: "failed", message: CREATE_MESSAGES[saved.failure] };
  }

  const taken: Coordinates[] = [...areas, { latitude, longitude }];
  const unsaved: { name: string; message: string }[] = [];
  let savedName = saved.area.name;
  if (input.placeId !== null && savedName !== name) {
    const renamed = await source.renameArea(saved.area.id, name);
    if (renamed.ok) savedName = renamed.area.name;
    else unsaved.push({ name, message: NAME_NOT_SAVED });
  }
  for (const [i, place] of input.nearby.entries()) {
    const found = near[i];
    // When the shared places can't be read, the ticked place is saved under its own name.
    const shared = found?.ok ? found.places : [];
    const has = (at: Coordinates) => savedAt(taken, at) !== undefined;
    if (has(place) || shared.some((s) => s.distanceMiles < SAME_PLACE_MILES && has(s))) continue;
    const closest = shared.find((s) => !has(s));
    // At the ticked place's own point, the API links the area to the shared place by itself, and
    // without the id the area keeps the ticked name (MEDI-488).
    const reuse = closest && !savedAt([closest], place) ? closest : undefined;
    const at = reuse ?? place;
    const result = await source.createArea({
      name: placeAreaName(at.name, at),
      latitude: at.latitude,
      longitude: at.longitude,
      kind: at.kind,
      placeId: reuse?.id,
    });
    if (result.ok) taken.push(at);
    else unsaved.push({ name: place.name, message: CREATE_MESSAGES[result.failure] });
  }
  const href = areaForecastPath(saved.area);
  return unsaved.length === 0
    ? { status: "saved", href }
    : { status: "partly", name: savedName, href, unsaved };
}

function alreadySavedText(name: string): string {
  return `You already saved this place as ${name}. Open it from your Areas page.`;
}

/** The area is saved, but the rename after it got no clear yes. */
export const NAME_NOT_SAVED =
  "Medi couldn't confirm that this name was saved. Check it on the area's forecast page, and use Rename there if it is wrong.";

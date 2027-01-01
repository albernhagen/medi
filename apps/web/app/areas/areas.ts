// The areas dashboard's rules (MEDI-97), apart from Next.js and the network: the port the API
// client implements, "Save this area" (MEDI-311), the messages for each refusal and the forecast
// link.
// The API's routes, shapes and codes are in docs/features/saved-areas.md.
import {
  parseCoordinatePair,
  parseCoordinates,
  type Coordinates,
  type LookupInput,
} from "../../lib/coordinates";
import type { RateLimited } from "../../lib/rate-limit";
import { forecastPath } from "../sign-in/session";
import type { ElevationRequest } from "./elevations";

/** One elevation an area follows (MEDI-348): the user's label and the height in feet. */
export interface AreaElevation {
  label: string;
  feet: number;
}

/**
 * One saved area, as GET /areas and POST /areas send it. `placeName` may be "". `elevations` are
 * the 1 to 3 elevations it follows, the place's own first (MEDI-348); empty or missing when the API
 * doesn't know them yet (see elevations.ts). `defaultElevationFeet` is the one of them the Areas
 * table shows (MEDI-652); missing means the place's own. `placeId` is the official place the area is
 * on (MEDI-842); missing means a place of the user's own, which only they see.
 */
export interface ApiArea {
  id: string;
  name: string;
  latitude: number;
  longitude: number;
  placeName: string;
  createdAt: string;
  elevations?: AreaElevation[];
  defaultElevationFeet?: number;
  placeId?: string;
}

/**
 * The saved areas, or why they couldn't be read: the API or its database was down, it sent
 * nonsense, or the user reached the API's per-minute limit (RateLimited, MEDI-487).
 */
export type AreasResult = { ok: true; areas: ApiArea[] } | { ok: false } | RateLimited;

/** Whether an area is on a place of the user's own and not on an official one (MEDI-847). */
export const isCustom = (area: ApiArea): boolean => area.placeId === undefined;

/** Why the API refused a new area; "unavailable" is any answer that isn't one of its codes. */
export type CreateAreaFailure =
  | "not_covered"
  | "area_limit"
  | "invalid_name"
  | "invalid_point"
  | "invalid_elevation"
  | "place_not_found"
  | "place_already_saved"
  | "unavailable";

export type CreateAreaResult =
  { ok: true; area: ApiArea } | { ok: false; failure: CreateAreaFailure };

/** Why the API refused a rename; "unavailable" is any answer that isn't one of its codes. */
export type RenameAreaFailure = "not_found" | "invalid_name" | "unavailable";

export type RenameAreaResult =
  { ok: true; area: ApiArea } | { ok: false; failure: RenameAreaFailure };

/** Why a delete didn't happen as far as Medi can tell: the area was gone, or no clear answer. */
export type DeleteAreaFailure = "not_found" | "unavailable";

export type DeleteAreaResult = { ok: true } | { ok: false; failure: DeleteAreaFailure };

/**
 * What POST /areas takes. With `placeId`, the area takes that official place's point and elevation and
 * keeps this name (MEDI-842). Left out, `elevations` is the place's own only (MEDI-348).
 */
export type NewAreaInput = { name: string } & Coordinates & {
    placeId?: string | undefined;
    elevations?: ElevationRequest[] | undefined;
  };

/** Port: the API's saved-area routes, for the session's user. */
export interface AreasSource {
  listAreas(): Promise<AreasResult>;
  createArea(input: NewAreaInput): Promise<CreateAreaResult>;
  renameArea(id: string, name: string): Promise<RenameAreaResult>;
  deleteArea(id: string): Promise<DeleteAreaResult>;
}

/** The API's limits (docs/features/saved-areas.md): a name of 1 to 60 characters, 25 areas. */
export const NAME_MAX = 60;
export const AREA_LIMIT = 25;

export const NAME_MESSAGE = `Enter a name of 1 to ${NAME_MAX} characters, such as Mesa Lakes.`;

/**
 * The plain sentence for each reason "Save this area" didn't save (design.md, Tone: what happened
 * and what to do next).
 */
export const CREATE_MESSAGES: Record<CreateAreaFailure, string> = {
  not_covered: "Medi covers the US and Canada only, so it can't save this point.",
  area_limit: `You have ${AREA_LIMIT} areas, the most Medi keeps. Open one from the Areas page and delete it there, then save this one.`,
  invalid_name: "Medi couldn't use this place's name, so the area wasn't saved.",
  invalid_point: "Medi couldn't read this point. Search for the place again.",
  invalid_elevation:
    "Medi couldn't use these elevations, so the area wasn't saved. Untick the higher one, then save.",
  place_not_found:
    "That place is no longer on Medi, so the area wasn't saved. Press Cancel, then Save again.",
  place_already_saved: "You already saved this place. Open it from your Areas page.",
  // The API may have saved it after the wait ran out, so this doesn't say that it wasn't.
  unavailable:
    "Medi couldn't confirm that this area was saved. If it isn't on your Areas page, open this forecast again in a few minutes and save it.",
};

/** What "Save this area" posts: the place's name and the point, as text. */
export type AreaInput = { name: string } & LookupInput;

/** What came of "Save this area" (MEDI-311): nothing yet, the saved area's name, or why not. */
export type SaveAreaState =
  | { status: "idle" }
  | { status: "saved"; name: string }
  // No clear answer came back, so the area may have been saved: the button goes, so a second
  // press can't save the same point twice.
  | { status: "unconfirmed" }
  | { status: "failed"; message: string };

export const SAVE_IDLE: SaveAreaState = { status: "idle" };

/** A form value as text, cut so a huge post can't grow the page; anything else is "". */
function field(value: unknown, max: number): string {
  return typeof value === "string" ? value.slice(0, max) : "";
}

/** The posted values from the form, each cut to a length no valid value reaches. */
export function areaInput(form: { get(name: string): unknown }): AreaInput {
  return {
    name: field(form.get("name"), 200),
    latitude: field(form.get("latitude"), 64),
    longitude: field(form.get("longitude"), 64),
  };
}

/** The name the API would take: trimmed, 1 to 60 characters, no control characters. */
export function checkName(text: string): string | null {
  const name = text.trim();
  if (name.length === 0 || [...name].length > NAME_MAX) return null;
  // eslint-disable-next-line no-control-regex
  return /[\u0000-\u001f\u007f-\u009f]/.test(name) ? null : name;
}

/**
 * A looked-up place's short name: the part before its first comma, so a full address doesn't fill
 * the screen (MEDI-723). A place named by its coordinates keeps both.
 */
export function shortPlaceName(name: string): string {
  if (parseCoordinatePair(name)) return name;
  return name.split(",")[0]!.trim() || name;
}

/**
 * The name an area gets when it is saved in one step: the place's name, cut to the API's 60
 * characters. A place with no usable name is named by its point, so the save never fails on it.
 */
export function placeAreaName(place: string, point: Coordinates): string {
  const cut = [...place.trim()].slice(0, NAME_MAX).join("");
  return checkName(cut) ?? areaCoordinates(point);
}

/**
 * "Save this area" (MEDI-311): saves the forecast page's point in one step, named after its place.
 * The user renames it afterwards on its forecast page. The API checks the name and point again; its
 * refusals come back as the sentences above.
 */
export async function saveArea(input: AreaInput, source: AreasSource): Promise<SaveAreaState> {
  const point = parseCoordinates(input);
  if (!point.ok) return { status: "failed", message: CREATE_MESSAGES.invalid_point };
  const name = placeAreaName(input.name, point.coordinates);
  const result = await source.createArea({ name, ...point.coordinates });
  if (result.ok) return { status: "saved", name: result.area.name };
  if (result.failure === "unavailable") return { status: "unconfirmed" };
  return { status: "failed", message: CREATE_MESSAGES[result.failure] };
}

/**
 * What a rename or delete came to, for the row (MEDI-98): `done`; `gone`, the area no longer
 * exists; `refused`, the new name isn't acceptable; `unconfirmed`, no clear answer came back, so
 * the change may have happened.
 */
export type RowOutcome = "done" | "gone" | "refused" | "unconfirmed";

/** The longest id the API makes. */
export const AREA_ID_MAX = 100;

/** Ids the API makes are short and plain; anything else can't be an area and never reaches a URL. */
export const AREA_ID = new RegExp(`^[A-Za-z0-9_-]{1,${AREA_ID_MAX}}$`);

/** Renames an area: the name is checked as the API would, then sent. The API checks again. */
export async function renameSaved(
  id: unknown,
  typed: unknown,
  source: AreasSource,
): Promise<RowOutcome> {
  if (typeof id !== "string" || !AREA_ID.test(id)) return "gone";
  const name = typeof typed === "string" ? checkName(typed.slice(0, 200)) : null;
  if (!name) return "refused";
  const result = await source.renameArea(id, name);
  if (result.ok) return "done";
  switch (result.failure) {
    case "invalid_name":
      return "refused";
    case "not_found":
      return "gone";
    default:
      return "unconfirmed";
  }
}

/** Deletes an area. A 404 counts as `gone`: the list is read again either way. */
export async function deleteSaved(id: unknown, source: AreasSource): Promise<RowOutcome> {
  if (typeof id !== "string" || !AREA_ID.test(id)) return "gone";
  const result = await source.deleteArea(id);
  if (result.ok) return "done";
  return result.failure === "not_found" ? "gone" : "unconfirmed";
}

/**
 * Where a rename or delete was asked for: a row of the Areas list, or a saved area's forecast page
 * (MEDI-317). Only the sentence for no clear answer differs: the forecast page has no list.
 */
export type AskedFrom = "list" | "forecast";

/** The sentence under a rename's outcome. `name` is the area's name before, `next` the new one. */
export function renameMessage(
  outcome: RowOutcome,
  name: string,
  next: string,
  from: AskedFrom = "list",
): string {
  switch (outcome) {
    case "done":
      return `Renamed ${name} to ${next}.`;
    case "gone":
      return `${name} was already gone, so it wasn't renamed. The list is up to date.`;
    case "refused":
      return NAME_MESSAGE;
    default:
      // The API may have saved it after the wait ran out, so this doesn't say that it wasn't.
      return from === "forecast"
        ? `Medi couldn't confirm that ${name} was renamed. Reload the page to see the saved name, and try again if it is wrong.`
        : `Medi couldn't confirm that ${name} was renamed. The list shows what is saved. Try again if the name is wrong.`;
  }
}

/** The sentence under a delete's outcome. */
export function deleteMessage(outcome: RowOutcome, name: string, from: AskedFrom = "list"): string {
  switch (outcome) {
    case "done":
      return `Deleted ${name}.`;
    case "gone":
      return `${name} was already gone. The list is up to date.`;
    default:
      return from === "forecast"
        ? `Medi couldn't confirm that ${name} was deleted. Reload the page to see if it is still saved, and try again if it is.`
        : `Medi couldn't confirm that ${name} was deleted. The list shows what is saved. Try again if it is still there.`;
  }
}

/**
 * What the forecast page's Rename and Delete do with an answer (MEDI-317): `stay` on the page and
 * announce the sentence; keep the typed name in the field with the sentence as its `error`; or go
 * to the Areas page, which announces the sentence (the area is gone, so its page has nothing left
 * to rename or delete).
 */
export type PageStep =
  | { step: "stay"; notice: string }
  | { step: "error"; message: string }
  | { step: "areas"; notice: string };

export function afterPageRename(outcome: RowOutcome, name: string, next: string): PageStep {
  const text = renameMessage(outcome, name, next, "forecast");
  if (outcome === "done") return { step: "stay", notice: text };
  if (outcome === "gone") return { step: "areas", notice: text };
  return { step: "error", message: text };
}

export function afterPageDelete(
  outcome: RowOutcome,
  name: string,
): Exclude<PageStep, { step: "error" }> {
  const text = deleteMessage(outcome, name, "forecast");
  // Without a clear answer the area may still be saved: stay, to try again.
  return outcome === "unconfirmed"
    ? { step: "stay", notice: text }
    : { step: "areas", notice: text };
}

const degrees = new Intl.NumberFormat("en-US", { maximumFractionDigits: 5 });

/** "39.11539, -107.6584". */
export function areaCoordinates(area: Coordinates): string {
  return `${degrees.format(area.latitude)}, ${degrees.format(area.longitude)}`;
}

/**
 * The forecast page for an area's point. The area's id rides along, so the page can head it with
 * the area's saved name (MEDI-280); the page trusts the id only when the point matches too.
 */
export function areaForecastPath(area: { id: string } & Coordinates): string {
  const path = forecastPath({ latitude: String(area.latitude), longitude: String(area.longitude) });
  return `${path}&${new URLSearchParams({ area: area.id })}`;
}

/** Points closer than this, in degrees (about a metre), are the same point. */
const SAME_POINT = 1e-5;

/** The saved area (or other place) at this point, or undefined. */
export function savedAt<T extends Coordinates>(
  areas: readonly T[],
  point: Coordinates,
): T | undefined {
  return areas.find(
    (a) =>
      Math.abs(a.latitude - point.latitude) < SAME_POINT &&
      Math.abs(a.longitude - point.longitude) < SAME_POINT,
  );
}

/**
 * The saved area a forecast page shows (MEDI-280). The page's point decides whether it is a saved
 * area, the same way the AI summary and "Save this area" decide, so the heading never disagrees
 * with them. The link's id only picks between two areas saved at the same point. An id that isn't
 * one of the user's areas at this point (another user's, a deleted area, a moved point) is
 * ignored: the area at the page's point shows, if any.
 */
export function shownArea(
  areas: readonly ApiArea[],
  areaId: string | null,
  point: Coordinates,
): ApiArea | undefined {
  const named = areaId === null ? undefined : areas.find((a) => a.id === areaId);
  return named && savedAt([named], point) ? named : savedAt(areas, point);
}

/** The saved name to head a forecast page with, or null for the place name (see shownArea). */
export function savedNameFor(
  result: AreasResult,
  areaId: string | null,
  point: Coordinates,
): string | null {
  return result.ok ? (shownArea(result.areas, areaId, point)?.name ?? null) : null;
}

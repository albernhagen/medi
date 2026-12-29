// The areas dashboard's rules (MEDI-97), apart from Next.js and the network: the port the API
// client implements, the add form's checks, the messages for each refusal and the forecast link.
// The API's routes, shapes and codes are in docs/features/saved-areas.md.
import { parseCoordinates, type Coordinates, type LookupInput } from "../../lib/coordinates";
import { forecastPath } from "../sign-in/session";

/** One saved area, as GET /areas and POST /areas send it. `placeName` may be "". */
export interface ApiArea {
  id: string;
  name: string;
  latitude: number;
  longitude: number;
  placeName: string;
  createdAt: string;
}

/** Why the saved areas couldn't be read: the API or its database was down, or it sent nonsense. */
export type AreasResult = { ok: true; areas: ApiArea[] } | { ok: false };

/** Why the API refused a new area; "unavailable" is any answer that isn't one of its codes. */
export type CreateAreaFailure =
  "not_covered" | "area_limit" | "invalid_name" | "invalid_point" | "unavailable";

export type CreateAreaResult =
  { ok: true; area: ApiArea } | { ok: false; failure: CreateAreaFailure };

/** Why the API refused a rename; "unavailable" is any answer that isn't one of its codes. */
export type RenameAreaFailure = "not_found" | "invalid_name" | "unavailable";

export type RenameAreaResult =
  { ok: true; area: ApiArea } | { ok: false; failure: RenameAreaFailure };

/** Why a delete didn't happen as far as Medi can tell: the area was gone, or no clear answer. */
export type DeleteAreaFailure = "not_found" | "unavailable";

export type DeleteAreaResult = { ok: true } | { ok: false; failure: DeleteAreaFailure };

/** Port: the API's saved-area routes, for the session's user. */
export interface AreasSource {
  listAreas(): Promise<AreasResult>;
  createArea(input: { name: string } & Coordinates): Promise<CreateAreaResult>;
  renameArea(id: string, name: string): Promise<RenameAreaResult>;
  deleteArea(id: string): Promise<DeleteAreaResult>;
}

/** The API's limits (docs/features/saved-areas.md): a name of 1 to 60 characters, 25 areas. */
export const NAME_MAX = 60;
export const AREA_LIMIT = 25;

/** The id of the add form's name field. */
export const NAME_FIELD = "area-name";

export const NAME_MESSAGE = `Enter a name of 1 to ${NAME_MAX} characters, such as Mesa Lakes.`;

/** The plain sentence for each refusal (design.md, Tone: what happened and what to do next). */
export const CREATE_MESSAGES: Record<CreateAreaFailure, string> = {
  not_covered: "Medi covers the US and Canada only. Enter a point inside them.",
  area_limit: `You have ${AREA_LIMIT} areas, the most Medi keeps. Delete one before you add another.`,
  invalid_name: NAME_MESSAGE,
  invalid_point: "Medi couldn't read this point. Check the latitude and longitude.",
  // The API may have saved it after the wait ran out, so this doesn't say that it wasn't.
  unavailable:
    "Medi couldn't confirm that this area was saved. If it isn't in your list, try again in a few minutes.",
};

/** What the add form typed: the name and the point, as text. */
export type AreaInput = { name: string } & LookupInput;

export const EMPTY_INPUT: AreaInput = { name: "", latitude: "", longitude: "" };

/**
 * The add form's state after each try. `input` is what the fields show, so a refused area keeps
 * what was typed. Field errors sit under their field; `message` is for the whole form.
 */
export type AddAreaState = {
  input: AreaInput;
  errors: { name?: string; latitude?: string; longitude?: string; point?: string };
  message: string | null;
  /** The name of the area just saved, or null. */
  saved: string | null;
};

export function initialAddState(input: AreaInput = EMPTY_INPUT): AddAreaState {
  return { input, errors: {}, message: null, saved: null };
}

/** A form value as text, cut so a huge post can't grow the page; anything else is "". */
function field(value: unknown, max: number): string {
  return typeof value === "string" ? value.slice(0, max) : "";
}

/** The typed values from the form, each cut to a length no valid value reaches. */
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
 * Checks the typed area as the API would and, when it passes, asks the API to save it. The API
 * checks again; its refusals come back as the same sentences. A refused area keeps what was typed.
 */
export async function addArea(input: AreaInput, source: AreasSource): Promise<AddAreaState> {
  const refused = (errors: AddAreaState["errors"], message: string | null = null) => ({
    input,
    errors,
    message,
    saved: null,
  });
  const name = checkName(input.name);
  const point = parseCoordinates(input);
  if (!name || !point.ok) {
    return refused({
      ...(name ? {} : { name: NAME_MESSAGE }),
      ...(point.ok ? {} : point.errors),
    });
  }
  const result = await source.createArea({ name, ...point.coordinates });
  if (result.ok) return { input: EMPTY_INPUT, errors: {}, message: null, saved: result.area.name };
  const text = CREATE_MESSAGES[result.failure];
  switch (result.failure) {
    case "invalid_name":
      return refused({ name: text });
    case "not_covered":
    case "invalid_point":
      return refused({ point: text });
    default:
      return refused({}, text);
  }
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

/** The sentence under a rename's outcome. `name` is the area's name before, `next` the new one. */
export function renameMessage(outcome: RowOutcome, name: string, next: string): string {
  switch (outcome) {
    case "done":
      return `Renamed ${name} to ${next}.`;
    case "gone":
      return `${name} was already gone, so it wasn't renamed. The list is up to date.`;
    case "refused":
      return NAME_MESSAGE;
    default:
      // The API may have saved it after the wait ran out, so this doesn't say that it wasn't.
      return `Medi couldn't confirm that ${name} was renamed. The list shows what is saved. Try again if the name is wrong.`;
  }
}

/** The sentence under a delete's outcome. */
export function deleteMessage(outcome: RowOutcome, name: string): string {
  switch (outcome) {
    case "done":
      return `Deleted ${name}.`;
    case "gone":
      return `${name} was already gone. The list is up to date.`;
    default:
      return `Medi couldn't confirm that ${name} was deleted. The list shows what is saved. Try again if it is still there.`;
  }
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

/**
 * The dashboard with the add form filled in with a point, for "Save this area". The form
 * puts the cursor in the field the fragment names.
 */
export function saveAreaPath(point: Coordinates): string {
  const query = new URLSearchParams({
    latitude: String(point.latitude),
    longitude: String(point.longitude),
  });
  return `/areas?${query}#${NAME_FIELD}`;
}

/** Points closer than this, in degrees (about a metre), are the same point. */
const SAME_POINT = 1e-5;

/** The saved area at this point, or undefined. */
export function savedAt(areas: readonly ApiArea[], point: Coordinates): ApiArea | undefined {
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

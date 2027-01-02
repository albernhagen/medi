// The elevations a saved area follows (MEDI-348, MEDI-350): which one the forecast page shows, what
// its elevation controls offer, saving the default (MEDI-653), and the editor's checks and messages. Pure functions only: no
// React, no fetch. The API's rules are in docs/features/area-elevations.md; it checks them again.
import {
  elevation,
  elevationUnit,
  feetToMetres,
  metresToFeet,
  UNIT_SYSTEM,
  unitsFrom,
  type UnitSystem,
} from "../../lib/units";
import { AREA_ID, type ApiArea, type AreaElevation } from "./areas";

/** The API's limits: at most 3 elevations, a label of up to 60 characters, 0 to 20,500 ft. */
export const MAX_ELEVATIONS = 3;
export const ELEVATION_LABEL_MAX = 60;
export const MIN_ELEVATION_FEET = 0;
export const MAX_ELEVATION_FEET = 20_500;
/** The furthest an elevation can be from the place's own, up or down. */
export const MAX_ELEVATION_OFFSET_FEET = 6_000;

/** How far above the place the suggested elevation is, as in the API. */
export const SUGGESTED_CLIMB_FEET = 1_500;

/** The address parameter holding the chosen elevation, in whole feet: `&elevation=12500`. */
export const ELEVATION_PARAM = "elevation";

/** Why the API refused new elevations; "unavailable" is any answer that isn't one of its codes. */
export type SetElevationsFailure =
  | "not_found"
  | "too_many_elevations"
  | "invalid_elevation"
  | "invalid_elevation_label"
  | "no_own_elevation"
  | "unavailable";

export type SetElevationsResult =
  { ok: true; area: ApiArea } | { ok: false; failure: SetElevationsFailure };

/** One entry PUT /areas/{id}/elevations takes. The first entry's feet is ignored by the API. */
export interface ElevationRequest {
  label: string;
  feet: number | null;
}

/** Why the API refused a new default; "unavailable" is any answer that isn't one of its codes. */
export type SetDefaultFailure = "not_found" | "not_an_area_elevation" | "unavailable";

export type SetDefaultResult =
  { ok: true; area: ApiArea } | { ok: false; failure: SetDefaultFailure };

/** Port: the API's routes that change an area's elevations. lib/medi-api-client.ts is the adapter. */
export interface ElevationsSource {
  /** PUT /areas/{id}/elevations: the whole list. */
  setAreaElevations(id: string, elevations: ElevationRequest[]): Promise<SetElevationsResult>;
  /** PATCH /areas/{id} with `defaultElevationFeet` (MEDI-652). */
  setDefaultElevation(id: string, feet: number): Promise<SetDefaultResult>;
}

/** The elevations an area follows: the API's list, or none when it sent none. */
export function elevationsOf(area: ApiArea | undefined): AreaElevation[] {
  return area?.elevations ?? [];
}

/** The place in an area's elevations of its default (MEDI-652): 0, the place's own, unless it has another. */
export function savedDefaultIndex(area: ApiArea): number {
  return Math.max(
    0,
    elevationsOf(area).findIndex((e) => e.feet === area.defaultElevationFeet),
  );
}

/** "11,018 ft", or "3,358 m" in metric. */
export function feetText(feet: number, units: UnitSystem = UNIT_SYSTEM): string {
  return elevation(feet, units);
}

/**
 * The elevation the address asks for, in whole feet, or null: missing, not a plain whole number
 * of feet, or out of the API's range. The page still uses it only when the area follows it.
 */
export function elevationInput(value: string | string[] | undefined): number | null {
  const text = Array.isArray(value) ? value[0] : value;
  if (typeof text !== "string" || !/^\d{1,5}$/.test(text)) return null;
  const feet = Number(text);
  return feet >= MIN_ELEVATION_FEET && feet <= MAX_ELEVATION_FEET ? feet : null;
}

/** The place in an area's elevations of the one `wanted` names, to the whole foot, or -1. */
function followedIndex(area: ApiArea | undefined, wanted: number | null): number {
  return elevationsOf(area).findIndex((e) => Math.round(e.feet) === wanted);
}

/**
 * The elevation the address names when the area follows it, the place's own included, or null. Null
 * opens the area's default, so a page opened with none keeps following the default (MEDI-653).
 */
export function namedElevation(area: ApiArea | undefined, wanted: number | null): number | null {
  return followedIndex(area, wanted) < 0 ? null : wanted;
}

/**
 * The elevation to ask the forecast for: the one of the area's elevations that the address names,
 * else its default (MEDI-653). Null is the place's own, which the API is asked for with no
 * elevation. A value the area doesn't follow gives the default too, so the address can never ask the
 * API for an elevation the user didn't choose.
 */
export function chosenElevation(area: ApiArea | undefined, wanted: number | null): number | null {
  if (!area) return null;
  const named = followedIndex(area, wanted);
  const index = named < 0 ? savedDefaultIndex(area) : named;
  // The first is the place's own.
  return index === 0 ? null : Math.round(elevationsOf(area)[index]!.feet);
}

/**
 * The name a user gave an elevation, or "": the API's own label "Place" and one that only repeats
 * the feet ("12,518 ft") aren't names. In metric, nor is one that only repeats the metres ("3,815 m").
 */
export function elevationName(
  { label, feet }: AreaElevation,
  units: UnitSystem = UNIT_SYSTEM,
): string {
  const name = label.trim();
  const heightIn = (unit: RegExp) => Number(unit.exec(name)?.[1]?.replaceAll(",", ""));
  const repeats =
    heightIn(/^([\d,]+)\s*(?:ft|feet)?\.?$/i) === Math.round(feet) ||
    (units === "metric" &&
      heightIn(/^([\d,]+)\s*(?:m|metres|meters)?\.?$/i) === Math.round(feetToMetres(feet)));
  return name === "Place" || repeats ? "" : name;
}

/** One of an area's elevations in the forecast page's elevation controls (MEDI-653). */
export interface ElevationOption {
  /** Whole feet, as in the address. */
  feet: number;
  /** "11,018 ft", or "3,358 m" in metric. */
  text: string;
  /** "Ski line", or "" when it has no name of its own. */
  name: string;
  /** The place's own elevation, which the API is asked for with no elevation. */
  own: boolean;
  /** The one the Areas table and the daily email use. */
  isDefault: boolean;
}

/**
 * What the forecast page's "By elevation" table and switch offer, highest first, or none when the
 * area follows one elevation: then the page has neither.
 */
export function elevationOptions(
  area: ApiArea | undefined,
  units: UnitSystem = UNIT_SYSTEM,
): ElevationOption[] {
  const list = elevationsOf(area);
  if (!area || list.length < 2) return [];
  const main = savedDefaultIndex(area);
  return list
    .map((e, i) => ({
      feet: Math.round(e.feet),
      text: feetText(e.feet, units),
      name: elevationName(e, units),
      own: i === 0,
      isDefault: i === main,
    }))
    .sort((a, b) => b.feet - a.feet);
}

/**
 * What an elevation other than the place's own is worked out from, and what moves with the height:
 * the API's notes, else Medi's own sentence. The API writes its heights in feet, so in metric each is
 * written again in metres: the place's own from `ownFeet`, so it reads as it does elsewhere on the page.
 */
export function elevationNote(
  ownFeet: number,
  notes: readonly string[] = [],
  units: UnitSystem = UNIT_SYSTEM,
): string {
  if (notes.length > 0) {
    const text = notes.join(" ");
    if (units === "imperial") return text;
    return text.replace(/(\d[\d,]*) ft\b/g, (_, written: string) => {
      const feet = Number(written.replaceAll(",", ""));
      return feetText(feet === Math.round(ownFeet) ? ownFeet : feet, units);
    });
  }
  return `Worked out from the forecast at ${feetText(ownFeet, units)}. Temperature and the rain or snow line follow the height. Water and wind are the same at every elevation.`;
}

/** What came of "Make default", in a sentence for the page's status line. */
export type DefaultOutcome = { saved: boolean; message: string };

/** The sentence when no clear answer came: the API may have saved it, so this doesn't say it didn't. */
export function defaultUnconfirmed(feet: number, units: UnitSystem = UNIT_SYSTEM): string {
  return `Medi couldn't confirm that ${feetText(feet, units)} is now the default. Reload the page to see what is saved, and try again if it is wrong.`;
}

/**
 * Saves an area's default elevation. The id and feet come from the browser, so they are checked
 * before the API is called; the API checks that the area follows the elevation. `unitsRead` is what the
 * browser says the account reads, which only picks the units of the sentence.
 */
export async function saveDefault(
  id: unknown,
  feet: unknown,
  source: ElevationsSource,
  unitsRead: unknown = UNIT_SYSTEM,
): Promise<DefaultOutcome> {
  const units = unitsFrom(unitsRead);
  if (typeof id !== "string" || !AREA_ID.test(id)) {
    return { saved: false, message: "This area was deleted, so its default wasn't changed." };
  }
  const wanted = typeof feet === "number" ? elevationInput(String(feet)) : null;
  if (wanted === null) {
    return { saved: false, message: "That isn't an elevation, so the default wasn't changed." };
  }
  const result = await source.setDefaultElevation(id, wanted);
  if (result.ok) return { saved: true, message: `${feetText(wanted, units)} is now the default.` };
  switch (result.failure) {
    case "not_found":
      return { saved: false, message: "This area was deleted, so its default wasn't changed." };
    case "not_an_area_elevation":
      return {
        saved: false,
        message: `This area no longer follows ${feetText(wanted, units)}, so the default wasn't changed. Reload the page to see its elevations.`,
      };
    default:
      return { saved: false, message: defaultUnconfirmed(wanted, units) };
  }
}

/** One elevation to save: a label and the feet as text. */
export interface ElevationRow {
  label: string;
  feet: string;
}

/** One row of the editor: the height as typed, in the account's units, and the feet it started from. */
export interface EditorRow extends ElevationRow {
  height: string;
}

/** Feet as the height field shows them: as they are, or in metric the whole metres. */
const heightText = (feet: string, units: UnitSystem): string =>
  units === "imperial" || feet === "" ? feet : String(Math.round(feetToMetres(Number(feet))));

/** A row that starts from these feet, as text; "" starts an empty one. */
export function editorRow(label: string, feet: string, units: UnitSystem): EditorRow {
  return { label, feet, height: heightText(feet, units) };
}

/**
 * The editor's rows for an area: its elevations as text. In metric a label that only repeats the feet
 * is left empty, and the API writes it again when the row is saved.
 */
export function editorRows(area: ApiArea, units: UnitSystem = UNIT_SYSTEM): EditorRow[] {
  return elevationsOf(area).map((e) =>
    editorRow(
      units === "metric" ? elevationName(e, units) : e.label,
      String(Math.round(e.feet)),
      units,
    ),
  );
}

/** A typed number without its spaces and commas: "12,500" is "12500". */
const digitsOf = (typed: string): string => typed.trim().replaceAll(",", "");
const WHOLE_NUMBER = /^\d{1,5}$/;

/**
 * The editor's rows in feet, to save. A height nobody changed keeps its feet, so rounding to metres never
 * moves a stored elevation. Text that isn't a whole number goes on as typed, and the check refuses it.
 */
export function rowsInFeet(rows: readonly EditorRow[], units: UnitSystem): ElevationRow[] {
  return rows.map(({ label, feet, height }) => {
    if (units === "imperial") return { label, feet: height };
    const typed = digitsOf(height);
    if (typed === heightText(feet, units)) return { label, feet };
    const metres = WHOLE_NUMBER.test(typed);
    return { label, feet: metres ? String(Math.round(metresToFeet(Number(typed)))) : height };
  });
}

/** A suggested elevation's feet: 1,500 ft above the place, the API's own suggestion, or "" out of range. */
export function suggestedFeet(ownFeet: number): string {
  const up = Math.round(ownFeet) + SUGGESTED_CLIMB_FEET;
  return up <= MAX_ELEVATION_FEET ? String(up) : "";
}

/**
 * How far an elevation can be from the place's own: "6,000 ft". Limits in metres are rounded down, so
 * that every height the editor says is allowed is allowed.
 */
export function offsetLimitText(units: UnitSystem): string {
  return `${limitNumber(MAX_ELEVATION_OFFSET_FEET, units)} ${elevationUnit(units)}`;
}

const limitNumber = (feet: number, units: UnitSystem): string =>
  (units === "metric" ? Math.floor(feetToMetres(feet)) : feet).toLocaleString("en-US");

const invalidElevation = (units: UnitSystem): string =>
  `Enter each elevation in ${units === "metric" ? "metres" : "feet"}, from ${MIN_ELEVATION_FEET} to ${limitNumber(MAX_ELEVATION_FEET, units)} and within ${offsetLimitText(units)} of the place's own.`;

/** The plain sentence for each reason new elevations weren't saved (design.md, Tone). */
export const ELEVATION_MESSAGES: Record<Exclude<SetElevationsFailure, "not_found">, string> = {
  too_many_elevations: `An area can follow at most ${MAX_ELEVATIONS} elevations. Remove one, then save.`,
  invalid_elevation: invalidElevation("imperial"),
  invalid_elevation_label: `Give each elevation a label of up to ${ELEVATION_LABEL_MAX} characters, such as Ski line.`,
  no_own_elevation:
    "Medi doesn't know this place's own elevation yet, so it can't add others. Reload the page and try again.",
  // The API may have saved them after the wait ran out, so this doesn't say that it didn't.
  unavailable:
    "Medi couldn't confirm that the elevations were saved. Reload the page to see what is saved, and try again if it is wrong.",
};

/** The sentence for a reason, with its limits in the account's units. */
export function elevationMessage(
  failure: keyof typeof ELEVATION_MESSAGES,
  units: UnitSystem,
): string {
  return failure === "invalid_elevation" ? invalidElevation(units) : ELEVATION_MESSAGES[failure];
}

/** A label the API would take: trimmed, at most 60 characters, no control characters. "" is fine. */
function checkLabel(text: string): string | null {
  const label = text.trim();
  if ([...label].length > ELEVATION_LABEL_MAX) return null;
  // eslint-disable-next-line no-control-regex
  return /[\u0000-\u001f\u007f-\u009f]/.test(label) ? null : label;
}

/**
 * The rows as the API's list, checked as the API would: at most 3, each label fine, and every row
 * but the first a whole number of feet in range and within 6,000 ft of the place's own. The first
 * row is the place's own: its feet always follow the place, so only its label is sent. `units` is for
 * the message.
 */
export function checkElevations(
  rows: readonly ElevationRow[],
  ownFeet: number,
  units: UnitSystem = UNIT_SYSTEM,
): { ok: true; elevations: ElevationRequest[] } | { ok: false; message: string } {
  if (rows.length === 0 || rows.length > MAX_ELEVATIONS) {
    return { ok: false, message: ELEVATION_MESSAGES.too_many_elevations };
  }
  const elevations: ElevationRequest[] = [];
  for (const [i, row] of rows.entries()) {
    const label = checkLabel(row.label.slice(0, 200));
    if (label === null) return { ok: false, message: ELEVATION_MESSAGES.invalid_elevation_label };
    if (i === 0) {
      elevations.push({ label, feet: null });
      continue;
    }
    const typed = digitsOf(row.feet);
    const feet = WHOLE_NUMBER.test(typed) ? Number(typed) : NaN;
    if (
      !Number.isFinite(feet) ||
      feet < MIN_ELEVATION_FEET ||
      feet > MAX_ELEVATION_FEET ||
      Math.abs(feet - ownFeet) > MAX_ELEVATION_OFFSET_FEET
    ) {
      return { ok: false, message: elevationMessage("invalid_elevation", units) };
    }
    elevations.push({ label, feet });
  }
  return { ok: true, elevations };
}

/** What came of saving the editor: saved, the area is gone, or a sentence to show beside it. */
export type ElevationsOutcome =
  { status: "saved" } | { status: "gone" } | { status: "failed"; message: string };

/**
 * Saves an area's elevations: the id and rows are checked first, so an odd one never reaches the
 * API, then the API checks again. Its refusals come back as the sentences above. `unitsRead` is what the
 * browser says the account reads, which only picks the units of a sentence.
 */
export async function saveElevations(
  id: unknown,
  rows: unknown,
  ownFeet: unknown,
  source: ElevationsSource,
  unitsRead: unknown = UNIT_SYSTEM,
): Promise<ElevationsOutcome> {
  const units = unitsFrom(unitsRead);
  if (typeof id !== "string" || !AREA_ID.test(id)) return { status: "gone" };
  if (typeof ownFeet !== "number" || !Number.isFinite(ownFeet)) {
    return { status: "failed", message: ELEVATION_MESSAGES.no_own_elevation };
  }
  const typed = readRows(rows);
  if (!typed) return { status: "failed", message: ELEVATION_MESSAGES.too_many_elevations };
  const checked = checkElevations(typed, ownFeet, units);
  if (!checked.ok) return { status: "failed", message: checked.message };
  const result = await source.setAreaElevations(id, checked.elevations);
  if (result.ok) return { status: "saved" };
  if (result.failure === "not_found") return { status: "gone" };
  return { status: "failed", message: elevationMessage(result.failure, units) };
}

/** Rows posted from the browser, which is untrusted input: at most 3 of {label, feet} text. */
export function readRows(value: unknown): ElevationRow[] | null {
  if (!Array.isArray(value) || value.length === 0 || value.length > MAX_ELEVATIONS) return null;
  const rows: ElevationRow[] = [];
  for (const item of value) {
    if (typeof item !== "object" || item === null) return null;
    const { label, feet } = item as { label?: unknown; feet?: unknown };
    if (typeof label !== "string" || typeof feet !== "string") return null;
    rows.push({ label: label.slice(0, 200), feet: feet.slice(0, 20) });
  }
  return rows;
}

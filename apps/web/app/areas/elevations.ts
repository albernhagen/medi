// The elevations a saved area follows (MEDI-348, MEDI-350): which one the forecast page shows, the
// switch's segments and their links, and the editor's checks and messages. Pure functions only: no
// React, no fetch. The API's rules are in docs/features/area-elevations.md; it checks them again.
import { AREA_ID, areaForecastPath, type ApiArea, type AreaElevation } from "./areas";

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

/** Port: the API's PUT /areas/{id}/elevations. lib/medi-api-client.ts is the adapter. */
export interface ElevationsSource {
  setAreaElevations(id: string, elevations: ElevationRequest[]): Promise<SetElevationsResult>;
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

/** "11,018 ft". */
export function feetText(feet: number): string {
  return `${Math.round(feet).toLocaleString("en-US")} ft`;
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

/**
 * The elevation to ask the forecast for: one of the area's other elevations that the address
 * names, or null for the place's own. A point that isn't a saved area, an area with one
 * elevation, or a value the area doesn't follow all give the place's own, so the address can never
 * ask the API for an elevation the user didn't choose.
 */
export function chosenElevation(area: ApiArea | undefined, wanted: number | null): number | null {
  if (wanted === null) return null;
  const others = elevationsOf(area).slice(1);
  const match = others.find((e) => Math.round(e.feet) === wanted);
  return match ? Math.round(match.feet) : null;
}

/** One segment of the forecast header's switch. */
export interface ElevationSegment {
  label: string;
  feet: string;
  href: string;
  current: boolean;
}

/**
 * The switch's segments, the place's own first, or none when the area follows one elevation (no
 * switch then). Each links to the area's forecast at that elevation; the place's own has no
 * elevation in the address, so the plain area link and its own segment are the same page.
 */
export function elevationSegments(area: ApiArea, chosen: number | null): ElevationSegment[] {
  const list = elevationsOf(area);
  if (list.length < 2) return [];
  const base = areaForecastPath(area);
  return list.map((e, i) => {
    const feet = Math.round(e.feet);
    const own = i === 0;
    return {
      label: e.label,
      feet: feetText(feet),
      href: own ? base : `${base}&${new URLSearchParams({ [ELEVATION_PARAM]: String(feet) })}`,
      current: own ? chosen === null : chosen === feet,
    };
  });
}

/** One row of the editor as typed: a label and the feet as text. */
export interface ElevationRow {
  label: string;
  feet: string;
}

/** The editor's rows for an area: its elevations as text. */
export function editorRows(area: ApiArea): ElevationRow[] {
  return elevationsOf(area).map((e) => ({ label: e.label, feet: String(Math.round(e.feet)) }));
}

/** A suggested elevation's feet: 1,500 ft above the place, the API's own suggestion, or "" out of range. */
export function suggestedFeet(ownFeet: number): string {
  const up = Math.round(ownFeet) + SUGGESTED_CLIMB_FEET;
  return up <= MAX_ELEVATION_FEET ? String(up) : "";
}

/** The plain sentence for each reason new elevations weren't saved (design.md, Tone). */
export const ELEVATION_MESSAGES: Record<Exclude<SetElevationsFailure, "not_found">, string> = {
  too_many_elevations: `An area can follow at most ${MAX_ELEVATIONS} elevations. Remove one, then save.`,
  invalid_elevation: `Enter each elevation in feet, from ${MIN_ELEVATION_FEET} to ${MAX_ELEVATION_FEET.toLocaleString("en-US")} and within ${MAX_ELEVATION_OFFSET_FEET.toLocaleString("en-US")} ft of the place's own.`,
  invalid_elevation_label: `Give each elevation a label of up to ${ELEVATION_LABEL_MAX} characters, such as Ski line.`,
  no_own_elevation:
    "Medi doesn't know this place's own elevation yet, so it can't add others. Reload the page and try again.",
  // The API may have saved them after the wait ran out, so this doesn't say that it didn't.
  unavailable:
    "Medi couldn't confirm that the elevations were saved. Reload the page to see what is saved, and try again if it is wrong.",
};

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
 * row is the place's own: its feet always follow the place, so only its label is sent.
 */
export function checkElevations(
  rows: readonly ElevationRow[],
  ownFeet: number,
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
    const typed = row.feet.trim().replaceAll(",", "");
    const feet = /^\d{1,5}$/.test(typed) ? Number(typed) : NaN;
    if (
      !Number.isFinite(feet) ||
      feet < MIN_ELEVATION_FEET ||
      feet > MAX_ELEVATION_FEET ||
      Math.abs(feet - ownFeet) > MAX_ELEVATION_OFFSET_FEET
    ) {
      return { ok: false, message: ELEVATION_MESSAGES.invalid_elevation };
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
 * API, then the API checks again. Its refusals come back as the sentences above.
 */
export async function saveElevations(
  id: unknown,
  rows: unknown,
  ownFeet: unknown,
  source: ElevationsSource,
): Promise<ElevationsOutcome> {
  if (typeof id !== "string" || !AREA_ID.test(id)) return { status: "gone" };
  if (typeof ownFeet !== "number" || !Number.isFinite(ownFeet)) {
    return { status: "failed", message: ELEVATION_MESSAGES.no_own_elevation };
  }
  const typed = readRows(rows);
  if (!typed) return { status: "failed", message: ELEVATION_MESSAGES.too_many_elevations };
  const checked = checkElevations(typed, ownFeet);
  if (!checked.ok) return { status: "failed", message: checked.message };
  const result = await source.setAreaElevations(id, checked.elevations);
  if (result.ok) return { status: "saved" };
  if (result.failure === "not_found") return { status: "gone" };
  return { status: "failed", message: ELEVATION_MESSAGES[result.failure] };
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

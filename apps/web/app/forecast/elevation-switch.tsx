// The forecast header's elevation switch (MEDI-350): for a saved area that follows more than one
// elevation, one segment per elevation under the area name, the place's own first. Each segment is
// a link, so the choice lives in the address (`&elevation=12500`) and can be shared or bookmarked.
// Choosing one loads the page again with the weather worked out at that elevation; the avalanche
// danger, the forecasters' words and the stations stay as they are. "Edit elevations" sits beside it.
import type { ApiArea, AreasResult } from "../areas/areas";
import { setElevationsAction } from "../areas/actions";
import { shownArea } from "../areas/areas";
import { elevationSegments, elevationsOf, feetText } from "../areas/elevations";
import { ElevationsEditor } from "../areas/elevations-editor";
import type { Coordinates } from "../../lib/coordinates";

/** The note when the API sent none: what moves with the height and what doesn't. */
export function derivedNote(fromFeet: number): string {
  return `Worked out from the forecast at ${feetText(fromFeet)}. Temperature and the rain or snow line follow the height. Water and wind are the same at every elevation.`;
}

export function ElevationSwitch({
  area,
  chosen,
  derived,
}: {
  area: ApiArea;
  /** The elevation shown, in feet, or null for the place's own. */
  chosen: number | null;
  /** The forecast's derived part, when a derived elevation is shown. */
  derived?: { fromFeet: number; notes: string[] } | undefined;
}) {
  const own = elevationsOf(area)[0];
  // An area whose own elevation isn't known yet can't have others: nothing to show or edit.
  if (!own) return null;
  const segments = elevationSegments(area, chosen);
  const notes = derived
    ? derived.notes.length > 0
      ? derived.notes
      : [derivedNote(derived.fromFeet)]
    : [];
  return (
    <div className="elevations">
      <div className="elevations-row">
        {segments.length > 0 ? (
          <nav className="elevation-switch" aria-label="Elevation">
            <ul>
              {segments.map((s) => (
                <li key={s.href}>
                  <a href={s.href} aria-current={s.current ? "page" : undefined}>
                    <span className="elevation-label">{s.label}</span>
                    <span className="elevation-feet">{s.feet}</span>
                  </a>
                </li>
              ))}
            </ul>
          </nav>
        ) : null}
        <ElevationsEditor key={area.id} area={area} ownFeet={own.feet} save={setElevationsAction} />
      </div>
      {chosen !== null && notes.length > 0 ? (
        <p className="note quiet elevation-note">{notes.join(" ")}</p>
      ) : null}
    </div>
  );
}

/**
 * Waits for the saved areas, which the page asked for at the start, without holding it up. Only a
 * saved area gets the switch; any other point shows nothing.
 */
export async function ElevationSwitchSlot({
  result,
  point,
  areaId,
  chosen,
  derived,
}: {
  result: Promise<AreasResult>;
  point: Coordinates;
  areaId: string | null;
  chosen: number | null;
  derived?: { fromFeet: number; notes: string[] } | undefined;
}) {
  const areas = await result;
  if (!areas.ok) return null;
  const area = shownArea(areas.areas, areaId, point);
  return area ? <ElevationSwitch area={area} chosen={chosen} derived={derived} /> : null;
}

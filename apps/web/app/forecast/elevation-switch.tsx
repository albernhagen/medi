// The forecast header's elevation switch (MEDI-350): for a saved area that follows more than one
// elevation, one segment per elevation under the area name, the place's own first. Each segment is
// a link, so the choice lives in the address (`&elevation=12500`) and can be shared or bookmarked.
// Choosing one loads the page again with the weather worked out at that elevation; the avalanche
// danger, the forecasters' words and the stations stay as they are. "Edit elevations" is in Manage.
import type { ApiArea } from "../areas/areas";
import { elevationSegments, feetText } from "../areas/elevations";
import { ElevationLinks } from "./elevation-links";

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
  const segments = elevationSegments(area, chosen);
  if (segments.length === 0) return null;
  const notes = derived
    ? derived.notes.length > 0
      ? derived.notes
      : [derivedNote(derived.fromFeet)]
    : [];
  return (
    <div className="elevations">
      <ElevationLinks segments={segments} />
      {chosen !== null && notes.length > 0 ? (
        <p className="note quiet elevation-note">{notes.join(" ")}</p>
      ) : null}
    </div>
  );
}

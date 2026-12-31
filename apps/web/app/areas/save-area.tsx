// The controls under the forecast page's heading. A point that isn't saved yet gets "Save this
// area" (MEDI-97): a button that opens the add-place sheet (MEDI-349). A saved area gets Rename and
// Delete (MEDI-317), for the same area the heading names. When the saved areas can't be read it
// shows nothing, so the forecast page looks as it did before.
import type { Coordinates } from "../../lib/coordinates";
import { deleteAreaAction, renameAreaAction, saveAreaAction } from "./actions";
import { AreaControls } from "./area-controls";
import { placeAreaName, shownArea, type AreasResult } from "./areas";
import { SaveAreaForm } from "./save-area-form";

export function SaveArea({
  result,
  point,
  place,
  picked = false,
  areaId = null,
}: {
  result: AreasResult;
  point: Coordinates;
  /** The name the forecast page heads the point with. */
  place: string;
  /** The name came with the link, so it is the one the user picked (see AddPlaceSheet). */
  picked?: boolean;
  /** The link's area id, which picks between two areas at one point, as the heading does. */
  areaId?: string | null;
}) {
  if (!result.ok) return null;
  const saved = shownArea(result.areas, areaId, point);
  if (saved) {
    // The key starts fresh controls for another area, so no half-typed name carries over.
    return (
      <AreaControls
        key={saved.id}
        area={saved}
        actions={{ rename: renameAreaAction, remove: deleteAreaAction }}
      />
    );
  }
  return (
    <SaveAreaForm
      action={saveAreaAction}
      picked={picked}
      fields={{
        name: placeAreaName(place, point),
        latitude: String(point.latitude),
        longitude: String(point.longitude),
      }}
    />
  );
}

/** Waits for the saved areas, which the page asked for at the start, without holding it up. */
export async function SaveAreaSlot({
  result,
  ...props
}: Omit<Parameters<typeof SaveArea>[0], "result"> & { result: Promise<AreasResult> }) {
  return <SaveArea {...props} result={await result} />;
}

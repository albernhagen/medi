// The forecast page's "Save this area" (MEDI-97, one step since MEDI-311): a button that saves the
// point named after its place, shown only when the point isn't saved yet. When the saved areas
// can't be read it shows nothing, so the forecast page looks as it did before.
import type { Coordinates } from "../../lib/coordinates";
import { saveAreaAction } from "./actions";
import { placeAreaName, savedAt, type AreasResult } from "./areas";
import { SaveAreaForm } from "./save-area-form";

export function SaveArea({
  result,
  point,
  place,
}: {
  result: AreasResult;
  point: Coordinates;
  /** The name the forecast page heads the point with. */
  place: string;
}) {
  if (!result.ok || savedAt(result.areas, point)) return null;
  return (
    <SaveAreaForm
      action={saveAreaAction}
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
  point,
  place,
}: {
  result: Promise<AreasResult>;
  point: Coordinates;
  place: string;
}) {
  return <SaveArea result={await result} point={point} place={place} />;
}

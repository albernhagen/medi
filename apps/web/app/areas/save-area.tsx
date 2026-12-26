// The forecast page's "Save this area" (MEDI-97): a link to the dashboard's add form with the point
// filled in, shown only when the point isn't saved yet. When the saved areas can't be read it shows
// nothing, so the forecast page looks as it did before.
import type { Coordinates } from "../../lib/coordinates";
import { savedAt, saveAreaPath, type AreasResult } from "./areas";

export function SaveAreaLink({ result, point }: { result: AreasResult; point: Coordinates }) {
  if (!result.ok || savedAt(result.areas, point)) return null;
  return (
    <p className="save-area">
      <a href={saveAreaPath(point)}>Save this area</a>
    </p>
  );
}

/** Waits for the saved areas, which the page asked for at the start, without holding it up. */
export async function SaveAreaSlot({
  result,
  point,
}: {
  result: Promise<AreasResult>;
  point: Coordinates;
}) {
  return <SaveAreaLink result={await result} point={point} />;
}

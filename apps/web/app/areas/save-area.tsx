// What the forecast page's header offers for its point. A point that isn't saved yet gets "Save this
// area" (MEDI-97): a button that opens the add-place sheet (MEDI-349). A saved area gets Edit
// elevations (MEDI-350), Rename and Delete (MEDI-317) inside the header's Manage (MEDI-706). The sheet and
// the editor are in the account's units; the forecast around them isn't yet (MEDI-899).
import { AccountUnits } from "../../components/account-units";
import type { Coordinates } from "../../lib/coordinates";
import type { UnitSystem } from "../../lib/units";
import { deleteAreaAction, renameAreaAction, saveAreaAction, setElevationsAction } from "./actions";
import { AreaControls } from "./area-controls";
import { placeAreaName, type ApiArea } from "./areas";
import { elevationsOf } from "./elevations";
import { ElevationsEditor } from "./elevations-editor";
import { SaveAreaForm } from "./save-area-form";

/** A saved area's controls, for the same area the heading names. */
export function ManageArea({ area, units }: { area: ApiArea; units: UnitSystem }) {
  // An area whose own elevation isn't known yet can't have others: nothing to edit.
  const own = elevationsOf(area)[0];
  // The keys start fresh controls for another area, so no half-typed name carries over.
  return (
    <AccountUnits units={units}>
      {own ? (
        <ElevationsEditor
          key={`elevations-${area.id}`}
          area={area}
          ownFeet={own.feet}
          save={setElevationsAction}
        />
      ) : null}
      <AreaControls
        key={`controls-${area.id}`}
        area={area}
        actions={{ rename: renameAreaAction, remove: deleteAreaAction }}
      />
    </AccountUnits>
  );
}

export function SaveArea({
  point,
  place,
  picked = false,
  units,
}: {
  point: Coordinates;
  /** The name the forecast page heads the point with. */
  place: string;
  /** The name came with the link, so it is the one the user picked (see AddPlaceSheet). */
  picked?: boolean;
  units: UnitSystem;
}) {
  return (
    <AccountUnits units={units}>
      <SaveAreaForm
        action={saveAreaAction}
        picked={picked}
        fields={{
          name: placeAreaName(place, point),
          latitude: String(point.latitude),
          longitude: String(point.longitude),
        }}
      />
    </AccountUnits>
  );
}

// The Areas map's server side (MEDI-323): waits for the zones the page asked for once at the start,
// turns the saved areas into pins, and hands the map the lookup and save server actions. The map
// streams in on its own, so a slow zones answer never holds up the list.
import type { Coordinates } from "../../lib/coordinates";
import { lookupPlaceAction, saveAreaAction } from "./actions";
import type { AreasResult } from "./areas";
import type { ZonesResult } from "./areas-map";
import { AreasMap, type MapPin } from "./areas-map-view";
import type { Glances } from "./loaded-glances";

/** The saved areas as pins; none when the list didn't load. */
export function mapPins(result: AreasResult): MapPin[] {
  if (!result.ok) return [];
  return result.areas.map((area) => ({
    id: area.id,
    name: area.name,
    latitude: area.latitude,
    longitude: area.longitude,
  }));
}

export async function AreasMapSlot({
  result,
  zones,
  glances,
  around,
}: {
  result: AreasResult;
  zones: Promise<ZonesResult>;
  /** The table's own glances, for the pins' snow ranges: the map asks for none of its own. */
  glances: Glances;
  /** The point the address names, for the map to open on. */
  around?: Coordinates | undefined;
}) {
  return (
    <AreasMap
      pins={mapPins(result)}
      zones={await zones}
      glances={glances}
      around={around}
      lookup={lookupPlaceAction}
      save={saveAreaAction}
    />
  );
}

/** Holds the map's place while the zones load. */
export function AreasMapLoading() {
  return (
    <div className="areas-map">
      <p className="map-frame-loading quiet" role="status">
        Loading the map.
      </p>
    </div>
  );
}

/** In the map's place on /areas-table, the page a browser without JavaScript gets. */
export function AreasMapOff() {
  return (
    <p className="map-off">
      The map needs JavaScript. With JavaScript on, it is on the <a href="/areas">Areas page</a>.
    </p>
  );
}

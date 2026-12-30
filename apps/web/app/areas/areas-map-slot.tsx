// The Areas map's server side (MEDI-323): waits for the zones the page asked for once at the start,
// turns the saved areas into pins, and hands the map the lookup and save server actions. The map
// streams in on its own, so a slow zones answer never holds up the list.
import { lookupPlaceAction, saveAreaAction } from "./actions";
import { areaForecastPath, type AreasResult } from "./areas";
import type { ZonesResult } from "./areas-map";
import { AreasMap, type MapPin } from "./areas-map-view";

/** The saved areas as pins; none when the list didn't load. */
export function mapPins(result: AreasResult): MapPin[] {
  if (!result.ok) return [];
  return result.areas.map((area) => ({
    id: area.id,
    name: area.name,
    latitude: area.latitude,
    longitude: area.longitude,
    href: areaForecastPath(area),
  }));
}

export async function AreasMapSlot({
  result,
  zones,
}: {
  result: AreasResult;
  zones: Promise<ZonesResult>;
}) {
  return (
    <AreasMap
      pins={mapPins(result)}
      zones={await zones}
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

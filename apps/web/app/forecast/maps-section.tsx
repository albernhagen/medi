// The area page's Maps view on the server (MEDI-811): what the page already has or asks for here, the
// avalanche zones, the saved areas and the avalanche center, then the map in the browser, which asks
// Medi's own routes for the snow, the stations and the reported avalanches (MEDI-812).
import { Suspense } from "react";
import type { Coordinates, LookupInput } from "../../lib/coordinates";
import { saveAreaAction } from "../areas/actions";
import type { AreasResult } from "../areas/areas";
import type { ZonesResult } from "../areas/areas-map";
import { lookUpNearbyAction, mapPlacesAction } from "./actions";
import type { AvalancheResult } from "./avalanche-forecast";
import type { ForecastState } from "./forecast";
import { choicesFrom, otherMaps, reportsList } from "./maps";
import { MapsLoading, MapsSlot } from "./maps-slot";
import { mapHref } from "./recent-avalanches";

export interface MapsAnswers {
  zones: Promise<ZonesResult>;
  areas: Promise<AreasResult>;
  avalanche: Promise<AvalancheResult | null>;
}

export interface MapsPoint {
  /** The address's point, to come back to after a sign-in. */
  input: LookupInput;
  coordinates: Coordinates;
  /** The name the page is headed with. */
  name: string;
  /** The place's own elevation; null while the weather forecast, which knows it, is failing. */
  elevationFeet: number | null;
  zone: string;
}

async function Loaded({
  answers,
  point,
  state,
  query,
  loadedAt,
}: {
  answers: MapsAnswers;
  point: MapsPoint;
  state: ForecastState;
  query: string;
  loadedAt: string;
}) {
  // These reject only with the redirect to sign-in, which must reach Next.js.
  const [zones, areas, avalanche] = await Promise.all([
    answers.zones,
    answers.areas,
    answers.avalanche,
  ]);
  return (
    <MapsSlot
      point={point.coordinates}
      name={point.name}
      elevationFeet={point.elevationFeet}
      zone={point.zone}
      zones={zones}
      areas={areas.ok ? areas.areas : []}
      otherMaps={otherMaps(state, avalanche)}
      reports={reportsList(state, avalanche)}
      areasMapHref={mapHref(point.coordinates)}
      first={choicesFrom(query)}
      loadedAt={loadedAt}
      lookup={lookUpNearbyAction.bind(null, point.input)}
      loadPlaces={mapPlacesAction.bind(null, point.input)}
      save={saveAreaAction}
    />
  );
}

export function MapsSection(props: Parameters<typeof Loaded>[0]) {
  return (
    <section id="maps" className="maps" aria-labelledby="maps-heading">
      <h2 id="maps-heading">Maps</h2>
      <Suspense fallback={<MapsLoading />}>
        <Loaded {...props} />
      </Suspense>
    </section>
  );
}

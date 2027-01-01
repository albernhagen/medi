// The area page's Maps view (MEDI-811, docs/features/area-maps.md), its server side: the avalanche zones
// and the saved areas, which the page asked for, then the map, and links to other sites' maps. The map asks
// for NOAA's snow and the stations itself, so neither holds it up.
import { Suspense } from "react";
import type { Coordinates, LookupInput } from "../../lib/coordinates";
import { saveAreaAction } from "../areas/actions";
import type { AreasResult } from "../areas/areas";
import type { ZonesResult } from "../areas/areas-map";
import { lookUpNearbyAction, nearbyPlacesAction } from "./actions";
import type { AvalancheResult } from "./avalanche-forecast";
import { otherMaps } from "./maps";
import "./maps.css";
import { MapsSlot } from "./maps-slot";

export interface MapsPlace {
  /** The address's point, to come back to after a sign-in. */
  input: LookupInput;
  coordinates: Coordinates;
  /** The name the page is headed with. */
  name: string;
  zone: string;
  /** Empty while the weather forecast, which says them, is failing. */
  countryCode: string;
  state: string;
}

interface Answers {
  zones: Promise<ZonesResult>;
  areas: Promise<AreasResult>;
}

// Both reject only with the redirect to sign-in, which must reach Next.js.
async function MapPart({
  answers,
  place,
  query,
  loadedAt,
}: {
  answers: Answers;
  place: MapsPlace;
  query: string;
  loadedAt: string;
}) {
  const [zones, areas] = await Promise.all([answers.zones, answers.areas]);
  return (
    <MapsSlot
      point={place.coordinates}
      name={place.name}
      zone={place.zone}
      query={query}
      loadedAt={loadedAt}
      zones={zones}
      areas={areas.ok ? areas.areas : []}
      lookup={lookUpNearbyAction.bind(null, place.input)}
      loadPlaces={nearbyPlacesAction.bind(null, place.input)}
      save={saveAreaAction}
    />
  );
}

function MapLinks({
  place,
  center,
}: {
  place: MapsPlace;
  center: { name: string; url: string } | null;
}) {
  return (
    <ul>
      {otherMaps(place, center).map(({ text, url }) => (
        <li key={url}>
          <a className="standalone-link" href={url} rel="noreferrer">
            {text}
          </a>
        </li>
      ))}
    </ul>
  );
}

async function WithCenter({
  place,
  avalanche,
}: {
  place: MapsPlace;
  avalanche: Promise<AvalancheResult | null>;
}) {
  const answer = await avalanche;
  const { name, url } = answer?.ok ? answer.forecast.center : { name: "", url: null };
  return <MapLinks place={place} center={url === null ? null : { name, url }} />;
}

export function MapsSection({
  answers,
  avalanche,
  place,
  query,
  loadedAt,
}: {
  answers: Answers;
  avalanche: Promise<AvalancheResult | null>;
  place: MapsPlace;
  query: string;
  /** When the page's data was loaded: a newer one makes the map ask again. */
  loadedAt: string;
}) {
  return (
    <section id="maps" className="maps" aria-labelledby="maps-heading">
      <h2 id="maps-heading">Maps</h2>
      <Suspense
        fallback={
          <p className="map-frame-loading quiet" role="status">
            Loading the map.
          </p>
        }
      >
        <MapPart answers={answers} place={place} query={query} loadedAt={loadedAt} />
      </Suspense>
      <div className="maps-other">
        <h3>Other maps</h3>
        <Suspense fallback={<MapLinks place={place} center={null} />}>
          <WithCenter place={place} avalanche={avalanche} />
        </Suspense>
      </div>
    </section>
  );
}

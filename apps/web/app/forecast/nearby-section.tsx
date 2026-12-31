// "Nearby stations and places" on the forecast page (MEDI-306, design.md: Nearby stations and
// places). Three parts, each streamed in on its own after the forecast: the station table, the small
// map and the place list, so a slow or failed answer holds up or hides only its own part. The map
// makes no request of its own but one place lookup for each press on an unnamed point.
import { Suspense } from "react";
import type { Coordinates, LookupInput } from "../../lib/coordinates";
import { tooManyRequestsText } from "../../lib/rate-limit";
import { saveAreaAction } from "../areas/actions";
import type { AreasResult } from "../areas/areas";
import type { ZonesResult } from "../areas/areas-map";
import { lookUpNearbyAction, stationDepthAction } from "./actions";
import {
  NO_PLACES,
  PLACES_FAILED,
  STATIONS_FAILED,
  missingStationsText,
  noStationsText,
  placeRows,
  stationRows,
  type NearbyPlacesResult,
  type NearbyStationsResult,
} from "./nearby";
import { HowToRead } from "./how-to-read";
import { NearbyMap, PlaceList, StationTable } from "./nearby-view";
import { PlacesCredit } from "./places-credit";

export interface NearbyAnswers {
  stations: Promise<NearbyStationsResult>;
  places: Promise<NearbyPlacesResult>;
  zones: Promise<ZonesResult>;
  areas: Promise<AreasResult>;
}

export interface NearbyPoint {
  /** The address's point, to come back to after a sign-in. */
  input: LookupInput;
  coordinates: Coordinates;
  /** The name the page is headed with. */
  name: string;
  /** The place's own elevation, whichever elevation the page shows. */
  elevationFeet: number;
  zone: string;
}

/** A part that didn't load: the wait past the rate limit, or its own sentence. */
function Failed({
  result,
  text,
}: {
  result: Exclude<NearbyStationsResult | NearbyPlacesResult, { ok: true }>;
  text: string;
}) {
  return (
    <p role="alert">{"failure" in result ? tooManyRequestsText(result.retryAfterSeconds) : text}</p>
  );
}

// The loaders reject only with the redirect to sign-in, which must reach Next.js.

async function MapPart({ answers, point }: { answers: NearbyAnswers; point: NearbyPoint }) {
  const [stations, places, zones, areas] = await Promise.all([
    answers.stations,
    answers.places,
    answers.zones,
    answers.areas,
  ]);
  return (
    <NearbyMap
      point={point.coordinates}
      name={point.name}
      stations={stations.ok ? stations.stations : []}
      places={places.ok ? places.places : []}
      areas={areas.ok ? areas.areas : []}
      zones={zones}
      lookup={lookUpNearbyAction.bind(null, point.input)}
      save={saveAreaAction}
    />
  );
}

async function StationsPart({
  answers,
  point,
  now,
}: {
  answers: NearbyAnswers;
  point: NearbyPoint;
  now: Date;
}) {
  const result = await answers.stations;
  if (!result.ok) return <Failed result={result} text={STATIONS_FAILED} />;
  if (result.stations.length === 0) return <p>{noStationsText(result)}</p>;
  const missing = missingStationsText(result);
  return (
    <>
      <HowToRead>
        <p>
          New snow is the rise in the measured depth, so settling and melting hide some of it. A
          dash means the station sent no value.
        </p>
      </HowToRead>
      <StationTable
        rows={stationRows(result.stations, now, point.zone)}
        pointElevationFeet={point.elevationFeet}
        loadDepth={stationDepthAction.bind(null, point.input)}
      />
      {missing ? <p className="note quiet">{missing}</p> : null}
      {result.attributions.map((text) => (
        <p key={text} className="note quiet">
          {text}
        </p>
      ))}
    </>
  );
}

async function PlacesPart({ answers }: { answers: NearbyAnswers }) {
  const [result, areas] = await Promise.all([answers.places, answers.areas]);
  if (!result.ok) return <Failed result={result} text={PLACES_FAILED} />;
  if (result.places.length === 0) return <p>{NO_PLACES}</p>;
  return (
    <>
      <PlaceList
        rows={placeRows(result.places, areas.ok ? areas.areas : [])}
        save={saveAreaAction}
      />
      <PlacesCredit />
    </>
  );
}

function Loading({ text }: { text: string }) {
  return (
    <p className="note quiet" role="status">
      {text}
    </p>
  );
}

export function NearbySection({
  answers,
  point,
  now,
}: {
  answers: NearbyAnswers;
  point: NearbyPoint;
  now: Date;
}) {
  return (
    <section id="nearby" className="nearby" aria-labelledby="nearby-heading">
      <h2 id="nearby-heading">Nearby stations and places</h2>
      <div className="nearby-part">
        <h3>Snow stations</h3>
        <Suspense fallback={<Loading text="Loading the nearby snow stations." />}>
          <StationsPart answers={answers} point={point} now={now} />
        </Suspense>
      </div>
      <Suspense
        fallback={
          <p className="map-frame-loading quiet" role="status">
            Loading the map.
          </p>
        }
      >
        <MapPart answers={answers} point={point} />
      </Suspense>
      <div className="nearby-part">
        <h3>Places</h3>
        <Suspense fallback={<Loading text="Loading the nearby places." />}>
          <PlacesPart answers={answers} />
        </Suspense>
      </div>
    </section>
  );
}

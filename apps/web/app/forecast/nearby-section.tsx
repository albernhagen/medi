// "Nearby stations and places" on the forecast page (MEDI-306, design.md: Nearby stations and
// places). Two parts, each streamed in on its own after the forecast: the station table and the place
// list, so a slow or failed answer holds up or hides only its own part. Their map is the Maps view
// (MEDI-811).
import { Suspense } from "react";
import type { LookupInput } from "../../lib/coordinates";
import { tooManyRequestsText } from "../../lib/rate-limit";
import { Measure } from "../../components/measure";
import type { UnitSystem } from "../../lib/units";
import { saveAreaAction } from "../areas/actions";
import type { AreasResult } from "../areas/areas";
import { stationDepthAction } from "./actions";
import {
  PLACES_FAILED,
  STATIONS_FAILED,
  missingStationsText,
  noPlacesText,
  noStationsText,
  placeRows,
  stationRows,
  type NearbyPlacesResult,
  type NearbyStationsResult,
} from "./nearby";
import { HowToRead } from "./how-to-read";
import { PlaceList, StationTable } from "./nearby-view";
import { PlacesCredit } from "./places-credit";
import { ViewLink } from "./view-link";

export interface NearbyAnswers {
  stations: Promise<NearbyStationsResult>;
  places: Promise<NearbyPlacesResult>;
  areas: Promise<AreasResult>;
}

export interface NearbyPoint {
  /** The address's point, to come back to after a sign-in. */
  input: LookupInput;
  /** The place's own elevation, whichever elevation the page shows. */
  elevationFeet: number;
  zone: string;
  /** What the account reads Medi in. */
  units?: UnitSystem;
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

async function StationsPart({ answers, point }: { answers: NearbyAnswers; point: NearbyPoint }) {
  const result = await answers.stations;
  if (!result.ok) return <Failed result={result} text={STATIONS_FAILED} />;
  if (result.stations.length === 0)
    return (
      <p>
        <Measure text={noStationsText(result, point.units)} />
      </p>
    );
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
        rows={stationRows(result.stations, point.zone, point.units)}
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

async function PlacesPart({ answers, point }: { answers: NearbyAnswers; point: NearbyPoint }) {
  const [result, areas] = await Promise.all([answers.places, answers.areas]);
  if (!result.ok) return <Failed result={result} text={PLACES_FAILED} />;
  if (result.places.length === 0)
    return (
      <p>
        <Measure text={noPlacesText(point.units)} />
      </p>
    );
  return (
    <>
      <PlaceList
        rows={placeRows(result.places, areas.ok ? areas.areas : [], point.units)}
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
  query,
}: {
  answers: NearbyAnswers;
  point: NearbyPoint;
  /** The address's query, which the link to the map keeps. */
  query: string;
}) {
  return (
    <section id="nearby" className="nearby" aria-labelledby="nearby-heading">
      <h2 id="nearby-heading">Nearby stations and places</h2>
      <div className="nearby-part">
        <h3>Snow stations</h3>
        <Suspense fallback={<Loading text="Loading the nearby snow stations." />}>
          <StationsPart answers={answers} point={point} />
        </Suspense>
      </div>
      <p className="link-line">
        <ViewLink query={query} view="maps" section="maps">
          Stations and places on a map, with the snow depth
        </ViewLink>
      </p>
      <div className="nearby-part">
        <h3>Places</h3>
        <Suspense fallback={<Loading text="Loading the nearby places." />}>
          <PlacesPart answers={answers} point={point} />
        </Suspense>
      </div>
    </section>
  );
}

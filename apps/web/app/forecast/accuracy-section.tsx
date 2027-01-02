// The forecast accuracy section (MEDI-346): a table of how each weather model's water forecast has
// compared with the nearest SNOTEL or British Columbia snow station (MEDI-373) over the last 60 days. The page streams it in on its
// own: the forecast shows while it loads, and a failure shows here only. Server-rendered.
import { Suspense, type ReactNode } from "react";
import { Measure } from "../../components/measure";
import { tooManyRequestsText } from "../../lib/rate-limit";
import { distance, UNIT_SYSTEM, type UnitSystem } from "../../lib/units";
import {
  ACCURACY_PERIOD_DAYS,
  MIN_SCORED_DAYS,
  accuracyView,
  type AccuracyResult,
  type AccuracyView,
} from "./forecast-accuracy";
import { HowToRead } from "./how-to-read";
import { MAX_STATION_MILES } from "./measured-depth";
import { WATER_LABEL, waterNote } from "./snow-math";

const HEADING_ID = "forecast-accuracy-heading";

export function AccuracyFrame({ children }: { children: ReactNode }) {
  return (
    <section id="forecast-accuracy" className="forecast-accuracy" aria-labelledby={HEADING_ID}>
      <h2 id={HEADING_ID}>Forecast accuracy</h2>
      {children}
    </section>
  );
}

function notEnoughData(station: string): string {
  return `${station} doesn't have enough data yet to score the models. Medi needs at least ${MIN_SCORED_DAYS} days with both a forecast and a reading in the last ${ACCURACY_PERIOD_DAYS} days.`;
}

export function AccuracyTable({
  view,
  units = UNIT_SYSTEM,
}: {
  view: AccuracyView;
  /** What the view was written in. */
  units?: UnitSystem;
}) {
  if (view.kind === "not_enough_data") {
    return (
      <AccuracyFrame>
        <p>{notEnoughData(view.station)}</p>
      </AccuracyFrame>
    );
  }
  return (
    <AccuracyFrame>
      <HowToRead>
        <p>
          Each day, Medi compares every model&apos;s water forecast for this point (rain and melted
          snow) with the water the station measured. The typical miss is the average gap a day, so
          smaller is better; the lean says whether a model tends to forecast too much or too little.{" "}
          {waterNote(units)}
        </p>
      </HowToRead>
      <p className="note quiet">
        {view.station}, <Measure text={view.where} />, from {view.period}.{" "}
        <a className="standalone-link" href={view.url} rel="noreferrer">
          Station page
        </a>
      </p>
      {view.attribution ? <p className="note quiet">{view.attribution}</p> : null}
      <table className="snow-table accuracy-table">
        <caption className="visually-hidden">
          {WATER_LABEL} forecast against {view.station}, {view.period}, smallest typical miss first
        </caption>
        <thead>
          <tr>
            <th scope="col">Model</th>
            <th scope="col">Typical miss a day</th>
            <th scope="col">Lean</th>
            <th scope="col">Days</th>
          </tr>
        </thead>
        <tbody>
          {view.rows.map((row) => (
            <tr key={row.id}>
              <th scope="row">{row.name}</th>
              <td>
                <Measure text={row.miss} />
              </td>
              <td>
                <Measure text={row.lean} />
              </td>
              <td>{row.days}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </AccuracyFrame>
  );
}

/** The section once the API has answered: the table, why there is none, or nothing. */
export async function LiveAccuracy({
  result,
  pointElevationFeet,
  units = UNIT_SYSTEM,
}: {
  result: Promise<AccuracyResult | null>;
  pointElevationFeet: number;
  units?: UnitSystem;
}) {
  // loadAccuracy rejects only with the redirect to sign-in, which must reach Next.js.
  const answer = await result;
  if (answer === null) return null;
  if (!answer.ok) {
    switch (answer.failure) {
      case "no_station":
        return (
          <AccuracyFrame>
            <p>
              No snow station is within <Measure text={distance(MAX_STATION_MILES, units)} /> of
              this point, so Medi has no measured water to compare the models against.
            </p>
          </AccuracyFrame>
        );
      case "not_enough_data":
        return (
          <AccuracyFrame>
            <p>{notEnoughData("The nearest snow station")}</p>
          </AccuracyFrame>
        );
      case "not_covered":
        return (
          <AccuracyFrame>
            <p>
              Alberta is not covered yet: Medi has no Alberta snow station data it can read, so it
              can&apos;t score the models here.
            </p>
          </AccuracyFrame>
        );
      case "unavailable":
        return (
          <AccuracyFrame>
            <p role="alert">The forecast accuracy didn&apos;t load. Try again in a few minutes.</p>
          </AccuracyFrame>
        );
      case "rate_limited":
        return (
          <AccuracyFrame>
            <p role="alert">{tooManyRequestsText(answer.retryAfterSeconds)}</p>
          </AccuracyFrame>
        );
    }
  }
  return (
    <AccuracyTable view={accuracyView(answer.accuracy, pointElevationFeet, units)} units={units} />
  );
}

/** The section, streamed in apart from the rest of the page, with a loading line while it waits. */
export function AccuracySlot({
  result,
  pointElevationFeet,
  units = UNIT_SYSTEM,
}: {
  result: Promise<AccuracyResult | null>;
  pointElevationFeet: number;
  units?: UnitSystem;
}) {
  return (
    <Suspense
      fallback={
        <AccuracyFrame>
          <p className="note quiet" role="status">
            Loading the forecast accuracy.
          </p>
        </AccuracyFrame>
      }
    >
      <LiveAccuracy result={result} pointElevationFeet={pointElevationFeet} units={units} />
    </Suspense>
  );
}

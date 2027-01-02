// The season snowpack (MEDI-476, design.md: Snowpack this season): Overview's line and the section,
// both from one GET /snow/season answer. Each streams in on its own: the forecast shows
// while it loads, and a failure shows in the section only.
import { Suspense, type ReactNode } from "react";
import { Measure } from "../../components/measure";
import { tooManyRequestsText } from "../../lib/rate-limit";
import { distance, UNIT_SYSTEM, type UnitSystem } from "../../lib/units";
import { HowToRead } from "./how-to-read";
import type { NearbyStationsResult } from "./nearby";
import {
  SEASON_MAX_STATION_MILES,
  seasonSnowpackView,
  snowpackLine,
  type ApiSnowSeason,
  type SnowSeasonResult,
} from "./season-snowpack";
import { SeasonSnowpackChart } from "./season-snowpack-chart";
import { settledWaterNote } from "./snow-math";
import { ViewLink } from "./view-link";

const HEADING_ID = "season-snowpack-heading";

function SeasonFrame({ children }: { children: ReactNode }) {
  return (
    <section id="season-snowpack" className="season-snowpack" aria-labelledby={HEADING_ID}>
      <h2 id={HEADING_ID}>Snowpack this season</h2>
      {children}
    </section>
  );
}

function SeasonSnowpack({
  season,
  pointElevationFeet,
  units,
}: {
  season: ApiSnowSeason;
  pointElevationFeet: number;
  units: UnitSystem;
}) {
  const view = seasonSnowpackView(season, pointElevationFeet, units);
  return (
    <SeasonFrame>
      <HowToRead>
        <p>
          {view.normal} These figures are the water held in the snow, not its depth.{" "}
          {settledWaterNote(units)}
        </p>
      </HowToRead>
      <div className="depth-latest">
        <p className="large-reading">{view.lead}</p>
        <p>
          <Measure text={view.water} />
        </p>
        {view.peak ? (
          <p>
            <Measure text={view.peak} />
          </p>
        ) : null}
      </div>
      <p className="note quiet">
        {view.station}, <Measure text={view.where} />.{" "}
        <a className="standalone-link" href={view.url} rel="noreferrer">
          Station page
        </a>
      </p>
      {/* The key starts a new chart for a new station, so it never keeps the last one's choices. */}
      <SeasonSnowpackChart
        key={`${season.station.id}:${season.season}`}
        chart={view.chart}
        station={view.station}
      />
    </SeasonFrame>
  );
}

async function LiveSeasonSnowpack({
  result,
  pointElevationFeet,
  units,
}: {
  result: Promise<SnowSeasonResult | null>;
  pointElevationFeet: number;
  units: UnitSystem;
}) {
  // loadSnowSeason rejects only with the redirect to sign-in, which must reach Next.js.
  const answer = await result;
  if (answer === null) return null;
  if (answer.ok) {
    return (
      <SeasonSnowpack
        season={answer.season}
        pointElevationFeet={pointElevationFeet}
        units={units}
      />
    );
  }
  return (
    <SeasonFrame>
      {answer.failure === "no_station" ? (
        <p>
          No snow station within <Measure text={distance(SEASON_MAX_STATION_MILES, units)} /> of
          this point has a recent reading and a normal to compare it with, so Medi has no season
          snowpack here.
        </p>
      ) : answer.failure === "rate_limited" ? (
        <p role="alert">{tooManyRequestsText(answer.retryAfterSeconds)}</p>
      ) : (
        <p role="alert">
          This season&apos;s snowpack didn&apos;t load from the snow stations. Try again in a few
          minutes.
        </p>
      )}
    </SeasonFrame>
  );
}

/** The section, streamed in apart from the rest of the page, with a loading line while it waits. */
export function SeasonSnowpackSlot({
  result,
  pointElevationFeet,
  units = UNIT_SYSTEM,
}: {
  result: Promise<SnowSeasonResult | null>;
  pointElevationFeet: number;
  /** What the account reads Medi in. */
  units?: UnitSystem;
}) {
  return (
    <Suspense
      fallback={
        <SeasonFrame>
          <p className="note quiet" role="status">
            Loading this season&apos;s snowpack.
          </p>
        </SeasonFrame>
      }
    >
      <LiveSeasonSnowpack result={result} pointElevationFeet={pointElevationFeet} units={units} />
    </Suspense>
  );
}

interface LineProps {
  result: Promise<SnowSeasonResult | null>;
  /** The page's nearby stations, or null when it doesn't ask for them: they are counted. */
  stations: Promise<NearbyStationsResult> | null;
  /** The address's query: the line links to the section, in its Snowpack view (MEDI-706). */
  query: string;
}

async function LiveSnowpackLine({ result, stations, query }: LineProps) {
  const [answer, nearby] = await Promise.all([result, stations]);
  const line = answer?.ok ? snowpackLine(answer.season) : null;
  if (!line) return null;
  const count = nearby?.ok ? nearby.stations.length : 0;
  return (
    <div className="forecast-wrap">
      <p className="link-line">
        <ViewLink query={query} view="snowpack" section="season-snowpack">
          {line}
        </ViewLink>
        {count > 0 ? (
          <span className="quiet">
            {`, ${count} snow ${count === 1 ? "station" : "stations"} nearby`}
          </span>
        ) : null}
      </p>
    </div>
  );
}

/** The line at the end of Overview: nothing while it waits, when too early, or when there is no answer. */
export function SnowpackLineSlot(props: LineProps) {
  return (
    <Suspense fallback={null}>
      <LiveSnowpackLine {...props} />
    </Suspense>
  );
}

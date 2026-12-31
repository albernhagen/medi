// The season snowpack (MEDI-476, design.md: Snowpack this season): the line near the top and the
// section, both from one GET /snow/season answer. Each streams in on its own: the forecast shows
// while it loads, and a failure shows in the section only.
import { Suspense, type ReactNode } from "react";
import { Measure } from "../../components/measure";
import { tooManyRequestsText } from "../../lib/rate-limit";
import {
  SEASON_MAX_STATION_MILES,
  seasonSnowpackView,
  snowpackLine,
  type ApiSnowSeason,
  type SnowSeasonResult,
} from "./season-snowpack";
import { SeasonSnowpackChart } from "./season-snowpack-chart";
import { SETTLED_WATER_NOTE } from "./snow-math";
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
}: {
  season: ApiSnowSeason;
  pointElevationFeet: number;
}) {
  const view = seasonSnowpackView(season, pointElevationFeet);
  return (
    <SeasonFrame>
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
        {view.station}, {view.where}. {view.normal} These figures are the water held in the snow,
        not its depth. {SETTLED_WATER_NOTE}{" "}
        <a href={view.url} rel="noreferrer">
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
}: {
  result: Promise<SnowSeasonResult | null>;
  pointElevationFeet: number;
}) {
  // loadSnowSeason rejects only with the redirect to sign-in, which must reach Next.js.
  const answer = await result;
  if (answer === null) return null;
  if (answer.ok) {
    return <SeasonSnowpack season={answer.season} pointElevationFeet={pointElevationFeet} />;
  }
  return (
    <SeasonFrame>
      {answer.failure === "no_station" ? (
        <p>
          No snow station within {SEASON_MAX_STATION_MILES} miles of this point has a recent reading
          and a normal to compare it with, so Medi has no season snowpack here.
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
}: {
  result: Promise<SnowSeasonResult | null>;
  pointElevationFeet: number;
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
      <LiveSeasonSnowpack result={result} pointElevationFeet={pointElevationFeet} />
    </Suspense>
  );
}

interface LineProps {
  result: Promise<SnowSeasonResult | null>;
  /** The address's query: the line links to the section, in its Snowpack view (MEDI-706). */
  query: string;
}

async function LiveSnowpackLine({ result, query }: LineProps) {
  const answer = await result;
  const line = answer?.ok ? snowpackLine(answer.season) : null;
  if (!line) return null;
  return (
    <div className="forecast-wrap">
      <p className="snowpack-line">
        <ViewLink query={query} view="snowpack" section="season-snowpack">
          {line.link}
        </ViewLink>
        {line.rest}
      </p>
    </div>
  );
}

/** The line under "Right now": nothing while it waits, when too early, or when there is no answer. */
export function SnowpackLineSlot(props: LineProps) {
  return (
    <Suspense fallback={null}>
      <LiveSnowpackLine {...props} />
    </Suspense>
  );
}

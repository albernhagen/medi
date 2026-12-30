// The measured snow depth section (MEDI-192, design.md: Measured snow depth): the newest reading
// at the nearest SNOTEL station, its change over a week, the station, and a 30-day chart. The page
// streams it in on its own: the forecast shows while it loads, and a failure shows here only.
// Server-rendered: the chart is plain SVG that stretches sideways, with its text in HTML so it
// never shrinks.
import { Suspense, type ReactNode } from "react";
import { Measure } from "../../components/measure";
import { tooManyRequestsText } from "../../lib/rate-limit";
import { spokenLengths } from "../../lib/units";
import {
  MAX_STATION_MILES,
  measuredDepthView,
  type DepthChartView,
  type MeasuredDepthView,
  type SnowDepthResult,
} from "./measured-depth";

const HEADING_ID = "measured-depth-heading";

export function MeasuredDepthFrame({ children }: { children: ReactNode }) {
  return (
    <section id="measured-depth" className="measured-depth" aria-labelledby={HEADING_ID}>
      <h2 id={HEADING_ID}>Measured snow depth</h2>
      {children}
    </section>
  );
}

/** Bars from 0 to each day's depth; a missing day has no bar, so it is a gap, never 0. */
function DepthChart({ chart }: { chart: DepthChartView }) {
  return (
    <div className="depth-chart" aria-hidden="true">
      <div className="depth-plot" style={{ height: chart.height }}>
        <svg
          width="100%"
          height={chart.height}
          viewBox={`0 0 ${chart.width} ${chart.height}`}
          preserveAspectRatio="none"
        >
          {chart.grid.map((line) => (
            <line
              key={line.label}
              className="grid"
              x1={0}
              x2={chart.width}
              y1={line.y}
              y2={line.y}
              vectorEffect="non-scaling-stroke"
            />
          ))}
          {chart.bars.map((bar) => (
            <rect
              key={bar.x}
              className="solid"
              x={bar.x}
              width={bar.width}
              y={bar.y}
              height={Math.max(0, chart.bottom - bar.y)}
            />
          ))}
          {/* The 0 line runs under days with a reading only, so a 0 in reading still shows. */}
          {chart.bars.map((bar) => (
            <line
              key={`base-${bar.x}`}
              className="depth-base"
              x1={bar.x}
              x2={bar.x + bar.width}
              y1={chart.bottom}
              y2={chart.bottom}
              vectorEffect="non-scaling-stroke"
            />
          ))}
        </svg>
        {chart.grid.map((line) => (
          <span key={line.label} className="depth-tick" style={{ top: line.y - 10 }}>
            {line.label}
          </span>
        ))}
      </div>
      <div className="depth-dates">
        {chart.dates.map((date) => (
          <span key={date.text} className="depth-date" style={{ left: `${date.left}%` }}>
            {date.text}
          </span>
        ))}
      </div>
    </div>
  );
}

export function MeasuredDepth({ view }: { view: MeasuredDepthView }) {
  return (
    <MeasuredDepthFrame>
      {view.latest ? (
        <div className="depth-latest">
          <p className="large-reading">
            <Measure text={`${view.latest.depth} on ${view.latest.day}`} />
          </p>
          {view.change ? (
            <p>
              <Measure text={view.change} />
            </p>
          ) : null}
        </div>
      ) : (
        <p>The station has no reading in the last 30 days.</p>
      )}
      <p className="note quiet">
        {view.station}, {view.where}. Depth at this point can differ with elevation, wind and
        aspect.{" "}
        <a href={view.url} rel="noreferrer">
          Station page
        </a>
      </p>
      {view.chart ? (
        <div className="depth-field">
          <DepthChart chart={view.chart} />
          {/* Hidden by a wrapper: a table ignores a 1 px width and would scroll a phone sideways. */}
          <div className="visually-hidden">
            <table>
              <caption>Snow depth by day at {view.station}, oldest first</caption>
              <thead>
                <tr>
                  <th scope="col">Day</th>
                  <th scope="col">Depth</th>
                </tr>
              </thead>
              <tbody>
                {view.rows.map((row) => (
                  <tr key={row.day}>
                    <th scope="row">{row.day}</th>
                    {/* Only screen readers see this table, so the unit is in words. */}
                    <td>{spokenLengths(row.depth)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      ) : null}
    </MeasuredDepthFrame>
  );
}

/** The section once the API has answered: the depth, why there is none, or nothing. */
export async function LiveMeasuredDepth({
  result,
  pointElevationFeet,
}: {
  result: Promise<SnowDepthResult | null>;
  pointElevationFeet: number;
}) {
  // loadSnowDepth rejects only with the redirect to sign-in, which must reach Next.js.
  const answer = await result;
  if (answer === null) return null;
  if (!answer.ok) {
    return (
      <MeasuredDepthFrame>
        {answer.failure === "no_station" ? (
          <p>
            No SNOTEL snow station is within {MAX_STATION_MILES} miles of this point, so Medi has no
            measured depth here.
          </p>
        ) : answer.failure === "rate_limited" ? (
          <p role="alert">{tooManyRequestsText(answer.retryAfterSeconds)}</p>
        ) : (
          <p role="alert">
            The measured snow depth didn&apos;t load from SNOTEL. Try again in a few minutes.
          </p>
        )}
      </MeasuredDepthFrame>
    );
  }
  return <MeasuredDepth view={measuredDepthView(answer.depth, pointElevationFeet)} />;
}

/** The section, streamed in apart from the rest of the page, with a loading line while it waits. */
export function MeasuredDepthSlot({
  result,
  pointElevationFeet,
}: {
  result: Promise<SnowDepthResult | null>;
  pointElevationFeet: number;
}) {
  return (
    <Suspense
      fallback={
        <MeasuredDepthFrame>
          <p className="note quiet" role="status">
            Loading the measured snow depth from SNOTEL.
          </p>
        </MeasuredDepthFrame>
      }
    >
      <LiveMeasuredDepth result={result} pointElevationFeet={pointElevationFeet} />
    </Suspense>
  );
}

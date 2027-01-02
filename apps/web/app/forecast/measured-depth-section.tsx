// A snow station's last 30 days (MEDI-192, design.md: Nearby stations and places): the newest
// reading, its change over a week, the station, and a chart. It opens under the station's row in the
// station table (MEDI-306, nearby-view.tsx). The chart is plain SVG that stretches sideways, with
// its text in HTML so it never shrinks.
import { Measure } from "../../components/measure";
import { spokenLengths } from "../../lib/units";
import type { DepthChartView, MeasuredDepthView } from "./measured-depth";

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
    <div className="measured-depth">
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
        {view.station}, <Measure text={view.where} />. Depth at this point can differ with
        elevation, wind and aspect.{" "}
        <a className="standalone-link" href={view.url} rel="noreferrer">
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
    </div>
  );
}

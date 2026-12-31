"use client";
// The season chart (MEDI-476, design.md: Snowpack this season): this winter's water against the
// normal and past winters, a past season to compare, and a date to read. Every season is already
// in the props, so choosing one makes no request. Plain SVG that stretches to its box, with its
// text in HTML so it never shrinks.
import { useId, useMemo, useState, type CSSProperties, type PointerEvent } from "react";
import { Measure } from "../../components/measure";
import { spokenLengths } from "../../lib/units";
import { usePlotPointer } from "./plot-pointer";
import {
  pastSeasonPath,
  readingOn,
  SEASON_CHART_HEIGHT,
  seasonY,
  spokenReading,
  type SeasonChart,
} from "./season-snowpack";
import { hourAt, sliderBox } from "./stake";

/** The slider thumb's width in px. */
const THUMB = 24;

type Mark = "water" | "normal" | "past" | "middle" | "range";

/** A sample of a mark as the chart draws it, for the key and the reading. */
function Sample({ mark }: { mark: Mark }) {
  const band = mark === "middle" || mark === "range";
  return (
    <svg className="season-sample" width={32} height={14} aria-hidden="true">
      {band ? <rect className="season-range" width={32} height={14} /> : null}
      {mark === "middle" ? <rect className="season-range" width={32} height={14} /> : null}
      {band ? null : <line className={`season-${mark}`} x1={2} x2={30} y1={7} y2={7} />}
    </svg>
  );
}

/**
 * The chart and its state: the date it reads, and the season compared, none at first. Until the
 * reader picks a date it is the latest one with a reading, which moves on when the page's data is
 * loaded again (MEDI-647).
 */
export function SeasonSnowpackChart({ chart, station }: { chart: SeasonChart; station: string }) {
  const [picked, setDay] = useState<number | null>(null);
  const [chosen, setChosen] = useState("");
  return (
    <SeasonChartView
      chart={chart}
      station={station}
      day={picked ?? chart.latest ?? 0}
      chosen={chosen}
      onDay={setDay}
      onChoose={setChosen}
    />
  );
}

/** What the chart shows for one date and one choice, apart from the state so tests can render it. */
export function SeasonChartView({
  chart,
  station,
  day,
  chosen,
  onDay,
  onChoose,
}: {
  chart: SeasonChart;
  station: string;
  /** Days from October 1. */
  day: number;
  /** The compared season's year, or "" for none. */
  chosen: string;
  onDay: (day: number) => void;
  onChoose: (season: string) => void;
}) {
  const selectId = useId();
  const sliderId = useId();
  const past = chart.past.find((p) => String(p.season) === chosen) ?? null;
  const pastPath = useMemo(() => (past ? pastSeasonPath(chart, past) : ""), [chart, past]);
  const pointer = usePlotPointer((e: PointerEvent<HTMLDivElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    onDay(hourAt(e.clientX - rect.left, rect.width, count));
  });

  const count = chart.water.length;
  const left = (d: number) => `${(d / count) * 100}%`;
  const top = (y: number) => `${(y / SEASON_CHART_HEIGHT) * 100}%`;
  const reading = readingOn(chart, day, past);
  const { paths, latest } = chart;
  const latestWater = latest === null ? null : (chart.water[latest] ?? null);
  // The slider's box in percent of the chart, so its thumb sits on the marker at every width.
  const track = sliderBox(100, count, 0);

  const key: { mark: Mark; words: string; shown: boolean }[] = [
    { mark: "water", words: `This season, ${chart.label}`, shown: paths.water !== "" },
    { mark: "normal", words: "Normal", shown: paths.normal !== "" },
    { mark: "past", words: past?.label ?? "", shown: past !== null },
    { mark: "middle", words: "Middle 8 in 10 past seasons", shown: paths.middle !== "" },
    { mark: "range", words: "Lowest to highest past season", shown: paths.range !== "" },
  ];

  return (
    <div className="season-field">
      {chart.past.length > 0 ? (
        <div className="season-compare">
          <label htmlFor={selectId}>Compare a season</label>
          <select
            id={selectId}
            className="ensemble-select"
            value={past ? chosen : ""}
            onChange={(e) => onChoose(e.currentTarget.value)}
          >
            <option value="">None</option>
            {chart.past.map((p) => (
              <option key={p.season} value={p.season}>
                {p.name}
              </option>
            ))}
          </select>
        </div>
      ) : null}

      <div className="season-reading">
        <p className="stake-value">{reading.date}</p>
        <dl>
          <div>
            <dt>
              <Sample mark="water" /> This season
            </dt>
            <dd>
              <Measure text={reading.water} />
            </dd>
          </div>
          <div>
            <dt>
              <Sample mark="normal" /> Normal
            </dt>
            <dd>
              <Measure text={reading.normal} />
            </dd>
          </div>
          {past && reading.past ? (
            <div>
              <dt>
                <Sample mark="past" /> {past.label}
              </dt>
              <dd>
                <Measure text={reading.past} />
              </dd>
            </div>
          ) : null}
          {reading.percent ? (
            <div>
              <dt>Percent of normal</dt>
              <dd>{reading.percent}</dd>
            </div>
          ) : null}
        </dl>
      </div>

      <div className="season-chart">
        <div className="season-plot" aria-hidden="true" {...pointer}>
          <svg
            width="100%"
            height="100%"
            viewBox={`0 0 ${count} ${SEASON_CHART_HEIGHT}`}
            preserveAspectRatio="none"
          >
            <path className="season-range" d={paths.range} />
            <path className="season-range" d={paths.middle} />
            {chart.grid.map((line) => (
              <line
                key={line.label}
                className="grid"
                x1={0}
                x2={count}
                y1={line.y}
                y2={line.y}
                vectorEffect="non-scaling-stroke"
              />
            ))}
            {past ? (
              <path className="season-past" d={pastPath} vectorEffect="non-scaling-stroke" />
            ) : null}
            <path className="season-normal" d={paths.normal} vectorEffect="non-scaling-stroke" />
            <path className="season-water" d={paths.water} vectorEffect="non-scaling-stroke" />
          </svg>
          {chart.grid.map((line) => (
            <span key={line.label} className="depth-tick season-tick" style={{ top: top(line.y) }}>
              {line.label}
            </span>
          ))}
          <span className="season-marker" style={{ left: left(day) }} />
          {latest !== null && latestWater !== null ? (
            <span
              className="season-dot"
              style={{ left: left(latest), top: top(seasonY(chart.top, latestWater)) }}
            />
          ) : null}
        </div>
        <div className="season-months" aria-hidden="true">
          {chart.months.map((month) => (
            <span key={month.day} style={{ left: left(month.day) }}>
              {month.text}
            </span>
          ))}
        </div>
        <label className="visually-hidden" htmlFor={sliderId}>
          Date on the season chart
        </label>
        <input
          id={sliderId}
          className="stake-slider"
          type="range"
          min={0}
          max={count - 1}
          step={1}
          value={day}
          aria-valuetext={spokenReading(reading, past)}
          onChange={(e) => onDay(Number(e.currentTarget.value))}
          style={
            {
              marginLeft: -THUMB / 2,
              width: `calc(${track.width}% + ${THUMB}px)`,
              "--thumb": `${THUMB}px`,
            } as CSSProperties
          }
        />
      </div>

      {chart.newest ? (
        <p className="field-quiet">
          Newest value from <time dateTime={chart.newest.iso}>{chart.newest.text}</time>.
        </p>
      ) : null}

      {/* It names the drawing's marks, which screen readers skip. */}
      <ul className="season-key" aria-hidden="true">
        {key
          .filter((k) => k.shown)
          .map((k) => (
            <li key={k.mark}>
              <Sample mark={k.mark} />
              {k.words}
            </li>
          ))}
      </ul>

      {/* Hidden by a wrapper: a table ignores a 1 px width and would scroll a phone sideways. */}
      <div className="visually-hidden">
        <table>
          <caption>Water in the snow on the 1st of each month at {station}</caption>
          <thead>
            <tr>
              <th scope="col">Date</th>
              <th scope="col">This season, {chart.label}</th>
              <th scope="col">Normal</th>
              <th scope="col">Percent of normal</th>
              {past ? <th scope="col">{past.label}</th> : null}
            </tr>
          </thead>
          <tbody>
            {chart.months.map((month) => {
              const row = readingOn(chart, month.day, past);
              return (
                <tr key={month.day}>
                  <th scope="row">{row.date}</th>
                  <td>{spokenLengths(row.water)}</td>
                  <td>{spokenLengths(row.normal)}</td>
                  <td>{row.percent ?? "None"}</td>
                  {past ? <td>{spokenLengths(row.past ?? "")}</td> : null}
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </div>
  );
}

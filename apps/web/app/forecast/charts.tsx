"use client";

// Forecast charts, drawn as plain SVG at the column's real pixel width so text stays 13 px at
// every screen size (design.md: chart labels never smaller than 13 px, nothing scrolls sideways).

import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import {
  bandPath,
  compassWord,
  linearScale,
  linePath,
  markStep,
  niceDomain,
  spreadLabels,
  type LinearScale,
} from "./chart-geometry";
import {
  inches,
  isNoSnow,
  type HourlyForecast,
  type ModelSeries,
  type SnowDay,
  type Spread,
  type Value,
} from "./forecast";

/** Width before the browser measures: the 360 px phone less its 16 px side padding. */
export const PHONE_COLUMN_WIDTH = 328;
const LABEL_LINE = 16;
const AXIS_WIDTH = 48;
const END_LABEL_WIDTH = 88;

function useColumnWidth() {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(PHONE_COLUMN_WIDTH);
  useEffect(() => {
    const element = ref.current;
    if (!element || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(([entry]) => {
      if (entry) setWidth(Math.max(240, Math.floor(entry.contentRect.width)));
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, []);
  return { ref, width };
}

const NAMED = (models: ModelSeries[]) => models.filter((m) => m.key !== "other");

// --- Snow by day ---

const DOT = 10;
const BAR_WIDTH = 4 * DOT + 3 * 2 + 4;
const BAR_HEIGHT = 120;

export function SnowByDay({ days }: { days: SnowDay[] }) {
  const top = Math.max(0.1, ...days.map((d) => d.snow?.high ?? 0));
  const y = linearScale([0, top], [BAR_HEIGHT - DOT / 2, DOT / 2]);
  return (
    <figure className="chart snow-days">
      <ol className="snow-days-grid">
        {days.map((day) => (
          <li key={day.date}>
            <p className="snow-day-name">
              <span className="long">{day.dayName}</span>
              <span className="short" aria-hidden="true">
                {day.dayName.slice(0, 3)}
              </span>
            </p>
            {isNoSnow(day.snow) ? (
              <>
                <p className="note quiet">{day.snow === null ? "No data" : "No snow"}</p>
                <div className="snow-day-bar" />
              </>
            ) : (
              <>
                <p className="note">
                  {inches(day.snow!.low)} to {inches(day.snow!.high)} in
                </p>
                <svg
                  className="snow-day-bar"
                  width={BAR_WIDTH}
                  height={BAR_HEIGHT}
                  viewBox={`0 0 ${BAR_WIDTH} ${BAR_HEIGHT}`}
                  aria-hidden="true"
                >
                  <rect
                    className="range"
                    x={0}
                    width={BAR_WIDTH}
                    y={y(day.snow!.high) - DOT / 2}
                    height={y(day.snow!.low) - y(day.snow!.high) + DOT}
                    rx={BAR_WIDTH / 2}
                  />
                  {day.byModel
                    .filter((b) => b.model.key !== "other")
                    .map((b, index) =>
                      b.total === null ? null : (
                        <circle
                          key={b.model.id}
                          className={`dot model-${b.model.key}`}
                          cx={2 + DOT / 2 + index * (DOT + 2)}
                          cy={y(b.total)}
                          r={DOT / 2}
                        />
                      ),
                    )}
                </svg>
              </>
            )}
            <p className="note tabular">
              High {formatTemp(day.highF)}
              <br />
              Low {formatTemp(day.lowF)}
            </p>
          </li>
        ))}
      </ol>
      <ModelKey />
      {/* A table grows to fit its cells even at 1 px, so the wrapper does the hiding. */}
      <div className="visually-hidden">
        <table>
          <caption>Snow by day, in inches, low, middle and high across models</caption>
          <thead>
            <tr>
              <th scope="col">Day</th>
              <th scope="col">Low</th>
              <th scope="col">Middle</th>
              <th scope="col">High</th>
              <th scope="col">High and low °F</th>
            </tr>
          </thead>
          <tbody>
            {days.map((day) => (
              <tr key={day.date}>
                <th scope="row">{day.dayName}</th>
                <td>{day.snow ? inches(day.snow.low) : "No data"}</td>
                <td>{day.snow ? inches(day.snow.middle) : "No data"}</td>
                <td>{day.snow ? inches(day.snow.high) : "No data"}</td>
                <td>
                  {formatTemp(day.highF)} and {formatTemp(day.lowF)}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </figure>
  );
}

function formatTemp(value: Value): string {
  return value === null ? "no data" : `${Math.round(value)}°F`;
}

function ModelKey({ others = false }: { others?: boolean }) {
  return (
    <ul className="model-key note" aria-label="Models">
      {(["nbm", "ecmwf", "gem", "gfs"] as const).map((key) => (
        <li key={key}>
          <span className={`swatch model-${key}`} aria-hidden="true" />
          {key.toUpperCase()}
        </li>
      ))}
      {others ? (
        <li>
          <span className="swatch model-other" aria-hidden="true" />
          Other models
        </li>
      ) : null}
    </ul>
  );
}

// --- Hourly panels ---

interface Frame {
  width: number;
  x: (hour: number) => number;
  left: number;
  right: number;
}

function frameFor(width: number, hours: number): Frame {
  const left = AXIS_WIDTH;
  const right = width - END_LABEL_WIDTH;
  const scale = linearScale([0, Math.max(1, hours - 1)], [left, right]);
  return { width, x: scale, left, right };
}

function YAxis({
  frame,
  y,
  ticks,
  unit,
}: {
  frame: Frame;
  y: LinearScale;
  ticks: number[];
  unit: string;
}) {
  return (
    <g>
      {ticks.map((t, i) => (
        <g key={t}>
          <line className="grid" x1={frame.left} x2={frame.right} y1={y(t)} y2={y(t)} />
          <text className="axis tabular" x={frame.left - 4} y={y(t) + 4} textAnchor="end">
            {i === ticks.length - 1 ? `${t} ${unit}` : t}
          </text>
        </g>
      ))}
    </g>
  );
}

function DayLines({
  frame,
  times,
  top,
  bottom,
}: {
  frame: Frame;
  times: string[];
  top: number;
  bottom: number;
}) {
  return (
    <g>
      {times.map((time, i) =>
        time.endsWith("T00:00") && i > 0 ? (
          <line key={time} className="grid" x1={frame.x(i)} x2={frame.x(i)} y1={top} y2={bottom} />
        ) : null,
      )}
    </g>
  );
}

interface EndLabel {
  key: string;
  modelKey: string;
  text: string;
  y: number;
  lineEnd: [number, number];
}

function EndLabels({
  labels,
  frame,
  top,
  bottom,
}: {
  labels: EndLabel[];
  frame: Frame;
  top: number;
  bottom: number;
}) {
  const placed = spreadLabels(
    labels.map((l) => l.y),
    LABEL_LINE,
    top + 6,
    bottom - 2,
  );
  return (
    <g>
      {labels.map((label, i) => {
        const y = placed[i]!;
        const labelX = frame.right + 10;
        return (
          <g key={label.key}>
            <line
              className="connector"
              x1={label.lineEnd[0] + 2}
              y1={label.lineEnd[1]}
              x2={labelX - 2}
              y2={y}
            />
            <text className={`end-label label-${label.modelKey}`} x={labelX} y={y + 4}>
              {label.text}
            </text>
          </g>
        );
      })}
    </g>
  );
}

function lastPresent(values: Value[]): number {
  for (let i = values.length - 1; i >= 0; i--) if (values[i] !== null) return i;
  return -1;
}

interface ModelPanelProps {
  frame: Frame;
  height: number;
  spreads: (Spread | null)[];
  lines: { model: ModelSeries; values: Value[] }[];
  unit: string;
  format: (v: number) => string;
  times: string[];
  freezingLine?: boolean;
}

/** Range shading, the unnamed middle line, then each named model with a label at its end. */
function ModelPanel({
  frame,
  height,
  spreads,
  lines,
  unit,
  format,
  times,
  freezingLine,
}: ModelPanelProps) {
  const top = 8;
  const bottom = height - 8;
  const present = spreads.filter((s): s is Spread => s !== null);
  if (present.length === 0) return <p className="note quiet">No data from any model.</p>;
  const lows = present.map((s) => s.low);
  const highs = present.map((s) => s.high);
  const min = freezingLine ? Math.min(32, ...lows) : Math.min(0, ...lows);
  const max = freezingLine ? Math.max(32, ...highs) : Math.max(...highs);
  const { domain, ticks } = niceDomain(min, max, 3);
  const y = linearScale(domain, [bottom, top]);
  const xs = spreads.map((_, i) => frame.x(i));
  const ys = (values: Value[]) => values.map((v) => (v === null ? null : y(v)));
  const labels: EndLabel[] = lines.flatMap(({ model, values }) => {
    const i = lastPresent(values);
    if (i < 0) return [];
    return [
      {
        key: model.id,
        modelKey: model.key,
        text: `${model.name} ${format(values[i]!)}`,
        y: y(values[i]!),
        lineEnd: [frame.x(i), y(values[i]!)] as [number, number],
      },
    ];
  });
  return (
    <svg
      width={frame.width}
      height={height}
      viewBox={`0 0 ${frame.width} ${height}`}
      aria-hidden="true"
    >
      <YAxis frame={frame} y={y} ticks={ticks} unit={unit} />
      <DayLines frame={frame} times={times} top={top} bottom={bottom} />
      <path
        className="range"
        d={bandPath(
          xs,
          ys(spreads.map((s) => s?.low ?? null)),
          ys(spreads.map((s) => s?.high ?? null)),
        )}
      />
      {freezingLine ? (
        <g>
          <line className="freezing" x1={frame.left} x2={frame.right} y1={y(32)} y2={y(32)} />
          <text className="axis" x={frame.left + 4} y={y(32) - 4}>
            32°F
          </text>
        </g>
      ) : null}
      <path
        className="middle"
        d={linePath(xs.map((x, i) => [x, spreads[i] ? y(spreads[i]!.middle) : null]))}
      />
      {[...lines].reverse().map(({ model, values }) => (
        <path
          key={model.id}
          className={`line model-${model.key}`}
          d={linePath(xs.map((x, i) => [x, values[i] === null ? null : y(values[i]!)]))}
        />
      ))}
      <EndLabels labels={labels} frame={frame} top={top} bottom={bottom} />
    </svg>
  );
}

function PrecipPanel({
  frame,
  hourly,
  height,
}: {
  frame: Frame;
  hourly: HourlyForecast;
  height: number;
}) {
  const hatch = `rain-hatch-${useId().replace(/[^a-zA-Z0-9]/g, "")}`;
  const top = 8;
  const bottom = height - 8;
  const totals = hourly.snowWater.map((s, i) => (s ?? 0) + (hourly.rainWater[i] ?? 0));
  const { domain, ticks } = niceDomain(0, Math.max(0.01, ...totals), 2);
  const y = linearScale(domain, [bottom, top]);
  const step = frame.x(1) - frame.x(0);
  const barWidth = Math.max(1, step - 1);
  return (
    <svg
      width={frame.width}
      height={height}
      viewBox={`0 0 ${frame.width} ${height}`}
      aria-hidden="true"
    >
      <defs>
        <pattern
          id={hatch}
          width="4"
          height="4"
          patternUnits="userSpaceOnUse"
          patternTransform="rotate(45)"
        >
          <line className="hatch" x1="0" y1="0" x2="0" y2="4" />
        </pattern>
      </defs>
      <YAxis frame={frame} y={y} ticks={ticks} unit="in" />
      <DayLines frame={frame} times={hourly.times} top={top} bottom={bottom} />
      {hourly.times.map((time, i) => {
        const snow = hourly.snowWater[i] ?? null;
        const rain = hourly.rainWater[i] ?? null;
        const x = frame.x(i) - barWidth / 2;
        const snowTop = y(snow ?? 0);
        return (
          <g key={time}>
            {snow ? (
              <rect
                className="snow-bar"
                x={x}
                width={barWidth}
                y={snowTop}
                height={y(0) - snowTop}
              />
            ) : null}
            {rain ? (
              <rect
                fill={`url(#${hatch})`}
                x={x}
                width={barWidth}
                y={y((snow ?? 0) + rain)}
                height={snowTop - y((snow ?? 0) + rain)}
              />
            ) : null}
          </g>
        );
      })}
    </svg>
  );
}

const ARROW = 12;

function WindPanel({
  frame,
  hourly,
  height,
}: {
  frame: Frame;
  hourly: HourlyForecast;
  height: number;
}) {
  const arrowRow = ARROW + 8;
  const top = arrowRow + 8;
  const bottom = height - 8;
  const values = [...hourly.wind, ...hourly.gust].filter((v): v is number => v !== null);
  const { domain, ticks } = niceDomain(0, Math.max(1, ...values), 2);
  const y = linearScale(domain, [bottom, top]);
  const xs = hourly.times.map((_, i) => frame.x(i));
  const ys = (vs: Value[]) => vs.map((v) => (v === null ? null : y(v)));
  // One arrow every 3 hours, or every 6, 9... when 3 hours is narrower than an arrow.
  const every = markStep(frame.x(1) - frame.x(0), ARROW + 4, 3);
  return (
    <svg
      width={frame.width}
      height={height}
      viewBox={`0 0 ${frame.width} ${height}`}
      aria-hidden="true"
    >
      <YAxis frame={frame} y={y} ticks={ticks} unit="mph" />
      <DayLines frame={frame} times={hourly.times} top={top} bottom={bottom} />
      <path className="range" d={bandPath(xs, ys(hourly.wind), ys(hourly.gust))} />
      <path className="line gust" d={linePath(xs.map((x, i) => [x, ys(hourly.gust)[i]!]))} />
      <path className="line wind" d={linePath(xs.map((x, i) => [x, ys(hourly.wind)[i]!]))} />
      {hourly.direction.map((from, i) =>
        from === null || i % every !== 0 ? null : (
          // The arrow points where the wind blows toward: its "from" direction turned around.
          <g
            key={i}
            transform={`translate(${frame.x(i)},${arrowRow / 2}) rotate(${(from + 180) % 360})`}
          >
            <path
              className="arrow"
              d={`M0,${-ARROW / 2}L${ARROW / 2},${ARROW / 2}L0,${ARROW / 4}L${-ARROW / 2},${ARROW / 2}Z`}
            />
          </g>
        ),
      )}
    </svg>
  );
}

function TimeAxis({ frame, times }: { frame: Frame; times: string[] }) {
  const labels = times
    .map((time, i) => ({ time, i }))
    .filter(({ time }) => time.endsWith("T12:00"));
  return (
    <svg
      width={frame.width}
      height={LABEL_LINE + 4}
      viewBox={`0 0 ${frame.width} ${LABEL_LINE + 4}`}
      aria-hidden="true"
    >
      {labels.map(({ time, i }) => (
        <text key={time} className="axis" x={frame.x(i)} y={LABEL_LINE} textAnchor="middle">
          {shortDay(time.slice(0, 10))}
        </text>
      ))}
    </svg>
  );
}

function shortDay(date: string): string {
  return ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"][
    new Date(`${date}T00:00:00Z`).getUTCDay()
  ]!;
}

function Panel({
  title,
  summary,
  children,
}: {
  title: string;
  summary: string;
  children: ReactNode;
}) {
  return (
    <figure className="chart panel">
      <figcaption>
        <h3>{title}</h3>
        <p className="note quiet">{summary}</p>
      </figcaption>
      {children}
    </figure>
  );
}

function lastValueText(
  lines: { model: ModelSeries; values: Value[] }[],
  format: (v: number) => string,
) {
  return lines
    .map(({ model, values }) => {
      const i = lastPresent(values);
      return i < 0 ? `${model.name} no data` : `${model.name} ${format(values[i]!)}`;
    })
    .join(", ");
}

export function HourlyCharts({ hourly }: { hourly: HourlyForecast }) {
  const { ref, width } = useColumnWidth();
  const frame = frameFor(width, hourly.times.length);
  const named = NAMED(hourly.models);
  const snowLines = named.map((model) => ({ model, values: model.snowTotal }));
  const tempLines = named.map((model) => ({
    model,
    values: model.hours.map((h) => h.temperature),
  }));
  const inchesText = (v: number) => `${inches(v)} in`;
  const degrees = (v: number) => `${Math.round(v)}°F`;
  const snowWater = hourly.snowWater.reduce<number>((s, v) => s + (v ?? 0), 0);
  const rainWater = hourly.rainWater.reduce<number>((s, v) => s + (v ?? 0), 0);
  const windPeak = Math.max(0, ...hourly.wind.filter((v): v is number => v !== null));
  const gustPeak = Math.max(0, ...hourly.gust.filter((v): v is number => v !== null));
  const firstDirection = hourly.direction.find((d): d is number => d !== null);
  return (
    <div className="hourly" ref={ref}>
      <p className="note quiet">
        Shading runs from the lowest to the highest model. The unnamed line is the middle of all
        models.
      </p>
      <ModelKey others />
      <Panel
        title="Snow total"
        summary={`At the end of each model's run: ${lastValueText(snowLines, inchesText)}.`}
      >
        <ModelPanel
          frame={frame}
          height={168}
          spreads={hourly.snowTotal}
          lines={snowLines}
          unit="in"
          format={inchesText}
          times={hourly.times}
        />
      </Panel>
      <Panel
        title="Temperature"
        summary={`Last hour of each model: ${lastValueText(tempLines, degrees)}.`}
      >
        <ModelPanel
          frame={frame}
          height={168}
          spreads={hourly.temperature}
          lines={tempLines}
          unit="°F"
          format={degrees}
          times={hourly.times}
          freezingLine
        />
      </Panel>
      <Panel
        title="Hourly snowfall water"
        summary={`Middle of all models, in inches of water: ${inches(snowWater)} in as snow and ${inches(rainWater)} in as rain over the period.`}
      >
        <PrecipPanel frame={frame} hourly={hourly} height={104} />
        <ul className="model-key note" aria-label="Precipitation">
          <li>
            <span className="swatch snow-swatch" aria-hidden="true" />
            Snow
          </li>
          <li>
            <span className="swatch rain-swatch" aria-hidden="true" />
            Rain
          </li>
        </ul>
      </Panel>
      <Panel
        title="Wind and gusts"
        summary={`Middle of all models: wind up to ${Math.round(windPeak)} mph, gusts up to ${Math.round(gustPeak)} mph${
          firstDirection === undefined ? "" : `, starting from the ${compassWord(firstDirection)}`
        }. GraphCast and AIFS give no gusts.`}
      >
        <WindPanel frame={frame} hourly={hourly} height={128} />
        <TimeAxis frame={frame} times={hourly.times} />
      </Panel>
    </div>
  );
}

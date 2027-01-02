"use client";

// The snow field (design.md: The snow field): every model's hourly rows on one time axis, drawn as
// plain SVG at the measured pixel width so text never shrinks, with a snow stake that reads every
// model at the chosen hour. The likely range from the models' many runs sits behind the model lines on
// the snow total, temperature (MEDI-854) and gust rows, always on once it is there (MEDI-91, MEDI-300,
// MEDI-654); its key, explainer and "Try again" are in range-help.tsx. The rules live in stake.ts, hourly-charts.ts, probabilities.ts, chart-geometry.ts and
// lib/chart-choices.ts; this file draws. The chosen time and its pin are in pinned-time.ts (MEDI-622). MEDI-303 added snowfall
// per 6 hours, feels-like, freezing level, gusts by model and sky.

import {
  useCallback,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
  type CSSProperties,
  type KeyboardEvent,
  type PointerEvent,
  type ReactNode,
  type Ref,
  type RefObject,
} from "react";
import { bandPath, linearScale, linePath, markStep, roundDomain } from "./chart-geometry";
import {
  bringIntoView,
  clampFirst,
  cutWords,
  firstShowing,
  keyedHour,
  nearestShown,
} from "./chart-scroll";
import { Scrolled, useChartScroll, useLiveFirst, type ScrollView } from "./chart-scroller";
import { useUnits } from "../../components/account-units";
import { Measure, MeasureMetric } from "../../components/measure";
import {
  elevation as elevationText,
  fullTemperature,
  length,
  measureFrom,
  speed,
  speedUnit,
  spokenLengths,
  temperatureUnit,
  tickLabel,
  type LengthKind,
} from "../../lib/units";
import {
  DEFAULT_CHOICES,
  readChoices,
  readHelpSeen,
  writeChoices,
  writeHelpSeen,
  type ChartChoices,
} from "../../lib/chart-choices";
import {
  firstHours,
  shadingText,
  showOnly,
  type HourlyForecast,
  type ModelSeries,
  type SnowDay,
  type Spread,
  type Value,
} from "./forecast";
import {
  ANCHOR_NOTE,
  ENSEMBLE_GRID_KM,
  chanceRows,
  type AdjustedChances,
  chanceText,
  gustNote,
  gustWords,
  pickEnsemble,
  snowWords,
  temperatureNote,
  temperatureWords,
  type Band,
  type BandWords,
  type ProbabilityPanel,
} from "./probabilities";
import { RangeHelp, RangeStatus } from "./range-help";
import type { RangeRetry } from "./range-retry";
import {
  elevationNames,
  elevationTotals,
  type ElevationLine,
  type ElevationTotals,
} from "./elevation-lines";
import { LineSample, ModelKey } from "./model-key";
import {
  NO_OVERLAY,
  nextOverlay,
  nextTime,
  onMarker,
  overlayShown,
  type ChosenTime,
  type Overlay,
  type TimeEvent,
} from "./pinned-time";
import { useOutsidePress, usePlotPointer } from "./plot-pointer";
import { Held } from "./held";
import type { Dated } from "./freshness";
import { FreshnessLine } from "./freshness-line";
import { HowToRead } from "./how-to-read";
import { hourLightWord, lightCells, LONGEST_HOUR_LIGHT, type ForecastLight } from "./light";
import { LightByDay, LightKey, LightMeanings, LightStrip, LIGHT_STRIP_PX } from "./light-strip";
import { useStakeReport } from "./stake-link";
import {
  endHour,
  endLabelBaselines,
  endLabels,
  hiddenAfterLoad,
  keep,
  lineNames,
  pressName,
  toggleAndKeep,
  valueAtEdge,
  type SavedModels,
} from "./model-lines";
import { modelChoices, type SaveModels } from "./model-lines-session";
import {
  COARSE_NOTE,
  RANGES,
  clampHour,
  dayBandWords,
  chanceCellText,
  defaultRange,
  PHONE_QUERY,
  firstRange,
  rangeShowing,
  groupHeaders,
  nightsWithin,
  rangeHours,
  DEFAULT_CLOSED,
  LONGEST_HEADERS,
  readClosed,
  readRange,
  toggleClosed,
  writeRange,
  type ChartId,
  type GroupHeader,
  type RangeDays,
} from "./hour-by-hour";
import {
  CARD_WIDTH,
  cardBox,
  dayCells,
  dayDate,
  depthDomain,
  edgeRoom,
  depthModels,
  hourAfterReload,
  hourAt,
  hourLabelParts,
  hourWords,
  LABEL_INSET,
  LONGEST,
  SOLID_NOTES,
  midnightHours,
  solidLabelRight,
  nowHour,
  poleMarks,
  readingsAt,
  sliderBox,
  snowTicks,
  snowTop,
  temperatureScale,
  xAt,
  type EdgeRoom,
  type ModelReading,
} from "./stake";
import {
  SKY_LEVELS,
  elevationLabel,
  freezingModels,
  gustModels,
  isZeroReading,
  noGustNote,
  skyCells,
  skyDetails,
  snowBlocks,
  type SnowBlock,
} from "./hourly-charts";
import {
  LONGEST_WEATHER,
  WEATHER_CELL_MIN_PX,
  weatherCellHours,
  weatherCellName,
  weatherCells,
  weatherReading,
  type WeatherCell,
  type WeatherKind,
} from "./weather-row";

/** Width before the browser measures: the 360 px phone less its 16 px side padding. */
export const PHONE_PLOT_WIDTH = 328;
/** The slider thumb's width in px; globals.css sizes the thumb from the same number. */
export const THUMB = 24;

/** The browser's localStorage, or null on the server or when reading it throws. */
function storage(): Storage | null {
  try {
    return typeof localStorage === "undefined" ? null : localStorage;
  } catch {
    return null;
  }
}

function usePlotSize(startAsPhone: boolean, startWidth: number) {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(startWidth);
  const [phone, setPhone] = useState(startAsPhone);
  useEffect(() => {
    const element = ref.current;
    const media = typeof matchMedia === "undefined" ? null : matchMedia(PHONE_QUERY);
    const onMedia = () => setPhone(media?.matches ?? true);
    onMedia();
    media?.addEventListener("change", onMedia);
    let observer: ResizeObserver | undefined;
    if (element && typeof ResizeObserver !== "undefined") {
      observer = new ResizeObserver(([entry]) => {
        if (entry) setWidth(Math.max(200, Math.floor(entry.contentRect.width)));
      });
      observer.observe(element);
    }
    return () => {
      observer?.disconnect();
      media?.removeEventListener("change", onMedia);
    };
  }, []);
  return { ref, width, phone };
}

interface Frame {
  width: number;
  x: (hour: number) => number;
  times: string[];
  hour: number;
  /** The hour the reader's clock is in, or null when it is outside the forecast. */
  now: number | null;
  /** Whether the time is pinned: the stake's line is solid then, dashed while it follows. */
  pinned: boolean;
  /** Night, from each sunset to the next sunrise, as [from, to] in hours (MEDI-301). */
  nights: [number, number][];
  /**
   * The hours on screen, on a phone with more days than fit (MEDI-916): `width` and `x` are then the
   * whole drawing's, which scrolls sideways. Null when every hour is on screen.
   */
  view: ScrollView | null;
}

/**
 * A chart's drawing. Night columns go first, behind the gridlines and the data. `edge` holds the labels
 * at the chart's edges: drawn last, and on their own over a drawing that scrolls, so they stay put.
 */
function Svg({
  frame,
  height,
  children,
  edge,
}: {
  frame: Frame;
  height: number;
  children: ReactNode;
  edge: ReactNode;
}) {
  const drawing = (inside: ReactNode) => (
    <svg
      width={frame.width}
      height={height}
      viewBox={`0 0 ${frame.width} ${height}`}
      aria-hidden="true"
    >
      <Nights frame={frame} height={height} />
      {children}
      {inside}
    </svg>
  );
  if (!frame.view) return drawing(edge);
  return (
    <>
      <Scrolled view={frame.view} width={frame.width}>
        {drawing(null)}
      </Scrolled>
      <svg className="chart-edges" width={frame.view.width} height={height} aria-hidden="true">
        {edge}
      </svg>
    </>
  );
}

/** The chart's width on screen, where the labels at its right edge stand. */
const edgeWidth = ({ view, width }: Frame) => view?.width ?? width;

/** The part of a series on screen, up to the hour at the right edge: a chart's scale fits only that. */
const onScreen = <T,>({ view }: Pick<Frame, "view">, values: T[]): T[] =>
  view ? values.slice(view.first, view.first + view.hours + 1) : values;

function Nights({ frame, height }: { frame: Frame; height: number }) {
  return (
    <g>
      {frame.nights.map(([from, to]) => (
        <rect
          key={from}
          className="night"
          x={frame.x(from)}
          width={frame.x(to) - frame.x(from)}
          y={0}
          height={height}
        />
      ))}
    </g>
  );
}

/** Gridlines at the ticks, a line at each midnight and a dotted line at the current hour. */
function Grid({
  frame,
  y,
  ticks,
  top,
  bottom,
}: {
  frame: Frame;
  y: (v: number) => number;
  ticks: number[];
  top: number;
  bottom: number;
}) {
  return (
    <g>
      {ticks.map((t) => (
        <line key={t} className="grid" x1={0} x2={frame.width} y1={y(t)} y2={y(t)} />
      ))}
      <Midnights frame={frame} top={top} bottom={bottom} />
      <NowLine frame={frame} top={top} bottom={bottom} />
    </g>
  );
}

/**
 * Tick values above their gridlines, drawn over the data and the stake, on one edge at every hour
 * (MEDI-622). The ticks are the API's values, picked to be round in the reader's unit. A chart of snow or
 * depth passes `length`, and its unit is on the top tick only; the others label one tick, with `format`.
 */
function TickLabels({
  frame,
  y,
  ticks,
  length,
  side = "right",
  format = String,
}: {
  frame: Frame;
  y: (v: number) => number;
  ticks: number[];
  length?: LengthKind;
  side?: "left" | "right";
  /** The number with its unit. */
  format?: (t: number) => string;
}) {
  const system = useUnits();
  return (
    <g>
      {ticks.map((t, i) => (
        <text
          key={t}
          className="tick"
          x={side === "left" ? LABEL_INSET : edgeWidth(frame)}
          y={y(t) - 5}
          textAnchor={side === "left" ? "start" : "end"}
        >
          {length ? tickLabel(t, i === ticks.length - 1, { system, kind: length }) : format(t)}
        </text>
      ))}
    </g>
  );
}

function Midnights({ frame, top, bottom }: { frame: Frame; top: number; bottom: number }) {
  return (
    <g>
      {midnightHours(frame.times).map((i) => (
        <line
          key={i}
          className="grid midnight"
          x1={frame.x(i)}
          x2={frame.x(i)}
          y1={top}
          y2={bottom}
        />
      ))}
    </g>
  );
}

function NowLine({ frame, top, bottom }: { frame: Frame; top: number; bottom: number }) {
  if (frame.now === null) return null;
  const x = frame.x(frame.now);
  return <line className="now-line" x1={x} x2={x} y1={top} y2={bottom} />;
}

function StakeLine({ frame, top, bottom }: { frame: Frame; top: number; bottom: number }) {
  const x = frame.x(frame.hour);
  return (
    <line
      className={frame.pinned ? "stake-line pinned" : "stake-line"}
      x1={x}
      x2={x}
      y1={top}
      y2={bottom}
    />
  );
}

function Dots({
  frame,
  y,
  lines,
}: {
  frame: Frame;
  y: (v: number) => number;
  lines: { model: ModelSeries; values: Value[] }[];
}) {
  return (
    <g>
      {[...lines].reverse().map(({ model, values }) => {
        const v = values[frame.hour] ?? null;
        return v === null ? null : (
          <circle
            key={model.id}
            className={`dot model-${model.key}`}
            cx={frame.x(frame.hour)}
            cy={y(v)}
            r={6}
          />
        );
      })}
    </g>
  );
}

function ModelLines({
  frame,
  y,
  lines,
}: {
  frame: Frame;
  y: (v: number) => number;
  lines: { model: ModelSeries; values: Value[] }[];
}) {
  // The API's first model, NBM, is drawn last, on top of the others.
  return (
    <g>
      {[...lines].reverse().map(({ model, values }) => (
        <path
          key={model.id}
          className={`line model-${model.key}`}
          d={linePath(values.map((v, i) => [frame.x(i), v === null ? null : y(v)]))}
        />
      ))}
    </g>
  );
}

interface DrawnLines {
  frame: Frame;
  y: (v: number) => number;
  lines: { model: ModelSeries; values: Value[] }[];
  top: number;
}

/** "<name> ends" for each line whose model's run stops before the charts do. */
const stopsOf = ({ frame, y, lines, top }: DrawnLines) =>
  endLabels(
    lines.flatMap(({ model, values }) => {
      const end = endHour(values);
      return end === null
        ? []
        : [{ id: model.id, name: model.name, x: frame.x(end), y: y(values[end]!) }];
    }),
    frame.width,
    top,
  );

/** Those labels, where the lines stop: they scroll with the lines. */
function EndLabels(props: DrawnLines) {
  const keys = new Map(props.lines.map(({ model }) => [model.id, model.key]));
  return (
    <g>
      {stopsOf(props).map((end) => (
        <text
          key={end.id}
          className={`tick end-label model-${keys.get(end.id)}`}
          x={end.x}
          y={end.y}
          textAnchor={end.anchor}
        >
          {end.text}
        </text>
      ))}
    </g>
  );
}

/**
 * Each drawn line's name in its colour at the right edge (MEDI-422), level with the line there, also
 * while the charts scroll. model-lines.ts picks the places and, when the edge is too crowded, which
 * names show.
 */
function LineNames({
  bottom,
  blocked = [],
  ...drawn
}: DrawnLines & {
  bottom: number;
  /** Baselines of other text at the right edge, such as the scale's labels: names keep clear. */
  blocked?: number[];
}) {
  const { frame, y, lines, top } = drawn;
  const first = useLiveFirst(frame.view);
  const width = edgeWidth(frame);
  const last = Math.min(frame.times.length - 1, first + (frame.view?.hours ?? frame.times.length));
  const keys = new Map(lines.map(({ model }) => [model.id, model.key]));
  const ends = lines.flatMap(({ model, values }) => {
    const value = valueAtEdge(values, last);
    return value === null ? [] : [{ id: model.id, name: model.name, y: y(value) }];
  });
  const stops = stopsOf(drawn)
    .map((stop) => ({ ...stop, x: stop.x - frame.x(first) }))
    .filter((stop) => stop.x <= width);
  const names = lineNames(ends, top, bottom, [...blocked, ...endLabelBaselines(stops, width)]);
  return (
    <g>
      {names.map((name) => (
        <text
          key={name.id}
          className={`tick line-name model-${keys.get(name.id)}`}
          x={width - LABEL_INSET}
          y={name.y}
          textAnchor="end"
        >
          {name.text}
        </text>
      ))}
    </g>
  );
}

/** The baselines of the scale labels `TickLabels` draws at the right edge: line names keep clear. */
const tickBaselines = (y: (v: number) => number, ticks: number[]) => ticks.map((t) => y(t) - 5);

const lowsOf = (spreads: (Spread | null)[]) => spreads.map((s) => s?.low ?? null);
const highsOf = (spreads: (Spread | null)[]) => spreads.map((s) => s?.high ?? null);
const scaled = (values: Value[], y: (v: number) => number) =>
  values.map((v) => (v === null ? null : y(v)));

/** The fade at an edge with more days beyond it, in px: 32 on the chart's own width, as in globals.css. */
const FADE_PX = 32;

/** The part of the drawing on screen that no fade covers, in the drawing's own px. */
function clearOfFades({ view, width, x }: Frame): [number, number] {
  if (!view) return [0, width];
  const left = x(view.first);
  return [
    left + (view.first > 0 ? FADE_PX : 0),
    left + view.width - (view.first + view.hours < view.total ? FADE_PX : 0),
  ];
}

/** The snow stake's pole, marked every inch, or every 5 cm, in black and white. */
function Pole({ frame, y, top }: { frame: Frame; y: (v: number) => number; top: number }) {
  const stakeX = frame.x(frame.hour);
  const marks = poleMarks(top, useUnits());
  return (
    <g className="pole">
      {marks.slice(1).map((mark, k) => (
        <rect
          key={k}
          className={k % 2 === 0 ? "pole-black" : "pole-white"}
          x={stakeX - 4}
          width={8}
          y={y(mark)}
          height={y(marks[k]!) - y(mark)}
        />
      ))}
    </g>
  );
}

/**
 * The snow total row. The likely range's bands, when given, sit behind the model lines; the models'
 * own shading and middle line then step aside, since bands and model shading never share a chart. It
 * also draws the bands adjusted for terrain, in a row of their own without lines (MEDI-633). With
 * other elevations (MEDI-653), each one's average is a thin grey line and this elevation's is drawn
 * bold, bands or not.
 */
function SnowChart({
  frame,
  hourly,
  others = [],
  elevation = 0,
  phone,
  lines = true,
  bands,
  scaleBands,
}: {
  frame: Frame;
  hourly: HourlyForecast;
  others?: readonly ElevationTotals[];
  /** This elevation's feet: the others' names go above or below their lines by it. */
  elevation?: number | undefined;
  phone: boolean;
  /** Off only for the bands adjusted for terrain, since the model lines aren't. */
  lines?: boolean;
  /** The bands to draw, or null when they aren't loaded. */
  bands: (Band | null)[] | null;
  /** The bands the scale takes in: those on screen, raw and adjusted together. */
  scaleBands: (Band | null)[] | null;
}) {
  const units = useUnits();
  const height = phone ? 230 : 300;
  const top = 16;
  const bottom = height - 1;
  const highs = [
    ...onScreen(frame, hourly.snowTotal).flatMap((s) => (s ? [s.high] : [])),
    ...highsOfBands(scaleBands ?? []),
    ...others.flatMap((o) => onScreen(frame, o.values).filter((v) => v !== null)),
  ];
  const domainTop = snowTop(highs, units);
  const y = linearScale([0, domainTop], [bottom, top]);
  const ticks = snowTicks(domainTop, units);
  const xs = frame.times.map((_, i) => frame.x(i));
  const lows = lowsOf(hourly.snowTotal);
  const modelLines = hourly.models.map((model) => ({ model, values: model.snowTotal }));
  const middle = linePath(hourly.snowTotal.map((s, i) => [xs[i]!, s ? y(s.middle) : null]));
  const solidHeights = lows.map((v) => (v === null ? null : bottom - y(v)));
  // Where the note can stand: on screen, and clear of the fade at an edge with more beyond it.
  const [from, to] = clearOfFades(frame);
  const clear = xs.flatMap((x, i) => (x >= from && x <= to ? [i] : []));
  const note = SOLID_NOTES.slice(phone ? 1 : 0)
    .map(({ text, width }) => ({
      text,
      right: solidLabelRight(
        clear.map((i) => xs[i]! - from),
        clear.map((i) => solidHeights[i]!),
        width,
        28,
      ),
    }))
    .find((n) => n.right !== null) as { text: string; right: number } | undefined;
  const drawn = { frame, y, lines: modelLines, top };
  return (
    <Svg
      frame={frame}
      height={height}
      edge={
        <>
          {lines ? (
            <LineNames {...drawn} bottom={bottom} blocked={tickBaselines(y, ticks)} />
          ) : null}
          <TickLabels frame={frame} y={y} ticks={ticks} length="snow" />
        </>
      }
    >
      <Grid frame={frame} y={y} ticks={ticks} top={top} bottom={bottom} />
      {bands ? <Bands frame={frame} y={y} bands={bands} /> : null}
      {lines && !bands ? (
        <>
          <path
            className="range"
            d={bandPath(xs, scaled(lows, y), scaled(highsOf(hourly.snowTotal), y))}
          />
          {/* The lowest model as a thin line (MEDI-303): every model has at least this much. */}
          <path className="floor" d={linePath(xs.map((x, i) => [x, scaled(lows, y)[i]!]))} />
        </>
      ) : null}
      {lines
        ? others.map(({ feet, values }) => {
            const d = linePath(values.map((v, i) => [xs[i]!, v === null ? null : y(v)]));
            return (
              <g key={feet}>
                <path className="other-elevation-rim" d={d} />
                <path className="other-elevation" d={d} />
              </g>
            );
          })
        : null}
      {lines && others.length > 0 ? <path className="middle bold rim" d={middle} /> : null}
      {lines && (!bands || others.length > 0) ? (
        <path className={others.length > 0 ? "middle bold" : "middle"} d={middle} />
      ) : null}
      {lines ? <ModelLines frame={frame} y={y} lines={modelLines} /> : null}
      <StakeLine frame={frame} top={phone ? 0 : -16} bottom={top} />
      <Pole frame={frame} y={y} top={domainTop} />
      {lines ? <Dots frame={frame} y={y} lines={modelLines} /> : null}
      {bands && !lines ? <MiddleDot frame={frame} y={y} bands={bands} /> : null}
      {/* On every chart the labels come last, so the stake and its dots never cover one. */}
      {lines && !bands && note ? (
        <text className="solid-label" x={from + note.right} y={bottom - 12} textAnchor="end">
          {note.text}
        </text>
      ) : null}
      {lines ? <EndLabels {...drawn} /> : null}
      {lines
        ? elevationNames(
            others.map((o) => ({ ...o, values: onScreen(frame, o.values) })),
            elevation,
          ).map(({ name, hour, total, above }) => (
            <text
              key={name}
              className="tick line-name"
              x={frame.x((frame.view?.first ?? 0) + hour)}
              y={Math.min(bottom - 4, Math.max(top + 12, y(total) + (above ? -8 : 18)))}
              textAnchor="middle"
            >
              {name}
            </text>
          ))
        : null}
    </Svg>
  );
}

/**
 * Temperature: the model lines over their shading, the freezing line and feels-like. The likely
 * range's bands, when given (MEDI-854), take the shading's place, and the two white lines get a rim in the field
 * colour, since white alone is lost on the bright band.
 */
function TemperatureChart({
  frame,
  hourly,
  bands,
}: {
  frame: Frame;
  hourly: HourlyForecast;
  bands: (Band | null)[] | null;
}) {
  const units = useUnits();
  const height = 128;
  const top = 16;
  const bottom = height - 1;
  const present = onScreen(frame, hourly.temperature).filter((s): s is Spread => s !== null);
  const feels = onScreen(frame, hourly.feelsLike).filter((v): v is number => v !== null);
  const inBands = onScreen(frame, bands ?? []).flatMap((b) => (b ? [b.outerLow, b.outerHigh] : []));
  const { domain, ticks } = temperatureScale(
    [...present.flatMap((s) => [s.low, s.high]), ...feels, ...inBands],
    units,
  );
  const y = linearScale(domain, [bottom, top]);
  const xs = frame.times.map((_, i) => frame.x(i));
  const lines = hourly.models.map((model) => ({
    model,
    values: model.hours.map((h) => h.temperature),
  }));
  const freezing = { x1: 0, x2: frame.width, y1: y(32), y2: y(32) };
  const feelsLike = linePath(xs.map((x, i) => [x, scaled(hourly.feelsLike, y)[i]!]));
  const drawn = { frame, y, lines, top };
  return (
    <Svg
      frame={frame}
      height={height}
      edge={
        <>
          <LineNames {...drawn} bottom={bottom} blocked={[y(32) + 16]} />
          <TickLabels
            frame={frame}
            y={y}
            ticks={ticks.slice(-1)}
            side="left"
            format={(t) => fullTemperature(t, units)}
          />
          <text
            className="tick freezing-label"
            x={edgeWidth(frame)}
            y={y(32) + 16}
            textAnchor="end"
          >
            {`Freezing, ${fullTemperature(32, units)}`}
          </text>
        </>
      }
    >
      <Grid frame={frame} y={y} ticks={ticks} top={top} bottom={bottom} />
      {bands ? (
        <Bands frame={frame} y={y} bands={bands} />
      ) : (
        <path
          className="range"
          d={bandPath(
            xs,
            scaled(lowsOf(hourly.temperature), y),
            scaled(highsOf(hourly.temperature), y),
          )}
        />
      )}
      {bands ? <line className="freezing rim" {...freezing} /> : null}
      <line className="freezing" {...freezing} />
      {/* Feels-like, the point's own, as one dotted line (MEDI-303). */}
      {bands ? <path className="feels-like rim" d={feelsLike} /> : null}
      <path className="feels-like" d={feelsLike} />
      <ModelLines frame={frame} y={y} lines={lines} />
      <StakeLine frame={frame} top={0} bottom={height} />
      <Dots frame={frame} y={y} lines={lines} />
      <EndLabels {...drawn} />
    </Svg>
  );
}

/**
 * Snowfall per 6 hours (MEDI-303): for each block a pale bar to the highest model and a bright bar
 * to the lowest, from the models in consensus. A block no model has gets no bar, never a 0 bar.
 */
function SnowfallChart({ frame, blocks }: { frame: Frame; blocks: SnowBlock[] }) {
  const units = useUnits();
  const height = 112;
  const top = 16;
  const bottom = height - 1;
  const { first, hours } = frame.view ?? { first: 0, hours: frame.times.length };
  const highs = blocks.flatMap((b) =>
    b.high === null || b.to <= first || b.from >= first + hours ? [] : [b.high],
  );
  const least = units === "metric" ? measureFrom("snow", 2, units) : 1;
  const { domain, ticks } = roundDomain("snow", 0, Math.max(least, ...highs), 2, units);
  const y = linearScale(domain, [bottom, top]);
  return (
    <Svg
      frame={frame}
      height={height}
      edge={<TickLabels frame={frame} y={y} ticks={ticks.slice(-1)} length="snow" />}
    >
      <Grid frame={frame} y={y} ticks={ticks.filter((t) => t > 0)} top={top} bottom={bottom} />
      {blocks.map((b) => {
        if (b.high === null || b.low === null) return null;
        const x = frame.x(b.from) + 1;
        const width = Math.max(1, frame.x(b.to) - frame.x(b.from) - 2);
        return (
          <g key={b.from}>
            <rect
              className="bar-high"
              x={x}
              width={width}
              y={y(b.high)}
              height={y(0) - y(b.high)}
            />
            <rect className="bar-low" x={x} width={width} y={y(b.low)} height={y(0) - y(b.low)} />
          </g>
        );
      })}
      <StakeLine frame={frame} top={0} bottom={height} />
    </Svg>
  );
}

/**
 * Freezing level (MEDI-303): a line per model that sends it, and a dashed line at the point's
 * elevation. Where a model's line is above the dashed one, rain can reach the point.
 */
function FreezingChart({
  frame,
  hourly,
  elevation,
}: {
  frame: Frame;
  hourly: HourlyForecast;
  elevation: number;
}) {
  const units = useUnits();
  const height = 128;
  const top = 16;
  const bottom = height - 1;
  const lines = freezingModels(hourly).map((model) => ({
    model,
    values: model.hours.map((h) => h.freezingLevel),
  }));
  const levels = lines.flatMap((l) =>
    onScreen(frame, l.values).filter((v): v is number => v !== null),
  );
  const { domain, ticks } = roundDomain(
    "elevation",
    Math.min(elevation, ...levels),
    Math.max(elevation, ...levels),
    3,
    units,
  );
  const y = linearScale(domain, [bottom, top]);
  const label = elevationLabel(elevation, units);
  const labelY = y(elevation) > bottom - 20 ? y(elevation) - 6 : y(elevation) + 16;
  const drawn = { frame, y, lines, top };
  return (
    <Svg
      frame={frame}
      height={height}
      edge={
        <>
          <LineNames {...drawn} bottom={bottom} blocked={[labelY]} />
          <TickLabels
            frame={frame}
            y={y}
            ticks={ticks.slice(-1)}
            side="left"
            format={(t) => elevationText(t, units)}
          />
          <text className="tick freezing-label" x={edgeWidth(frame)} y={labelY} textAnchor="end">
            {label}
          </text>
        </>
      }
    >
      <Grid frame={frame} y={y} ticks={ticks} top={top} bottom={bottom} />
      <line className="freezing" x1={0} x2={frame.width} y1={y(elevation)} y2={y(elevation)} />
      <ModelLines frame={frame} y={y} lines={lines} />
      <StakeLine frame={frame} top={0} bottom={height} />
      <Dots frame={frame} y={y} lines={lines} />
      <EndLabels {...drawn} />
    </Svg>
  );
}

const ARROW = 12;
const ARROW_ROW = ARROW + 8;

/** Arrows above the wind row, pointing the way the wind blows. */
function Arrows({ frame, direction }: { frame: Frame; direction: Value[] }) {
  // One arrow every 3 hours, or every 6, 9... when 3 hours is narrower than an arrow.
  const every = markStep(frame.x(1) - frame.x(0), ARROW + 4, 3);
  return (
    <g>
      {direction.map((from, i) =>
        from === null || i % every !== 0 ? null : (
          // The arrow points where the wind blows toward: its "from" direction turned around.
          <g
            key={i}
            transform={`translate(${frame.x(i)},${ARROW_ROW / 2}) rotate(${(from + 180) % 360})`}
          >
            <path
              className="arrow"
              d={`M0,${-ARROW / 2}L${ARROW / 2},${ARROW / 2}L0,${ARROW / 4}L${-ARROW / 2},${ARROW / 2}Z`}
            />
          </g>
        ),
      )}
    </g>
  );
}

/**
 * Wind gusts (MEDI-303): a gust line per model that sends gusts, and the models' middle wind as
 * one thick line, which is no single model's, so it always shows. The likely gusts' bands, when
 * given, sit behind them.
 */
function WindChart({
  frame,
  hourly,
  bands,
}: {
  frame: Frame;
  hourly: HourlyForecast;
  bands: (Band | null)[] | null;
}) {
  const units = useUnits();
  const height = 148;
  const arrowRow = ARROW_ROW;
  const top = arrowRow + 16;
  const bottom = height - 1;
  const lines = gustModels(hourly).map((model) => ({
    model,
    values: model.hours.map((h) => h.gust),
  }));
  const values = [
    ...onScreen(frame, hourly.wind).filter((v): v is number => v !== null),
    ...lines.flatMap((l) => onScreen(frame, l.values).filter((v): v is number => v !== null)),
    ...highsOfBands(onScreen(frame, bands ?? [])),
  ];
  const { domain, ticks } = roundDomain("speed", 0, Math.max(1, ...values), 3, units);
  const y = linearScale(domain, [bottom, top]);
  const xs = frame.times.map((_, i) => frame.x(i));
  const drawn = { frame, y, lines, top };
  return (
    <Svg
      frame={frame}
      height={height}
      edge={
        <>
          <LineNames {...drawn} bottom={bottom} blocked={tickBaselines(y, ticks.slice(-1))} />
          <TickLabels frame={frame} y={y} ticks={ticks.slice(-1)} format={(t) => speed(t, units)} />
        </>
      }
    >
      <Grid frame={frame} y={y} ticks={ticks} top={arrowRow} bottom={bottom} />
      {bands ? <Bands frame={frame} y={y} bands={bands} /> : null}
      <ModelLines frame={frame} y={y} lines={lines} />
      <path className="line wind" d={linePath(xs.map((x, i) => [x, scaled(hourly.wind, y)[i]!]))} />
      <Arrows frame={frame} direction={hourly.direction} />
      <StakeLine frame={frame} top={0} bottom={height} />
      <Dots frame={frame} y={y} lines={lines} />
      <EndLabels {...drawn} />
    </Svg>
  );
}

const SKY_ROW = 18;
const SKY_GAP = 4;

/**
 * The sky (MEDI-303): three rows of cells for cloud at high, middle and low levels, one cell per 3
 * hours, brighter for more cloud. An hour with no value gets no cell, never an empty sky.
 */
function SkyChart({ frame, hourly }: { frame: Frame; hourly: HourlyForecast }) {
  const top = 4;
  const height = top + SKY_LEVELS.length * (SKY_ROW + SKY_GAP);
  const rowTop = (row: number) => top + row * (SKY_ROW + SKY_GAP);
  return (
    <Svg
      frame={frame}
      height={height}
      edge={SKY_LEVELS.map((level, row) => (
        <text
          key={level.key}
          className="tick line-name"
          x={LABEL_INSET}
          y={rowTop(row) + SKY_ROW - 4}
        >
          {level.name}
        </text>
      ))}
    >
      {SKY_LEVELS.map((level, row) => {
        const y = rowTop(row);
        return (
          <g key={level.key}>
            {skyCells(frame.times, hourly[level.key]).map((cell) =>
              cell.cover === null ? null : (
                <rect
                  key={cell.from}
                  className="sky-cell"
                  x={frame.x(cell.from)}
                  width={Math.max(1, frame.x(cell.to) - frame.x(cell.from) - 1)}
                  y={y}
                  height={SKY_ROW}
                  fillOpacity={Number(
                    (0.06 + (0.84 * Math.min(100, Math.max(0, cell.cover))) / 100).toFixed(2),
                  )}
                />
              ),
            )}
          </g>
        );
      })}
      <Midnights frame={frame} top={0} bottom={height} />
      <NowLine frame={frame} top={0} bottom={height} />
      <StakeLine frame={frame} top={0} bottom={height} />
    </Svg>
  );
}

const WEATHER_ROW = 24;
/** The symbols are drawn on a 12-unit square centred on 0, then scaled to this many px. */
const SYMBOL_PX = 11;

const SUN = (
  <g className="weather-line">
    <circle r={2.6} />
    {[0, 45, 90, 135, 180, 225, 270, 315].map((a) => (
      <line key={a} x1={0} y1={-4.2} x2={0} y2={-5.8} transform={`rotate(${a})`} />
    ))}
  </g>
);
const MOON = <path className="weather-fill" d="M3,-4A5,5 0 1 0 4,3A4,4 0 0 1 3,-4Z" />;
const CLOUD_PATH = "M-3.6,4A2.6,2.6 0 0 1 -3.2,-1.2A3.2,3.2 0 0 1 2.6,-1.6A2.9,2.9 0 0 1 4,4Z";
const CLOUD = <path className="weather-fill" d={CLOUD_PATH} />;

function Flake({ x = 0, y = 0, r }: { x?: number; y?: number; r: number }) {
  return (
    <g className="weather-line" transform={`translate(${x},${y})`}>
      {[0, 60, 120].map((a) => (
        <line key={a} x1={0} y1={-r} x2={0} y2={r} transform={`rotate(${a})`} />
      ))}
    </g>
  );
}

function Drop({ x = 0, y = 0 }: { x?: number; y?: number }) {
  return (
    <line
      className="weather-line"
      x1={x + 1.2}
      y1={y - 2.4}
      x2={x - 1.2}
      y2={y + 2.4}
      strokeLinecap="round"
    />
  );
}

/**
 * A condition's symbol on a 12-unit square centred on 0, drawn in the field's text colour. Night
 * cells show the moon in place of the sun.
 */
function WeatherSymbol({ kind, night }: { kind: WeatherKind; night: boolean }) {
  const sky = night ? MOON : SUN;
  switch (kind) {
    case "clear":
      return sky;
    case "partly-cloudy":
      return (
        <>
          <g transform="translate(-2,-2) scale(0.7)">{sky}</g>
          <g transform="translate(1.5,1.5) scale(0.75)">
            <path className="weather-fill weather-cut" d={CLOUD_PATH} />
          </g>
        </>
      );
    case "cloudy":
      return CLOUD;
    case "fog":
      return (
        <g className="weather-line" strokeLinecap="round">
          <line x1={-5} x2={4} y1={-3.5} y2={-3.5} />
          <line x1={-4} x2={5} y1={0} y2={0} />
          <line x1={-5} x2={3} y1={3.5} y2={3.5} />
        </g>
      );
    case "light-snow":
      return <Flake r={4} />;
    case "snow":
      return (
        <>
          <Flake x={-2.6} y={-2.6} r={2.8} />
          <Flake x={2.6} y={2.6} r={2.8} />
        </>
      );
    case "heavy-snow":
      return (
        <>
          <Flake x={-3} y={-3} r={2.4} />
          <Flake x={3} y={-3} r={2.4} />
          <Flake x={0} y={3} r={2.4} />
        </>
      );
    case "rain":
      return (
        <>
          <Drop x={-3.5} y={-1} />
          <Drop x={0} y={1} />
          <Drop x={3.5} y={-1} />
        </>
      );
    case "rain-and-snow":
      return (
        <>
          <Drop x={-3} y={0} />
          <Flake x={2.6} y={0} r={2.8} />
        </>
      );
    case "thunder":
      return <path className="weather-fill" d="M1.5,-6L-4,1H-0.5L-1.5,6L4,-1H0.5Z" />;
  }
}

/**
 * The weather row (MEDI-427): one symbol per 3 hours, or per 6, 12 or 24 when 3 hours is too
 * narrow for one, over the same night columns and midnight lines as the charts. Each cell has its
 * time and condition as its accessible name.
 */
function WeatherRow({ frame, cells }: { frame: Frame; cells: WeatherCell[] }) {
  const height = WEATHER_ROW;
  const scale = SYMBOL_PX / 12;
  return (
    <svg
      width={frame.width}
      height={height}
      viewBox={`0 0 ${frame.width} ${height}`}
      role="group"
      aria-label="Weather"
    >
      <g aria-hidden="true">
        <Nights frame={frame} height={height} />
        <Midnights frame={frame} top={0} bottom={height} />
        <NowLine frame={frame} top={0} bottom={height} />
      </g>
      {cells.map((cell) => {
        const centre = (frame.x(cell.from) + frame.x(cell.to)) / 2;
        return (
          <g
            key={cell.from}
            role="img"
            aria-label={weatherCellName(frame.times, cell)}
            className="weather-cell"
            transform={`translate(${centre.toFixed(1)},${height / 2}) scale(${scale.toFixed(3)})`}
          >
            {cell.kind ? <WeatherSymbol kind={cell.kind} night={cell.night} /> : null}
          </g>
        );
      })}
      <g aria-hidden="true">
        <StakeLine frame={frame} top={0} bottom={height} />
      </g>
    </svg>
  );
}

/**
 * Each model's snow depth, with lowest-to-highest shading under the lines. No pole: the stake's
 * pole stays on the snow total row. The scale starts at 0.
 */
function DepthChart({ frame, hourly }: { frame: Frame; hourly: HourlyForecast }) {
  const height = 128;
  const top = 16;
  const bottom = height - 1;
  const { domain, ticks } = depthDomain(
    highsOf(onScreen(frame, hourly.snowDepth)).filter((v) => v !== null),
    useUnits(),
  );
  const y = linearScale(domain, [bottom, top]);
  const xs = frame.times.map((_, i) => frame.x(i));
  const lines = depthModels(hourly).map((model) => ({
    model,
    values: model.hours.map((h) => h.snowDepth),
  }));
  const drawn = { frame, y, lines, top };
  return (
    <Svg
      frame={frame}
      height={height}
      edge={
        <>
          <LineNames {...drawn} bottom={bottom} blocked={tickBaselines(y, ticks.slice(-1))} />
          <TickLabels frame={frame} y={y} ticks={ticks.slice(-1)} length="snow" />
        </>
      }
    >
      <Grid frame={frame} y={y} ticks={ticks.filter((t) => t > 0)} top={top} bottom={bottom} />
      <path
        className="range"
        d={bandPath(xs, scaled(lowsOf(hourly.snowDepth), y), scaled(highsOf(hourly.snowDepth), y))}
      />
      <ModelLines frame={frame} y={y} lines={lines} />
      <StakeLine frame={frame} top={0} bottom={height} />
      <Dots frame={frame} y={y} lines={lines} />
      <EndLabels {...drawn} />
    </Svg>
  );
}

const highsOfBands = (bands: (Band | null)[]) => bands.flatMap((b) => (b ? [b.outerHigh] : []));

/**
 * Two nested bands with the middle run as the line (design.md: The likely range). The line is black
 * with a white rim, so it shows on both bands and on the bare field.
 */
function Bands({
  frame,
  y,
  bands,
}: {
  frame: Frame;
  y: (v: number) => number;
  bands: (Band | null)[];
}) {
  const xs = frame.times.map((_, i) => frame.x(i));
  const at = (pick: (b: Band) => number) => bands.map((b) => (b ? y(pick(b)) : null));
  const middle = linePath(xs.map((x, i) => [x, at((b) => b.middle)[i]!]));
  return (
    <g>
      <path
        className="band-outer"
        d={bandPath(
          xs,
          at((b) => b.outerLow),
          at((b) => b.outerHigh),
        )}
      />
      <path
        className="band-inner"
        d={bandPath(
          xs,
          at((b) => b.innerLow),
          at((b) => b.innerHigh),
        )}
      />
      <path className="band-middle-rim" d={middle} />
      <path className="band-middle" d={middle} />
    </g>
  );
}

function MiddleDot({
  frame,
  y,
  bands,
}: {
  frame: Frame;
  y: (v: number) => number;
  bands: (Band | null)[];
}) {
  const band = bands[frame.hour] ?? null;
  return band ? (
    <circle className="dot band-dot" cx={frame.x(frame.hour)} cy={y(band.middle)} r={6} />
  ) : null;
}

/**
 * A large readout, such as "3.1–4.0″" or "12 mph". A zero, such as "0.0″", is drawn at the normal
 * reading size, so an empty hour doesn't shout (MEDI-303); its block keeps the large size's height.
 */
function LargeReading({
  text,
  unit = "",
  longest,
}: {
  text: string | null;
  unit?: string;
  longest: string;
}) {
  return (
    <p className="large-reading">
      <Held longest={[`${longest}${unit}`]}>
        <span className={isZeroReading(text) ? "zero" : undefined}>
          <Shown text={text} unit={unit} />
        </span>
      </Held>
    </p>
  );
}

/** A model's value, or a dash that screen readers hear as "no data". Never 0 for missing. */
function Shown({ text, unit = "" }: { text: string | null; unit?: string }) {
  if (text === null) {
    return (
      <>
        <span aria-hidden="true">—</span>
        <span className="visually-hidden">no data</span>
      </>
    );
  }
  return <Measure text={`${text}${unit}`} />;
}

function ModelReadings({ models, unit = "" }: { models: ModelReading[]; unit?: string }) {
  return (
    <ul className="model-readings">
      {models.map((m) => (
        <li key={m.id}>
          <LineSample modelKey={m.key} />
          <span className="model-name">{m.name}</span>{" "}
          <span className="stake-value">
            <Shown text={m.text} unit={unit} />
          </span>
        </li>
      ))}
    </ul>
  );
}

/**
 * The values under the stake, beside it, clear of the labels at the chart's edges (`room`). A chart
 * too narrow for that has none at any hour, and phones have none: the same readings sit beside or
 * right above each chart. Hidden from screen readers, which get those readings too.
 */
export function StakeCard({
  frame,
  room,
  label,
  children,
}: {
  frame: Pick<Frame, "width" | "x" | "hour">;
  room: EdgeRoom;
  label: string;
  children: ReactNode;
}) {
  const place = cardBox(frame.x(frame.hour), frame.width, room);
  if (!place) return null;
  return (
    <div className="stake-card" aria-hidden="true" style={{ ...place, width: CARD_WIDTH }}>
      <p>{label}</p>
      {children}
    </div>
  );
}

export function ModelCard({ models, unit = "" }: { models: ModelReading[]; unit?: string }) {
  return (
    <ul>
      {models.map((m) => (
        <li key={m.id}>
          <LineSample modelKey={m.key} />
          <span className="model-name">{m.name}</span>
          <strong>{m.text === null ? <Shown text={null} /> : `${m.text}${unit}`}</strong>
        </li>
      ))}
    </ul>
  );
}

const WIND_KEY = "Thick line: wind, the middle of the models. Arrows point the way the wind blows.";
const NO_FEELS_LIKE = "Dotted line: feels like, not given for this hour";

/** "Most likely 3.1–7.0″": the bright band at the stake. A dash when the runs have no value. */
function LikelyText({
  words,
  unit = "",
  lead = "Most likely",
}: {
  words: BandWords | null;
  unit?: string;
  lead?: string;
}) {
  return (
    <>
      {lead} {words ? <Measure text={`${words.likely}${unit}`} /> : <Shown text={null} />}
    </>
  );
}

/** A day's chance: "22%", "<1%", which screen readers hear as "under 1%", or a dash. */
function ChanceText({ chance, short = false }: { chance: number | null; short?: boolean }) {
  const text = chanceText(chance);
  if (text === null) return <Shown text={null} />;
  const seen = chanceCellText(text, short);
  const heard = text === "<1%" ? "under 1%" : text;
  return seen === heard ? (
    <>{text}</>
  ) : (
    <>
      <span aria-hidden="true">{seen}</span>
      <span className="visually-hidden">{heard}</span>
    </>
  );
}

/**
 * Each day's chance of at least 1, 6 and 12 inches, as three rows of cells lined up with the day
 * band: one cell per day, as wide as that day's hours, so each starts at the charts' midnight line.
 * Each cell is the chance as a number over a small bar, white on the field. Each row's label says the
 * chance on the stake's day: "1″ or more: 22% on Thu Feb 19" (MEDI-654). In metric they are
 * called 2.5, 15 and 30 cm.
 */
function ChanceRows({
  days,
  frame,
  date,
  short = false,
  adjusted = false,
}: {
  days: AdjustedChances["days"];
  frame: Frame;
  /** The stake's day, or null when it has none. */
  date: string | null;
  short?: boolean;
  adjusted?: boolean;
}) {
  const { times } = frame;
  const units = useUnits();
  const cells = dayCells(times);
  const rows = chanceRows(
    days,
    cells.map((c) => c.date),
    units,
  );
  return (
    <div className={adjusted ? "chance-rows adjusted" : "chance-rows"}>
      {rows.map((row) => (
        <div key={row.atLeast} className="chance-row">
          <p className="chance-label">
            <Measure text={row.label} />
            {date === null ? null : (
              <>
                :{" "}
                <strong>
                  <ChanceText chance={row.cells.find((c) => c.date === date)?.chance ?? null} />
                </strong>{" "}
                on {dayDate(date)}
              </>
            )}
          </p>
          <Scrolled view={frame.view} width={frame.width}>
            <ol
              className={short ? "chance-cells short" : "chance-cells"}
              aria-label={`${adjusted ? "Adjusted chance" : "Chance"} of ${spokenLengths(row.label)}`}
            >
              {row.cells.map((cell, i) => (
                <li
                  key={cell.date}
                  style={{ flexBasis: `${(cells[i]!.count / times.length) * 100}%` }}
                >
                  <span className="visually-hidden">{dayDate(cell.date)}: </span>
                  <span className="chance-number">
                    <ChanceText chance={cell.chance} short={short} />
                  </span>
                  {cell.chance === null ? null : (
                    <span className="chance-bar" aria-hidden="true">
                      <span style={{ width: `${Math.min(100, Math.max(0, cell.chance))}%` }} />
                    </span>
                  )}
                </li>
              ))}
            </ol>
          </Scrolled>
        </div>
      ))}
    </div>
  );
}

type PlotHandlers = Partial<
  Record<
    | "onPointerDown"
    | "onPointerMove"
    | "onPointerUp"
    | "onPointerCancel"
    | "onPointerEnter"
    | "onPointerLeave",
    (e: PointerEvent<HTMLDivElement>) => void
  >
>;

interface RowProps {
  reading: ReactNode;
  children: ReactNode;
  /** What explains the chart: under it, beside the reading. */
  help?: ReactNode;
  plot?: PlotHandlers;
  plotRef?: Ref<HTMLDivElement>;
  className?: string;
}

function Row({ reading, children, help, plot, plotRef, className = "" }: RowProps) {
  return (
    <div className={`field-row ${className}`}>
      <div className="reading">{reading}</div>
      <div className={plot ? "plot interactive" : "plot"} ref={plotRef} {...plot}>
        {children}
      </div>
      {help}
    </div>
  );
}

/** A chart group's header and state: which chart, what it reads at the stake, open or closed. */
interface Group {
  id: ChartId;
  name: string;
  header: GroupHeader;
  open: boolean;
  onToggle: (id: ChartId) => void;
}

/**
 * A chart that opens and closes (MEDI-301). Its header is a button with the chart's name, its
 * reading at the stake and a short note, so a closed chart still says what it reads. Closed, only
 * the header shows.
 */
function GroupRow({
  group,
  reading,
  children,
  help,
  plot,
}: Pick<RowProps, "reading" | "children" | "help"> & { group: Group; plot: PlotHandlers }) {
  const bodyId = useId();
  const longest = LONGEST_HEADERS[useUnits()][group.id];
  return (
    <div className={`field-row chart-group${group.open ? "" : " closed"}`}>
      <div className="reading">
        <h3 className="row-heading group-head">
          <button
            type="button"
            className="group-toggle"
            aria-expanded={group.open}
            aria-controls={bodyId}
            onClick={() => group.onToggle(group.id)}
          >
            <span className="group-name">{group.name}</span>
            <span className="group-reading">
              <Held longest={longest.reading}>
                <Shown text={group.header.reading} />
              </Held>
            </span>
            <span className="group-note">
              <Held longest={longest.note}>{group.header.note}</Held>
            </span>
          </button>
        </h3>
        <div id={bodyId} className="group-body" hidden={!group.open}>
          {group.open ? reading : null}
        </div>
      </div>
      {group.open ? (
        <div className="plot interactive" {...plot}>
          {children}
        </div>
      ) : null}
      {help}
    </div>
  );
}

/**
 * One cell per local date, as wide as that date's hours on the charts' time scale, so each cell's
 * left edge is the charts' midnight line. Hidden from screen readers: the slider says the date.
 */
export function DayBand({ times, short = false }: { times: string[]; short?: boolean }) {
  const hours = times.length;
  return (
    <ol className={short ? "day-band short" : "day-band"} aria-hidden="true">
      {dayCells(times).map((cell) => {
        const [weekday, date] = dayBandWords(cell.date, short);
        return (
          <li key={cell.date} style={{ flexBasis: `${(cell.count / hours) * 100}%` }}>
            <span>{weekday}</span> <span>{date}</span>
          </li>
        );
      })}
    </ol>
  );
}

/**
 * The slider, one step an hour. It covers the hours on screen, so its thumb lines up with the stake.
 * While other hours are off screen (MEDI-916) a key goes past the last one shown, and so does a thumb
 * let go at an edge: `onReach` brings that hour in.
 */
function StakeSlider({
  id,
  ref,
  frame,
  onSlide,
  onReach,
  onKey,
}: {
  id: string;
  ref: RefObject<HTMLInputElement | null>;
  frame: Frame;
  onSlide: (hour: number) => void;
  onReach: (hour: number) => void;
  onKey: (key: KeyboardEvent<HTMLInputElement>) => void;
}) {
  const { view, hour, times } = frame;
  const window = {
    first: useLiveFirst(view),
    hours: view?.hours ?? times.length,
    total: times.length,
  };
  const box = sliderBox(edgeWidth(frame), window.hours, THUMB);
  // The browser says "change" once a finger lifts, or a screen reader has moved the slider by a step.
  const reach = useRef(onReach);
  useEffect(() => {
    reach.current = onReach;
  });
  useEffect(() => {
    const slider = ref.current;
    const onChange = () => reach.current(Number(slider?.value));
    slider?.addEventListener("change", onChange);
    return () => slider?.removeEventListener("change", onChange);
  }, [ref]);
  return (
    <input
      ref={ref}
      id={id}
      className="stake-slider"
      type="range"
      min={window.first}
      max={window.first + window.hours - 1}
      step={1}
      value={nearestShown(hour, window)}
      aria-valuetext={hourWords(times[hour] ?? "")}
      aria-describedby={`${id}-pin`}
      onChange={(e) => onSlide(Number(e.currentTarget.value))}
      onKeyDown={(e) => {
        onKey(e);
        if (!view || e.altKey || e.ctrlKey || e.metaKey) return;
        const next = keyedHour(e.key, hour, window);
        if (next === null) return;
        e.preventDefault();
        onSlide(next);
        onReach(next);
      }}
      style={
        {
          marginLeft: box.left,
          width: box.width,
          "--thumb": `${THUMB}px`,
        } as CSSProperties
      }
    />
  );
}

/** The three-way choice of days beside the section heading. */
function RangeChoice({ days, onChoose }: { days: RangeDays; onChoose: (days: RangeDays) => void }) {
  const name = useId();
  return (
    <fieldset className="range-choice">
      <legend className="visually-hidden">Days the hourly charts show</legend>
      {RANGES.map((n) => (
        <label key={n} className={n === days ? "range-option chosen" : "range-option"}>
          <input
            type="radio"
            name={name}
            value={n}
            checked={n === days}
            onChange={() => onChoose(n)}
          />
          {n} days
        </label>
      ))}
    </fieldset>
  );
}

const NO_LIGHT: ForecastLight = { hours: [], days: [] };

/**
 * Where a tap doesn't put the stake away (MEDI-819): a chart, its header, the stake row, and the
 * chances while a finger can swipe them (MEDI-916). The readings beside the charts do: on a phone they
 * are the only free space for many screens.
 */
const TAP_KEEPS_STAKE = ".interactive, .group-toggle, .field-sticky, .chart-window";

export function SnowField({
  hourly: allHours,
  days,
  start,
  nights: allNights = [],
  light = NO_LIGHT,
  startAsPhone = true,
  startWidth = PHONE_PLOT_WIDTH,
  startDays,
  startDay = null,
  probabilities,
  retry,
  savedModels = null,
  saveModels,
  startClosed = DEFAULT_CLOSED,
  startChoices = {},
  startNow = null,
  elevation,
  otherElevations = [],
  elevationSwitch = null,
  forecastAt = null,
}: {
  /**
   * Every hour the page has, up to 14 days. The reader's range picks the first 3, 7 or 14; on a phone
   * it is how many days fit on the screen, and a swipe shows the rest (MEDI-916).
   */
  hourly: HourlyForecast;
  days: SnowDay[];
  start: number;
  /** Night as [from, to] in hours from the first hour: each sunset to the next sunrise. */
  nights?: [number, number][];
  /** Bluebird to Socked in for each hour and date (MEDI-661). Without it the strip has no data. */
  light?: ForecastLight;
  /** The layout of the first render, before the browser is measured. */
  startAsPhone?: boolean;
  /** The charts' width in px on the first render. Only tests pass this. */
  startWidth?: number | undefined;
  /**
   * The range of the first render when the device holds no choice. Without it the range follows
   * the width: 3 days on phones, 7 above. Only tests pass this.
   */
  startDays?: RangeDays | undefined;
  /**
   * The day chosen in another view, which the first range shows (MEDI-706), or on a phone the charts
   * open scrolled to.
   */
  startDay?: string | null;
  /**
   * The chart groups closed on the first render: snow depth unless a test says
   * otherwise. After it, the reader's saved choice replaces them. Only tests pass this.
   */
  startClosed?: readonly ChartId[] | undefined;
  /** The likely range and the chances. Without them the field shows the model lines alone. */
  probabilities?: ProbabilityPanel | undefined;
  /** "Try again" after the range failed. Without it a failure has no button. */
  retry?: RangeRetry | undefined;
  /**
   * The account's choice of models (MEDI-428), which the first render draws. Without one the device's own
   * choice replaces "every line on" after the first render.
   */
  savedModels?: SavedModels | null | undefined;
  /** Saves a new choice to the account. Without it a choice stays on the device. */
  saveModels?: SaveModels | undefined;
  /**
   * The model family of the first render. After it, the reader's saved choice wins when the
   * device holds one. Only tests pass this.
   */
  startChoices?: Partial<ChartChoices>;
  /**
   * The clock for the first render, in milliseconds since 1970. Without it the current-hour line
   * waits for the browser's clock, so the server's and the browser's first render match.
   */
  startNow?: number | null | undefined;
  /**
   * The point's elevation in feet, for the freezing level chart's dashed line (MEDI-303). Without
   * it the chart draws no dashed line.
   */
  elevation?: number | undefined;
  /** The area's other elevations' snow totals, drawn on the snow total chart (MEDI-653). */
  otherElevations?: readonly ElevationLine[];
  /** The elevation switch, which sticks with the stake row (MEDI-653); null with one elevation. */
  elevationSwitch?: ReactNode;
  /** When Medi got the weather forecast, under the heading (MEDI-756). */
  forecastAt?: Dated | null;
}) {
  const { ref, width, phone } = usePlotSize(startAsPhone, startWidth);
  const units = useUnits();
  const longest = LONGEST[units];
  const degrees = `°${temperatureUnit(units)}`;
  const windUnit = ` ${speedUnit(units)}`;
  const room = edgeRoom(units);
  // The range: the reader's saved choice once the browser has read it, else the width's default
  // (MEDI-301). A day chosen on Overview past the range also sets it, without saving it. Every chart, the day band and the slider take the range's first hours.
  const [savedRange, setSavedRange] = useState<RangeDays | null>(null);
  // Set when a phone turns to a wider layout: the range that holds the chosen time (MEDI-916).
  const [widened, setWidened] = useState<RangeDays | null>(null);
  const picked = savedRange ?? startDays ?? defaultRange(phone);
  const span = !phone && widened !== null && widened > picked ? widened : picked;
  const dates = useMemo(() => days.map((d) => d.date), [days]);
  // How many hours a range fits on the screen, and how many the charts then have: on a phone every
  // one, past the screen's edges (MEDI-916).
  const fits = (range: RangeDays) => rangeHours(allHours.times, dates, range);
  const reached = (times: string[], on: string[]) => rangeHours(times, on, phone ? 14 : span);
  const hours = reached(allHours.times, dates);
  const hourly = useMemo(() => firstHours(allHours, hours), [allHours, hours]);
  const size = { hours: fits(span), total: hours };
  const [left, setLeft] = useState(() => firstShowing(hourly.times, startDay, size));
  const shownHours = { first: clampFirst(left, size), ...size };
  const scrolls = size.hours < hours;
  const scroll = useChartScroll(scrolls ? shownHours : null, width, setLeft);
  const reach = (to: number) => {
    if (scrolls) scroll.jump(bringIntoView(to, { ...shownHours, first: Math.round(scroll.at()) }));
  };
  // The chosen time, pinned or following the pointer (MEDI-622); pinned-time.ts holds the rule.
  const [time, setTime] = useState<ChosenTime>({ hour: start, pinned: false });
  // Whether the stake's line, dots and cards are drawn (MEDI-819): hidden at first, except on a day
  // the reader chose in another view.
  const [overlay, setOverlay] = useState<Overlay>({
    ...NO_OVERLAY,
    kept: startDay !== null && allHours.times[start]?.slice(0, 10) === startDay,
  });
  const send = useCallback((event: TimeEvent) => {
    setTime((t) => nextTime(t, event));
    setOverlay((o) => nextOverlay(o, event));
  }, []);
  useOutsidePress(TAP_KEEPS_STAKE, (mouse) => send({ kind: "outside", mouse }));
  const [wasPhone, setWasPhone] = useState(phone);
  // The data was loaded again: the hour counts from the old first hour, so it moves to the same
  // date and hour in the new ones before anything is drawn. A pin goes with it, unless that hour is
  // gone or the forecast is now for another elevation.
  const [drawn, setDrawn] = useState({ times: allHours.times, dates, elevation });
  if (drawn.times !== allHours.times || drawn.elevation !== elevation) {
    const last = drawn.times[clampHour(time.hour, reached(drawn.times, drawn.dates))];
    const next = hourAfterReload(last, allHours.times, start);
    send({ kind: "move", hour: next });
    if (allHours.times[next] !== last || drawn.elevation !== elevation) send({ kind: "release" });
    setLeft(hourAfterReload(drawn.times[shownHours.first], allHours.times, 0));
    setDrawn({ times: allHours.times, dates, elevation });
  } else if (wasPhone === phone && time.pinned && time.hour >= hours) {
    // The pinned hour is past the range's end. Not asked while the layout changes: see below.
    send({ kind: "release" });
  }
  // A wider layout ends at the range's last day. A day reached on the phone stays in it, pin and all.
  if (wasPhone !== phone) {
    setWasPhone(phone);
    const chosen = allHours.times[time.hour]?.slice(0, 10) ?? "";
    setWidened(phone ? null : rangeShowing(dates, picked, chosen));
  }
  // A stake past the range's end sits on its last hour.
  const hour = clampHour(time.hour, hours);
  const { pinned } = time;
  const chooseRange = (next: RangeDays) => {
    setSavedRange(next);
    setWidened(null);
    writeRange(storage(), next);
    send({ kind: "release" });
    if (!phone) send({ kind: "move", hour: clampHour(time.hour, fits(next)) });
    // The chosen time stays on the screen if it was there.
    else if (nearestShown(hour, shownHours) === hour) {
      setLeft(bringIntoView(hour, { first: shownHours.first, hours: fits(next), total: hours }));
    }
  };
  // Which chart groups are closed: snow depth at first, then the reader's saved choice.
  const [closed, setClosed] = useState<ChartId[]>([...startClosed]);
  const toggleGroup = (id: ChartId) => setClosed(toggleClosed(closed, id, storage()));
  // The stake's day goes in the address, so Overview marks it and the next view opens on it.
  const report = useStakeReport();
  const stakeDate = hourly.times[hour]?.slice(0, 10) ?? null;
  useEffect(() => {
    report?.(stakeDate);
  }, [report, stakeDate]);
  // Escape releases the pin from anywhere on the page, unless something else uses the key. A control
  // that closes with it calls preventDefault, and the window hears it after them. An open dialog
  // can't: that would stop the browser closing it, and the key may not land inside it.
  useEffect(() => {
    if (!pinned) return;
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key !== "Escape" || e.defaultPrevented) return;
      if (!document.querySelector("dialog[open]")) send({ kind: "release" });
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [pinned, send]);
  // Release goes with the pin. If the keyboard was on it, it goes to the slider, not to the page's
  // top. Before the browser paints: after that, a hidden button has already lost the focus.
  const sliderRef = useRef<HTMLInputElement>(null);
  const releaseRef = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    if (!pinned && releaseRef.current && document.activeElement === releaseRef.current) {
      sliderRef.current?.focus({ preventScroll: true });
    }
  }, [pinned]);
  const [now, setNow] = useState<number | null>(startNow);
  useEffect(() => {
    const tick = () => setNow(Date.now());
    tick();
    const timer = setInterval(tick, 60_000);
    return () => clearInterval(timer);
  }, []);
  const [hidden, setHidden] = useState<string[]>(() => modelChoices.start(savedModels) ?? []);
  // The page's data was loaded again: the account may have a newer choice, from another device. When it
  // has none, or couldn't be read this time, the charts stay as they are.
  const [savedDrawn, setSavedDrawn] = useState(savedModels);
  if (savedDrawn !== savedModels) {
    setSavedDrawn(savedModels);
    if (savedModels) {
      // Also without a list: it says whose page this is.
      const next = modelChoices.start(savedModels);
      if (savedModels.hidden) setHidden(next ?? hidden);
    }
  }
  const notSaved = useSyncExternalStore(modelChoices.subscribe, modelChoices.failure, () => null);
  /** Draws a choice already kept on the device, then saves it to the account. */
  const chooseLines = (next: string[]) => {
    setHidden(next);
    if (saveModels) modelChoices.change(next, saveModels);
  };
  const [openCard, setOpenCard] = useState<string | null>(null);
  const toggleLine = (id: string) => chooseLines(toggleAndKeep(hidden, id, storage()));
  const soloLine = (id: string) =>
    chooseLines(
      keep(
        pressName(
          hidden,
          hourly.models.map((m) => m.id),
          id,
        ),
        storage(),
      ),
    );
  const showAllLines = () => chooseLines(keep([], storage()));
  const hiddenSet = new Set(hidden);
  const shown = showOnly(hourly, hiddenSet);
  const someHidden = shown.models.length < hourly.models.length;
  // The model family, like the lines, starts from the default so the server's and the browser's first
  // render match, then takes the reader's saved choice (MEDI-300).
  const [choices, setChoices] = useState<ChartChoices>({ ...DEFAULT_CHOICES, ...startChoices });
  const choose = (next: ChartChoices) => {
    setChoices(next);
    writeChoices(storage(), next);
  };
  const ready = probabilities?.status === "ready" ? probabilities.view : null;
  const ensemble = ready ? pickEnsemble(ready, choices.ensemble) : null;
  // The explainer starts open on a phone that hasn't shown it, and closed after that (MEDI-654).
  const [helpOpen, setHelpOpen] = useState(true);
  // After the first render, what this browser has saved replaces the starting choices. Once: after
  // that they are the reader's, and the effect runs again when a view that was hidden while another
  // loaded is shown again (view-change.tsx).
  const savedRead = useRef(false);
  useEffect(() => {
    if (savedRead.current) return;
    savedRead.current = true;
    const store = storage();
    const range = readRange(store);
    // `phone` is the server's guess until the browser has measured, so this asks again.
    if (matchMedia(PHONE_QUERY).matches) {
      setSavedRange(range);
      setLeft(firstShowing(hourly.times, startDay, { ...size, hours: fits(range ?? span) }));
    } else setSavedRange(firstRange(range, dates, startDay));
    setClosed(readClosed(store));
    // The account's choice, even an empty one, wins over an older one in this browser.
    if (!savedModels?.hidden) setHidden((started) => hiddenAfterLoad(started, store));
    const saved = readChoices(store);
    if (saved) setChoices(saved);
    if (readHelpSeen(store)) setHelpOpen(false);
  }, []);
  const helpShown = phone && ensemble !== null;
  useEffect(() => {
    if (helpShown) writeHelpSeen(storage());
  }, [helpShown]);
  // Once the range is drawn, its key says what the blue bands are, and this note would contradict it.
  const shading = ensemble
    ? ""
    : shadingText(shown.models.filter((m) => m.inConsensus).map((m) => m.name));
  // The bands cover every hour the page has; the charts draw the range's.
  const snowBands = ensemble ? ensemble.snowTotal.slice(0, hours) : null;
  const gustBands = ensemble?.hasGust ? ensemble.gust.slice(0, hours) : null;
  const temperatureBands = ensemble?.hasTemperature ? ensemble.temperature.slice(0, hours) : null;
  const adjustedBands = ensemble?.adjusted?.snowTotal.slice(0, hours) ?? null;
  // The key and the explainer sit by the first open chart that draws the range. With none open they
  // stay by the chances, which come from the same runs, so the choice of model family is never lost.
  const helpAt: ChartId | "chances" =
    (
      [
        ["snow", snowBands],
        ["temperature", temperatureBands],
        ["wind", gustBands],
      ] as const
    ).find(([id, bands]) => bands && !closed.includes(id))?.[0] ?? "chances";
  const helpFor = (id: ChartId | "chances") =>
    ready && ensemble && id === helpAt ? (
      <RangeHelp
        view={ready}
        ensemble={ensemble}
        line={shown.models[0]?.key}
        phone={phone}
        open={helpOpen}
        onOpen={setHelpOpen}
        onChoose={(id) => choose({ ensemble: id })}
      />
    ) : null;
  const sliderId = useId();
  // The whole drawing's width: as wide as the screen when every hour fits on it.
  const wide = scrolls ? xAt(hours, width, size.hours) : width;
  const frame: Frame = {
    width: wide,
    x: (i) => xAt(i, wide, hours),
    times: hourly.times,
    hour,
    now: now === null ? null : nowHour(hourly.times, now),
    pinned,
    nights: nightsWithin(allNights, hours),
    view: scrolls ? { ...shownHours, width, live: scroll.live } : null,
  };
  // The raw and the adjusted chart share one scale, so their bands compare by eye.
  const snowScale = snowBands && [
    ...onScreen(frame, snowBands),
    ...onScreen(frame, adjustedBands ?? []),
  ];
  const read = readingsAt(shown, hour, units);
  const headers = groupHeaders(read, units);
  const stakeTime = hourLabelParts(hourly.times[hour] ?? "");
  const blocks = snowBlocks(shown);
  const gustNoteText = noGustNote(hourly);
  const sky = skyDetails(read.sky);
  // The weather row reads every model in consensus, whichever lines are on (MEDI-427).
  const weather = useMemo(() => {
    const perHour = wide / Math.max(1, hours);
    return weatherCells(
      hourly,
      nightsWithin(allNights, hours),
      weatherCellHours(perHour),
      Math.ceil(WEATHER_CELL_MIN_PX / perHour),
    );
  }, [hourly, allNights, wide, hours]);
  const lights = useMemo(() => lightCells(weather, light.hours), [weather, light]);
  const weatherNow = weatherReading(weather, hourly.precipChance, hour);
  const group = (id: ChartId, name: string): Group => ({
    id,
    name,
    header: headers[id],
    open: !closed.includes(id),
    onToggle: toggleGroup,
  });
  const words = ensemble
    ? {
        snow: snowWords(ensemble.snowTotal[hour] ?? null, units),
        gust: gustWords(ensemble.gust[hour] ?? null, units),
        temperature: temperatureWords(ensemble.temperature[hour] ?? null, units),
        adjusted: snowWords(ensemble.adjusted?.snowTotal[hour] ?? null, units),
      }
    : null;
  const modelsSay = someHidden ? "Models shown say" : "Models say";

  const pressAt = (e: PointerEvent<HTMLDivElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    const mouse = e.pointerType === "mouse";
    // The press on the whole drawing, which a phone may show a part of.
    const whole = scrolls ? xAt(hours, rect.width, size.hours) : rect.width;
    const first = scroll.at();
    const x = e.clientX - rect.left + xAt(first, whole, hours);
    return {
      hour: nearestShown(hourAt(x, whole, hours), { ...shownHours, first: Math.round(first) }),
      mouse,
      onMarker: onMarker(x, hour, whole, hours, mouse),
    };
  };
  const plot = usePlotPointer(
    (e) => send({ kind: "point", ...pressAt(e) }),
    (e) => {
      if (!scroll.caught()) send({ kind: "click", ...pressAt(e) });
    },
    () => send({ kind: "leave" }),
    () => send({ kind: "enter" }),
    !scrolls,
  );

  const card = (id: ChartId, values: ReactNode) =>
    phone ? null : (
      <StakeCard frame={frame} room={room[id]} label={read.label}>
        {values}
      </StakeCard>
    );

  const others = elevationTotals(otherElevations, shown, units);
  // The average's dotted line shows without the bands, or against the other elevations' lines.
  const averageShown = !ensemble || others.length > 0;

  return (
    <>
      <div className="field-head">
        <h2 id="field-heading">Hour by hour</h2>
        <RangeChoice days={span} onChoose={chooseRange} />
      </div>
      {forecastAt ? (
        <p className="field-quiet">
          <FreshnessLine what="Weather forecast from" at={forecastAt} />
        </p>
      ) : null}
      <HowToRead>
        <p>
          Point at a chart or move the slider to read every chart at that hour. Click or tap a chart
          to pin the time.
          {scrolls ? " Swipe a chart sideways to see more days." : null}
        </p>
        <p>{COARSE_NOTE}</p>
        {ensemble ? (
          <>
            <p>
              The likely range comes from many runs of each model. They use a coarse grid, about{" "}
              {ENSEMBLE_GRID_KM} km across, so they can miss local mountain effects, such as snow a
              ridge squeezes out or blocks. The model lines include finer-grid models.
            </p>
            <p>{ANCHOR_NOTE}</p>
          </>
        ) : null}
      </HowToRead>
      <div className="field-board">
        {shading ? <p className="field-quiet">{shading}</p> : null}
        {probabilities ? (
          <RangeStatus panel={probabilities} ensemble={ensemble} retry={retry} />
        ) : null}
        {/* The hourly charts. The stake row and the model key stick to the top of the screen while
          they scroll past, and let go after the last one (MEDI-282, MEDI-422). The stake is always
          laid out, and globals.css fades it out. Only the keyboard's focus shows it: a mouse that
          presses a button here is reading something else. */}
        <div
          ref={scroll.root}
          className="field-hours"
          data-cut={scrolls ? cutWords(shownHours) : undefined}
          {...scroll.handlers}
          data-stake={overlayShown(overlay, pinned) ? "shown" : "hidden"}
          onFocus={(e) => {
            if (e.target.matches(":focus-visible")) send({ kind: "focus" });
          }}
          onBlur={(e) => {
            if (!e.currentTarget.contains(e.relatedTarget)) send({ kind: "blur" });
          }}
        >
          <div className="field-sticky">
            {elevationSwitch}
            <Row
              className="row-slider"
              plotRef={ref}
              reading={
                <>
                  <label className="row-heading" htmlFor={sliderId}>
                    Snow stake hour
                  </label>
                  {/* One line that never wraps, so the pinned block keeps its height as the
                    stake moves (MEDI-423). A narrow column drops the weekday, never the date. */}
                  <div className="stake-when">
                    <p className="large-reading stake-time">
                      <span className="stake-weekday">{stakeTime.weekday} </span>
                      {stakeTime.dateTime}
                    </p>
                    {/* Always laid out and only unseen without a pin, so pinning moves nothing. */}
                    <div className={pinned ? "stake-pin" : "stake-pin off"}>
                      <span aria-hidden="true">Pinned</span>
                      <button
                        ref={releaseRef}
                        type="button"
                        aria-label="Release the pinned time"
                        onClick={() => send({ kind: "release" })}
                      >
                        Release
                      </button>
                    </div>
                    <span className="visually-hidden" role="status">
                      {pinned ? "Time pinned" : ""}
                    </span>
                  </div>
                </>
              }
            >
              <StakeSlider
                ref={sliderRef}
                id={sliderId}
                frame={frame}
                onSlide={(to) => send({ kind: "slide", hour: to })}
                onReach={reach}
                onKey={(e) => {
                  // A mouse can have put the focus here; from now on the keyboard is using it.
                  send({ kind: "focus" });
                  if (e.key === "Enter" && !e.repeat) send({ kind: "toggle", hour });
                }}
              />
              <span id={`${sliderId}-pin`} className="visually-hidden">
                Enter pins or releases the time.
              </span>
              <Scrolled view={frame.view} width={frame.width}>
                <DayBand times={hourly.times} short={span === 14} />
              </Scrolled>
            </Row>
            <ModelKey
              models={hourly.models}
              hidden={hidden}
              open={openCard}
              onToggle={toggleLine}
              onName={soloLine}
              onShowAll={showAllLines}
              onOpen={setOpenCard}
              failure={notSaved}
            />
          </div>

          {/* Always open, so it has no group header (MEDI-427). */}
          <Row
            className="row-weather"
            plot={plot}
            reading={
              <>
                <h3 className="row-heading">Weather and light</h3>
                <p className="large-reading">
                  <Held longest={LONGEST_WEATHER.words}>
                    <Shown text={weatherNow.word} />
                  </Held>
                </p>
                <p className="field-quiet">
                  <Held longest={[LONGEST_WEATHER.chance]}>{weatherNow.chance}</Held>
                </p>
                <p className="field-quiet">
                  <Held longest={LONGEST_HOUR_LIGHT}>
                    Light: <Shown text={hourLightWord(light.hours[hour])} />
                  </Held>
                </p>
                <LightKey />
              </>
            }
          >
            <Scrolled view={frame.view} width={frame.width}>
              <WeatherRow frame={frame} cells={weather} />
              <LightStrip width={frame.width} x={frame.x} cells={lights}>
                <Midnights frame={frame} top={0} bottom={LIGHT_STRIP_PX} />
                <NowLine frame={frame} top={0} bottom={LIGHT_STRIP_PX} />
                <StakeLine frame={frame} top={0} bottom={LIGHT_STRIP_PX} />
              </LightStrip>
            </Scrolled>
            <LightByDay days={light.days.slice(0, dayCells(hourly.times).length)} />
          </Row>

          {ensemble ? (
            <Row
              className="row-chances"
              help={helpFor("chances")}
              reading={
                <>
                  <h3 className="row-heading">Chance of snow by day</h3>
                  <p className="field-quiet">
                    From {ensemble.name}. A dash means the runs don&apos;t cover the whole day.
                    {span === 14 ? " The numbers under each row are percent." : null}
                  </p>
                </>
              }
            >
              {ensemble.adjusted ? <p className="chance-set">Raw</p> : null}
              <ChanceRows days={ensemble.days} frame={frame} date={stakeDate} short={span === 14} />
              {ensemble.adjusted ? (
                <>
                  <p className="chance-set">Adjusted for terrain</p>
                  <ChanceRows
                    days={ensemble.adjusted.days}
                    frame={frame}
                    date={stakeDate}
                    short={span === 14}
                    adjusted
                  />
                  <p className="field-quiet chance-note">{ensemble.adjusted.note}</p>
                </>
              ) : ensemble.unadjustedNote ? (
                <p className="field-quiet chance-note">{ensemble.unadjustedNote}</p>
              ) : null}
            </Row>
          ) : null}

          <GroupRow
            group={group("snow", "Snow total")}
            plot={plot}
            help={helpFor("snow")}
            reading={
              // The same lines at every hour (MEDI-620): past a model's end its total is a dash.
              <>
                <ModelReadings models={read.snow.models} />
                {words ? (
                  <p className="field-quiet band-reading">
                    <Held longest={[`Most likely ${longest.snowSpan}`]}>
                      <LikelyText words={words.snow} />
                    </Held>
                  </p>
                ) : null}
                <p className="field-quiet">
                  <Held
                    longest={[
                      averageShown
                        ? `${modelsSay} ${longest.snowSpan}, average ${longest.snow} (dotted)`
                        : `${modelsSay} ${longest.snowSpan}`,
                    ]}
                  >
                    {modelsSay} <Shown text={read.snow.range} />
                    {averageShown ? (
                      <>
                        , average <Shown text={read.snow.middle} /> (dotted)
                      </>
                    ) : null}
                  </Held>
                </p>
                {others.map(({ feet, name, values }) => {
                  const total = values[hour] ?? null;
                  const text =
                    total === null ? null : length(total, { system: units, rounding: "tenths" });
                  return (
                    <p key={feet} className="field-quiet">
                      <Held longest={[`At ${name}, average ${longest.snow} (thin grey)`]}>
                        At <Measure text={name} />, average <Shown text={text} /> (thin grey)
                      </Held>
                    </p>
                  );
                })}
                <p className="field-quiet">
                  <Held longest={longest.snowMath}>
                    <MeasureMetric text={read.snowMath ?? ""} />
                  </Held>
                </p>
              </>
            }
          >
            <SnowChart
              frame={frame}
              hourly={shown}
              others={others}
              elevation={elevation}
              phone={phone}
              bands={snowBands}
              scaleBands={snowScale}
            />
            {card(
              "snow",
              <>
                <ModelCard models={read.snow.models} />
                {words ? (
                  <strong>
                    <LikelyText words={words.snow} />
                  </strong>
                ) : null}
              </>,
            )}
          </GroupRow>

          {/* The bands behind the adjusted chances (MEDI-633). They open and close with the snow total,
            and the raw bands above stay the main ones. */}
          {adjustedBands && words && !closed.includes("snow") ? (
            <Row
              plot={plot}
              reading={
                <>
                  <h3 className="row-heading">Snow total, adjusted for terrain</h3>
                  <p className="field-quiet band-reading">
                    <Held longest={[`Most likely ${longest.snowSpan}`]}>
                      <LikelyText words={words.adjusted} />
                    </Held>
                  </p>
                  <p className="field-quiet">
                    From the same runs as the adjusted chances of snow by day. The model lines are
                    not adjusted, so they are not drawn here.
                  </p>
                </>
              }
            >
              <SnowChart
                frame={frame}
                hourly={shown}
                phone={phone}
                lines={false}
                bands={adjustedBands}
                scaleBands={snowScale}
              />
              {card(
                "snow",
                <strong>
                  <LikelyText words={words.adjusted} />
                </strong>,
              )}
            </Row>
          ) : null}

          <GroupRow
            group={group("snowfall", "Snowfall per 6 hours")}
            plot={plot}
            reading={
              <>
                <LargeReading text={read.snowfall.range} longest={longest.blockSpan} />
                <p className="field-quiet">Pale bar: the highest model. Bright bar: the lowest.</p>
                <p className="field-quiet">
                  <Held longest={[longest.blockWater]}>
                    <MeasureMetric text={read.snowfall.water ?? ""} />
                  </Held>
                </p>
                <p className="field-quiet">
                  <Held longest={[longest.blockRain]}>
                    <MeasureMetric text={read.snowfall.rain ?? ""} />
                  </Held>
                </p>
              </>
            }
          >
            <SnowfallChart frame={frame} blocks={blocks} />
            {card(
              "snowfall",
              <>
                <strong>{read.snowfall.range ?? "—"}</strong>
                {read.snowfall.water ? <p>{read.snowfall.water}</p> : null}
                {read.snowfall.rain ? <p>{read.snowfall.rain}</p> : null}
              </>,
            )}
          </GroupRow>

          <GroupRow
            group={group("temperature", "Temperature")}
            plot={plot}
            help={helpFor("temperature")}
            reading={
              <>
                <ModelReadings models={read.temperature.models} unit={degrees} />
                <p className="field-quiet">
                  <Held longest={[`${modelsSay} ${longest.temperatureSpan}${degrees}`]}>
                    {modelsSay} <Shown text={read.temperature.range} unit={degrees} />
                  </Held>
                </p>
                {temperatureBands && words ? (
                  <p className="field-quiet band-reading">
                    <Held longest={[`Most likely ${longest.temperatureBand}${degrees}`]}>
                      <LikelyText words={words.temperature} unit={degrees} />
                    </Held>
                  </p>
                ) : null}
                {ready && ensemble && temperatureNote(ready, ensemble) ? (
                  <p className="field-quiet">{temperatureNote(ready, ensemble)}</p>
                ) : null}
                {/* Without bands the models' shading stays, and the note above the charts is gone. */}
                {ensemble && !temperatureBands && shown.temperature.some((s) => s !== null) ? (
                  <p className="field-quiet">Shading: the lowest to the highest model.</p>
                ) : null}
                <p className="field-quiet">
                  <Held longest={[`Dotted line: ${longest.feelsLike}`, NO_FEELS_LIKE]}>
                    {read.temperature.feelsLike
                      ? `Dotted line: ${read.temperature.feelsLike}`
                      : NO_FEELS_LIKE}
                  </Held>
                </p>
              </>
            }
          >
            <TemperatureChart frame={frame} hourly={shown} bands={temperatureBands} />
            {card(
              "temperature",
              <>
                <ModelCard models={read.temperature.models} unit={degrees} />
                {temperatureBands && words ? (
                  <strong>
                    <LikelyText words={words.temperature} unit={degrees} />
                  </strong>
                ) : null}
                {read.temperature.feelsLike ? <p>{read.temperature.feelsLike}</p> : null}
              </>,
            )}
          </GroupRow>

          <GroupRow
            group={group("freezing", "Freezing level")}
            plot={plot}
            reading={
              <>
                {!read.freezing.sent ? (
                  <p className="field-quiet">No model sends the freezing level for this point.</p>
                ) : (
                  <ModelReadings models={read.freezing.models} />
                )}
                <p className="field-quiet">
                  The height where it is <Measure text={fullTemperature(32, units)} />. Where a line
                  is above the dashed line, rain can reach this point.
                </p>
              </>
            }
          >
            {elevation === undefined ? null : (
              <FreezingChart frame={frame} hourly={shown} elevation={elevation} />
            )}
            {elevation !== undefined && read.freezing.sent
              ? card("freezing", <ModelCard models={read.freezing.models} />)
              : null}
          </GroupRow>

          <GroupRow
            group={group("wind", "Wind gusts")}
            plot={plot}
            help={helpFor("wind")}
            reading={
              <>
                <LargeReading text={read.wind.speed} unit={windUnit} longest={longest.wind} />
                <p className="field-quiet">
                  <Held
                    longest={LONGEST_HEADERS[units].wind.note.map((from) => `${from}. ${WIND_KEY}`)}
                  >
                    {headers.wind.note}. {WIND_KEY}
                  </Held>
                </p>
                {read.wind.gusts.length > 0 ? (
                  <ModelReadings models={read.wind.gusts} unit={windUnit} />
                ) : (
                  <p className="field-quiet">Gusts not given</p>
                )}
                {gustNoteText ? <p className="field-quiet">{gustNoteText}</p> : null}
                {gustBands && words ? (
                  <p className="field-quiet band-reading">
                    <Held longest={[`Gusts most likely ${longest.gustSpan}${windUnit}`]}>
                      <LikelyText lead="Gusts most likely" words={words.gust} unit={windUnit} />
                    </Held>
                  </p>
                ) : null}
                {ready && ensemble && gustNote(ready, ensemble) ? (
                  <p className="field-quiet">{gustNote(ready, ensemble)}</p>
                ) : null}
              </>
            }
          >
            <WindChart frame={frame} hourly={shown} bands={gustBands} />
            {card(
              "wind",
              <>
                <strong>
                  {read.wind.speed === null ? "—" : `Wind ${read.wind.speed}${windUnit}`}
                </strong>
                {read.wind.gusts.length > 0 ? (
                  <ModelCard models={read.wind.gusts} unit={windUnit} />
                ) : (
                  <p>{read.wind.gust.replace(/^g/, "G")}</p>
                )}
                {gustBands && words ? (
                  <p>
                    <LikelyText lead="Gusts most likely" words={words.gust} unit={windUnit} />
                  </p>
                ) : null}
              </>,
            )}
          </GroupRow>

          <GroupRow
            group={group("sky", "Sky")}
            plot={plot}
            reading={
              <>
                <LargeReading text={read.sky.word} longest={longest.sky} />
                <p className="field-quiet">
                  <Held longest={longest.skyDetails}>
                    <Measure text={sky ?? ""} />
                  </Held>
                </p>
                <p className="field-quiet">
                  Cloud at high, middle and low levels, every 3 hours. Brighter means more cloud.
                </p>
              </>
            }
          >
            <SkyChart frame={frame} hourly={hourly} />
            {card(
              "sky",
              <>
                <strong>{read.sky.word ?? "—"}</strong>
                {sky ? <p>{sky}</p> : null}
              </>,
            )}
          </GroupRow>

          {read.depth ? (
            <GroupRow
              group={group("depth", "Snow depth")}
              plot={plot}
              reading={
                <>
                  <ModelReadings models={read.depth.models} />
                  <p className="field-quiet">
                    Each model&apos;s estimate for its grid square, not a measurement. It can be far
                    from the depth at this point. Shading: the lowest to the highest model.
                  </p>
                </>
              }
            >
              <DepthChart frame={frame} hourly={shown} />
              {card("depth", <ModelCard models={read.depth.models} />)}
            </GroupRow>
          ) : null}
        </div>
        <LightMeanings />
      </div>
    </>
  );
}

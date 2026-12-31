"use client";

// The snow field (design.md: The snow field): every model's hourly rows on one time axis, drawn as
// plain SVG at the measured pixel width so text never shrinks, with a snow stake that reads every
// model at the chosen hour. Chance bands from the ensembles sit behind the model lines on the snow
// total and gust rows, and each layer can be switched off (MEDI-91, MEDI-300). The rules live in
// stake.ts, hourly-charts.ts, probabilities.ts, chart-geometry.ts and lib/chart-choices.ts; this
// file draws. MEDI-303 added snowfall per 6 hours, feels-like, freezing level, gusts by model and sky.

import {
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type PointerEvent,
  type ReactNode,
  type Ref,
} from "react";
import { bandPath, linearScale, linePath, markStep, niceDomain } from "./chart-geometry";
import { Measure } from "../../components/measure";
import { spokenLengths, tickLabel, type LengthKind } from "../../lib/units";
import {
  DEFAULT_CHOICES,
  readChoices,
  writeChoices,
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
  BANDS,
  COMBINED_ID,
  ENSEMBLE_GRID_KM,
  chanceRows,
  type AdjustedChances,
  chanceText,
  gustNote,
  gustWords,
  pickEnsemble,
  snowWords,
  type Band,
  type BandWords,
  type EnsembleView,
  type ProbabilityView,
} from "./probabilities";
import { LineSample, ModelKey } from "./model-key";
import { usePlotPointer } from "./plot-pointer";
import { useStakeLink } from "./stake-link";
import {
  endHour,
  endLabelBaselines,
  endLabels,
  hiddenAfterLoad,
  keep,
  lineNames,
  pressName,
  toggleAndKeep,
} from "./model-lines";
import { endSnowTotals, lateSnowWords, SKILL_DAYS } from "./long-range";
import {
  COARSE_NOTE,
  RANGES,
  clampHour,
  dayBandWords,
  chanceCellText,
  defaultRange,
  PHONE_QUERY,
  rangeShowing,
  groupHeaders,
  nightsWithin,
  rangeHours,
  DEFAULT_CLOSED,
  LATE_SNOW_NOTE,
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
  depthModels,
  dotOrder,
  hourAfterReload,
  hourAt,
  hourLabelParts,
  hourWords,
  FREEZING_LABEL_WIDTH,
  FREEZING_LEFT_X,
  LABEL_INSET,
  LONGEST,
  SOLID_NOTES,
  SCALE_LABEL_WIDTH,
  labelSide,
  midnightHours,
  solidLabelRight,
  stakeHourOn,
  nowHour,
  readingsAt,
  sliderBox,
  snowTicks,
  snowTop,
  xAt,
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

function usePlotSize(startAsPhone: boolean) {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(PHONE_PLOT_WIDTH);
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
  /** Whether the stake's readout box is drawn over the charts (not on phones). */
  card: boolean;
  /** Night, from each sunset to the next sunrise, as [from, to] in hours (MEDI-301). */
  nights: [number, number][];
}

/** A chart's drawing. Night columns go first, behind the gridlines and the data. */
function Svg({
  frame,
  height,
  children,
  nights = true,
}: {
  frame: Frame;
  height: number;
  children: ReactNode;
  nights?: boolean;
}) {
  return (
    <svg
      width={frame.width}
      height={height}
      viewBox={`0 0 ${frame.width} ${height}`}
      aria-hidden="true"
    >
      {nights ? <Nights frame={frame} height={height} /> : null}
      {children}
    </svg>
  );
}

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
 * Tick values above their gridlines, drawn over the data. The unit is on the top one only. A chart
 * of snow, water or depth passes `length` and no unit: its ticks are inches and go through the
 * unit formatter, number and unit together.
 */
function TickLabels({
  frame,
  y,
  ticks,
  unit = "",
  length,
  side: preferred = "right",
  format,
}: {
  frame: Frame;
  y: (v: number) => number;
  ticks: number[];
  unit?: string;
  length?: LengthKind;
  side?: "left" | "right";
  /** The number's text, for a scale such as feet that needs a thousands comma. */
  format?: (t: number) => string;
}) {
  const side = labelSide(
    frame.x(frame.hour),
    frame.width,
    SCALE_LABEL_WIDTH,
    preferred,
    frame.card,
  );
  return (
    <g>
      {ticks.map((t, i) => (
        <text
          key={t}
          className="tick"
          x={side === "left" ? LABEL_INSET : frame.width}
          y={y(t) - 5}
          textAnchor={side === "left" ? "start" : "end"}
        >
          {length
            ? tickLabel(t, i === ticks.length - 1, { kind: length })
            : `${format ? format(t) : t}${i === ticks.length - 1 ? unit : ""}`}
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
  return <line className="stake-line" x1={x} x2={x} y1={top} y2={bottom} />;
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

/**
 * Each drawn line's name in its colour (MEDI-422): at the right edge for a line that runs to the
 * end, or "<name> ends" where a model's run stops. model-lines.ts picks the places and, when the
 * right edge is too crowded, which names show.
 */
function LineLabels({
  frame,
  y,
  lines,
  top,
  bottom,
  blocked = [],
  cut = null,
}: {
  frame: Frame;
  y: (v: number) => number;
  lines: { model: ModelSeries; values: Value[] }[];
  top: number;
  bottom: number;
  /** Baselines of other text at the right edge, such as the scale's labels: names keep clear. */
  blocked?: number[];
  /** The hour the lines are cut at (MEDI-342): a line that ends there shares the chart's one label. */
  cut?: number | null;
}) {
  const keys = new Map(lines.map(({ model }) => [model.id, model.key]));
  const early: { id: string; name: string; x: number; y: number }[] = [];
  const full: { id: string; name: string; y: number }[] = [];
  for (const { model, values } of lines) {
    const last = values.findLastIndex((v) => v !== null);
    if (last < 0) continue;
    const end = endHour(values);
    if (end === null) full.push({ id: model.id, name: model.name, y: y(values[last]!) });
    else if (cut != null && end === cut - 1) continue;
    else early.push({ id: model.id, name: model.name, x: frame.x(end), y: y(values[end]!) });
  }
  const stops = endLabels(early, frame.width, top);
  const names = lineNames(full, top, bottom, [
    ...blocked,
    ...endLabelBaselines(stops, frame.width),
  ]);
  return (
    <g>
      {stops.map((end) => (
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
      {names.map((name) => (
        <text
          key={name.id}
          className={`tick line-name model-${keys.get(name.id)}`}
          x={frame.width - LABEL_INSET}
          y={name.y}
          textAnchor="end"
        >
          {name.text}
        </text>
      ))}
    </g>
  );
}

/**
 * The baselines of the scale labels `TickLabels` draws at the right edge, so line names keep clear
 * of them. None when the labels are on the left, as they are while the stake's card is in the way.
 */
function rightTickBaselines(
  frame: Frame,
  y: (v: number) => number,
  ticks: number[],
  preferred: "left" | "right" = "right",
): number[] {
  const side = labelSide(
    frame.x(frame.hour),
    frame.width,
    SCALE_LABEL_WIDTH,
    preferred,
    frame.card,
  );
  return side === "left" ? [] : ticks.map((t) => y(t) - 5);
}

const lowsOf = (spreads: (Spread | null)[]) => spreads.map((s) => s?.low ?? null);
const highsOf = (spreads: (Spread | null)[]) => spreads.map((s) => s?.high ?? null);
const scaled = (values: Value[], y: (v: number) => number) =>
  values.map((v) => (v === null ? null : y(v)));

/** The snow stake's pole, marked every inch in black and white. */
function Pole({ frame, y, top }: { frame: Frame; y: (v: number) => number; top: number }) {
  const stakeX = frame.x(frame.hour);
  return (
    <g className="pole">
      {Array.from({ length: top }, (_, k) => (
        <rect
          key={k}
          className={k % 2 === 0 ? "pole-black" : "pole-white"}
          x={stakeX - 4}
          width={8}
          y={y(k + 1)}
          height={y(k) - y(k + 1)}
        />
      ))}
    </g>
  );
}

/** The width "Chances only past day 7" needs at the 14 px label size, so it flips before the edge. */
const CUT_LABEL_ROOM = 170;

/**
 * The snow total row. Chance bands, when given, sit behind the model lines; the models' own
 * shading and middle line then step aside, since bands and model shading never share a chart. The
 * scale takes in both layers, so ticking one on or off never rescales the row.
 */
function SnowChart({
  frame,
  hourly,
  phone,
  lines,
  bands,
  bandsReady,
  cut = null,
}: {
  frame: Frame;
  hourly: HourlyForecast;
  phone: boolean;
  lines: boolean;
  /** The bands to draw, or null when they are off or not loaded. */
  bands: (Band | null)[] | null;
  /** The bands of the chosen ensemble, drawn or not, for the scale. */
  bandsReady: (Band | null)[] | null;
  /**
   * The first hour of day 8, when the range shows it (MEDI-342): the model lines end there with
   * one label for them all, and only the chance bands go on.
   */
  cut?: number | null;
}) {
  const height = phone ? 230 : 300;
  const top = 16;
  const bottom = height - 1;
  const highs = [
    ...hourly.snowTotal.flatMap((s) => (s ? [s.high] : [])),
    ...highsOfBands(bandsReady ?? []),
  ];
  const domainTop = snowTop(highs);
  const y = linearScale([0, domainTop], [bottom, top]);
  const ticks = snowTicks(domainTop);
  const xs = frame.times.map((_, i) => frame.x(i));
  const lows = lowsOf(hourly.snowTotal);
  const modelLines = hourly.models.map((model) => ({ model, values: model.snowTotal }));
  const solidHeights = lows.map((v) => (v === null ? null : bottom - y(v)));
  const stakeX = frame.x(frame.hour);
  const note = SOLID_NOTES.slice(phone ? 1 : 0)
    .map(({ text, width }) => ({
      text,
      right: solidLabelRight(xs, solidHeights, width, 28, stakeX),
    }))
    .find((n) => n.right !== null) as { text: string; right: number } | undefined;
  return (
    <Svg frame={frame} height={height}>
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
          {note ? (
            <text className="solid-label" x={note.right} y={bottom - 12} textAnchor="end">
              {note.text}
            </text>
          ) : null}
          <path
            className="middle"
            d={linePath(hourly.snowTotal.map((s, i) => [xs[i]!, s ? y(s.middle) : null]))}
          />
        </>
      ) : null}
      {cut != null ? (
        <text
          className="tick end-label"
          x={frame.x(cut) + (frame.x(cut) + CUT_LABEL_ROOM > frame.width ? -4 : 4)}
          y={top + 16}
          textAnchor={frame.x(cut) + CUT_LABEL_ROOM > frame.width ? "end" : "start"}
        >
          Chances only past day {SKILL_DAYS}
        </text>
      ) : null}
      {lines ? (
        <>
          <ModelLines frame={frame} y={y} lines={modelLines} />
          <LineLabels
            frame={frame}
            y={y}
            lines={modelLines}
            top={top}
            bottom={bottom}
            blocked={rightTickBaselines(frame, y, ticks)}
            cut={cut}
          />
        </>
      ) : null}
      <TickLabels frame={frame} y={y} ticks={ticks} length="snow" />
      <StakeLine frame={frame} top={phone ? 0 : -16} bottom={top} />
      <Pole frame={frame} y={y} top={domainTop} />
      {lines ? <Dots frame={frame} y={y} lines={modelLines} /> : null}
      {bands && !lines ? <MiddleDot frame={frame} y={y} bands={bands} /> : null}
    </Svg>
  );
}

function TemperatureChart({
  frame,
  hourly,
  lines: showLines,
}: {
  frame: Frame;
  hourly: HourlyForecast;
  lines: boolean;
}) {
  const height = 128;
  const top = 16;
  const bottom = height - 1;
  const present = hourly.temperature.filter((s): s is Spread => s !== null);
  const feels = hourly.feelsLike.filter((v): v is number => v !== null);
  const min = Math.min(32, ...present.map((s) => s.low), ...feels);
  const max = Math.max(32, ...present.map((s) => s.high), ...feels);
  // Whole tens, so the lines fill the row. Ticks stay clear of the freezing line's own label.
  const low = Math.floor(min / 10) * 10;
  const high = Math.ceil(max / 10) * 10;
  const y = linearScale([low, high], [bottom, top]);
  const ticks = Array.from({ length: (high - low) / 10 }, (_, k) => low + (k + 1) * 10).filter(
    (t) => t % 20 === 0 && Math.abs(t - 32) >= 12,
  );
  const xs = frame.times.map((_, i) => frame.x(i));
  const freezeLeft =
    labelSide(
      frame.x(frame.hour),
      frame.width,
      FREEZING_LABEL_WIDTH,
      "right",
      frame.card,
      FREEZING_LEFT_X,
    ) === "left";
  const lines = hourly.models.map((model) => ({
    model,
    values: model.hours.map((h) => h.temperature),
  }));
  return (
    <Svg frame={frame} height={height}>
      <Grid frame={frame} y={y} ticks={ticks} top={top} bottom={bottom} />
      {showLines ? (
        <path
          className="range"
          d={bandPath(
            xs,
            scaled(lowsOf(hourly.temperature), y),
            scaled(highsOf(hourly.temperature), y),
          )}
        />
      ) : null}
      <line className="freezing" x1={0} x2={frame.width} y1={y(32)} y2={y(32)} />
      {/* Feels-like, the point's own, as one dotted line (MEDI-303). */}
      <path
        className="feels-like"
        d={linePath(xs.map((x, i) => [x, scaled(hourly.feelsLike, y)[i]!]))}
      />
      {showLines ? (
        <>
          <ModelLines frame={frame} y={y} lines={lines} />
          <LineLabels
            frame={frame}
            y={y}
            lines={lines}
            top={top}
            bottom={bottom}
            blocked={freezeLeft ? [] : [y(32) + 16]}
          />
        </>
      ) : null}
      <TickLabels frame={frame} y={y} ticks={ticks.slice(-1)} unit="°F" side="left" />
      <text
        className="tick freezing-label"
        x={freezeLeft ? FREEZING_LEFT_X : frame.width}
        y={y(32) + 16}
        textAnchor={freezeLeft ? "start" : "end"}
      >
        Freezing, 32°F
      </text>
      <StakeLine frame={frame} top={0} bottom={height} />
      {showLines ? <Dots frame={frame} y={y} lines={lines} /> : null}
    </Svg>
  );
}

/**
 * Snowfall per 6 hours (MEDI-303): for each block a pale bar to the highest model and a bright bar
 * to the lowest, from the models in consensus. A block no model has gets no bar, never a 0 bar.
 */
function SnowfallChart({ frame, blocks }: { frame: Frame; blocks: SnowBlock[] }) {
  const height = 112;
  const top = 16;
  const bottom = height - 1;
  const highs = blocks.flatMap((b) => (b.high === null ? [] : [b.high]));
  const { domain, ticks } = niceDomain(0, Math.max(1, ...highs), 2);
  const y = linearScale(domain, [bottom, top]);
  return (
    <Svg frame={frame} height={height}>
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
      <TickLabels frame={frame} y={y} ticks={ticks.slice(-1)} length="snow" />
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
  lines: showLines,
}: {
  frame: Frame;
  hourly: HourlyForecast;
  elevation: number;
  lines: boolean;
}) {
  const height = 128;
  const top = 16;
  const bottom = height - 1;
  const lines = freezingModels(hourly).map((model) => ({
    model,
    values: model.hours.map((h) => h.freezingLevel),
  }));
  const levels = lines.flatMap((l) => l.values.filter((v): v is number => v !== null));
  const { domain, ticks } = niceDomain(
    Math.min(elevation, ...levels),
    Math.max(elevation, ...levels),
    3,
  );
  const y = linearScale(domain, [bottom, top]);
  const label = elevationLabel(elevation);
  // "This point, 11,122 ft" at the 14 px label size is about 150 px.
  const labelWidth = 160;
  const labelLeft =
    labelSide(
      frame.x(frame.hour),
      frame.width,
      labelWidth,
      "right",
      frame.card,
      FREEZING_LEFT_X,
    ) === "left";
  const labelY = y(elevation) > bottom - 20 ? y(elevation) - 6 : y(elevation) + 16;
  const thousands = (t: number) => t.toLocaleString("en-US");
  return (
    <Svg frame={frame} height={height}>
      <Grid frame={frame} y={y} ticks={ticks} top={top} bottom={bottom} />
      <line className="freezing" x1={0} x2={frame.width} y1={y(elevation)} y2={y(elevation)} />
      {showLines ? (
        <>
          <ModelLines frame={frame} y={y} lines={lines} />
          <LineLabels
            frame={frame}
            y={y}
            lines={lines}
            top={top}
            bottom={bottom}
            blocked={labelLeft ? [] : [labelY]}
          />
        </>
      ) : null}
      <TickLabels
        frame={frame}
        y={y}
        ticks={ticks.slice(-1)}
        unit=" ft"
        side="left"
        format={thousands}
      />
      <text
        className="tick freezing-label"
        x={labelLeft ? FREEZING_LEFT_X : frame.width}
        y={labelY}
        textAnchor={labelLeft ? "start" : "end"}
      >
        {label}
      </text>
      <StakeLine frame={frame} top={0} bottom={height} />
      {showLines ? <Dots frame={frame} y={y} lines={lines} /> : null}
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
 * one thick line, which is no single model's, so it always shows. Gust bands, when given, sit
 * behind them.
 */
function WindChart({
  frame,
  hourly,
  lines: showLines,
  bands,
  bandsReady,
}: {
  frame: Frame;
  hourly: HourlyForecast;
  lines: boolean;
  bands: (Band | null)[] | null;
  bandsReady: (Band | null)[] | null;
}) {
  const height = 148;
  const arrowRow = ARROW_ROW;
  const top = arrowRow + 16;
  const bottom = height - 1;
  const lines = gustModels(hourly).map((model) => ({
    model,
    values: model.hours.map((h) => h.gust),
  }));
  const values = [
    ...hourly.wind.filter((v): v is number => v !== null),
    ...lines.flatMap((l) => l.values.filter((v): v is number => v !== null)),
    ...highsOfBands(bandsReady ?? []),
  ];
  const { domain, ticks } = niceDomain(0, Math.max(1, ...values), 3);
  const y = linearScale(domain, [bottom, top]);
  const xs = frame.times.map((_, i) => frame.x(i));
  return (
    <Svg frame={frame} height={height}>
      <Grid frame={frame} y={y} ticks={ticks} top={arrowRow} bottom={bottom} />
      {bands ? <Bands frame={frame} y={y} bands={bands} /> : null}
      {showLines ? (
        <>
          <ModelLines frame={frame} y={y} lines={lines} />
          <LineLabels
            frame={frame}
            y={y}
            lines={lines}
            top={top}
            bottom={bottom}
            blocked={rightTickBaselines(frame, y, ticks.slice(-1))}
          />
        </>
      ) : null}
      <path className="line wind" d={linePath(xs.map((x, i) => [x, scaled(hourly.wind, y)[i]!]))} />
      <Arrows frame={frame} direction={hourly.direction} />
      <TickLabels frame={frame} y={y} ticks={ticks.slice(-1)} unit=" mph" />
      <StakeLine frame={frame} top={0} bottom={height} />
      {showLines ? <Dots frame={frame} y={y} lines={lines} /> : null}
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
  return (
    <Svg frame={frame} height={height}>
      {SKY_LEVELS.map((level, row) => {
        const y = top + row * (SKY_ROW + SKY_GAP);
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
            <text className="tick line-name" x={LABEL_INSET} y={y + SKY_ROW - 4}>
              {level.name}
            </text>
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
function DepthChart({
  frame,
  hourly,
  lines: showLines,
}: {
  frame: Frame;
  hourly: HourlyForecast;
  lines: boolean;
}) {
  const height = 128;
  const top = 16;
  const bottom = height - 1;
  const { domain, ticks } = depthDomain(highsOf(hourly.snowDepth).filter((v) => v !== null));
  const y = linearScale(domain, [bottom, top]);
  const xs = frame.times.map((_, i) => frame.x(i));
  const lines = depthModels(hourly).map((model) => ({
    model,
    values: model.hours.map((h) => h.snowDepth),
  }));
  return (
    <Svg frame={frame} height={height}>
      <Grid frame={frame} y={y} ticks={ticks.filter((t) => t > 0)} top={top} bottom={bottom} />
      {showLines ? (
        <>
          <path
            className="range"
            d={bandPath(
              xs,
              scaled(lowsOf(hourly.snowDepth), y),
              scaled(highsOf(hourly.snowDepth), y),
            )}
          />
          <ModelLines frame={frame} y={y} lines={lines} />
          <LineLabels
            frame={frame}
            y={y}
            lines={lines}
            top={top}
            bottom={bottom}
            blocked={rightTickBaselines(frame, y, ticks.slice(-1))}
          />
        </>
      ) : null}
      <TickLabels frame={frame} y={y} ticks={ticks.slice(-1)} length="snow" />
      <StakeLine frame={frame} top={0} bottom={height} />
      {showLines ? <Dots frame={frame} y={y} lines={lines} /> : null}
    </Svg>
  );
}

const highsOfBands = (bands: (Band | null)[]) => bands.flatMap((b) => (b ? [b.outerHigh] : []));

/**
 * Two nested percentile bands with the median as the line (design.md: Ensemble percentiles). The
 * median is black with a white rim, so it shows on both bands and on the bare field.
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
 * Text that changes with the stake, in a block that never changes height (MEDI-620). The longest
 * texts it can hold lie under it, unseen by everyone, screen readers too, so at every width the
 * block has the lines the longest one takes, also at an hour with nothing to say. With none, the
 * text is the same at every hour.
 */
function Held({ longest, children }: { longest: readonly string[]; children: ReactNode }) {
  if (longest.length === 0) return <>{children}</>;
  return (
    <span className="held">
      <span className="held-now">{children}</span>
      {longest.map((text) => (
        <span key={text} className="held-longest" data-text={text} aria-hidden="true" />
      ))}
    </span>
  );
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
 * The values under the stake, beside it. Phones have no room for it over the data: there, the same
 * readings sit right above each chart. Hidden from screen readers, which get those readings too.
 */
export function StakeCard({
  frame,
  label,
  children,
}: {
  frame: Pick<Frame, "width" | "x" | "hour">;
  label: string;
  children: ReactNode;
}) {
  const place = cardBox(frame.x(frame.hour), frame.width);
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
      {dotOrder(models).map((m) => (
        <li key={m.id}>
          <LineSample modelKey={m.key} />
          <span className="model-name">{m.name}</span>
          <strong>{m.text === null ? "—" : `${m.text}${unit}`}</strong>
        </li>
      ))}
    </ul>
  );
}

/** What the field knows about the chance bands: on their way, why they aren't there, or ready. */
export type ProbabilityPanel =
  | { status: "loading" }
  | { status: "failed"; message: string }
  | { status: "ready"; view: ProbabilityView };

/** Why the snow charts show no model past day 7 (MEDI-342): one of these at each such hour. */
const LATE_SNOW = {
  bands: `Past day ${SKILL_DAYS} this chart shows only the ensembles' chance bands.`,
  off: `Past day ${SKILL_DAYS} this chart shows only the chance bands, which are off.`,
  unavailable: `Past day ${SKILL_DAYS} this chart shows only the ensembles' chances, which are unavailable for this hour.`,
};
const WIND_KEY = "Thick line: wind, the middle of the models. Arrows point the way the wind blows.";
const NO_FEELS_LIKE = "Dotted line: feels like, not given for this hour";
const LATE_SNOWFALL = `Past day ${SKILL_DAYS} this chart shows no model snowfall: forecast skill is too low.`;

const LOADING_TEXT = "Loading the chance bands. The model lines show until they arrive.";

/** "Likely 3.1–7.0″": the bright band at the stake. A dash when the ensemble has no value. */
function LikelyText({ words, unit = "" }: { words: BandWords | null; unit?: string }) {
  return words ? (
    <>
      Likely <Measure text={`${words.likely}${unit}`} />
    </>
  ) : (
    <>
      Likely <Shown text={null} />
    </>
  );
}

/**
 * Under the model key: the two layer checkboxes, the ensemble select and the key to the bands in
 * plain words. While the chances load, or when they fail, the band controls are turned off and the
 * status line says why; the model lines still show.
 */
function LayerControls({
  panel,
  choices,
  ensemble,
  onChange,
}: {
  panel: ProbabilityPanel;
  choices: ChartChoices;
  ensemble: EnsembleView | null;
  onChange: (next: ChartChoices) => void;
}) {
  const selectId = useId();
  const ready = panel.status === "ready";
  return (
    <div className="layer-controls">
      <label className="layer-check">
        <input
          type="checkbox"
          checked={choices.lines}
          onChange={(e) => onChange({ ...choices, lines: e.currentTarget.checked })}
        />
        Model lines
      </label>
      <div className="layer-bands">
        <label className={ready ? "layer-check" : "layer-check disabled"}>
          <input
            type="checkbox"
            checked={ready && choices.bands}
            disabled={!ready}
            aria-describedby={`${selectId}-status`}
            onChange={(e) => onChange({ ...choices, bands: e.currentTarget.checked })}
          />
          Chance bands from
        </label>
        <label className="visually-hidden" htmlFor={selectId}>
          Ensemble for the chance bands and the chance of snow by day
        </label>
        <select
          id={selectId}
          className="ensemble-select"
          disabled={!ready}
          value={ensemble?.id ?? ""}
          onChange={(e) => onChange({ ...choices, ensemble: e.currentTarget.value })}
        >
          {panel.status === "ready" ? (
            panel.view.ensembles.map((e) => (
              <option key={e.id} value={e.id}>
                {e.label}
              </option>
            ))
          ) : (
            <option value="">All ensembles together</option>
          )}
        </select>
      </div>
      {panel.status === "ready" ? (
        <ul className="band-key" aria-label="Chance bands">
          <li>
            <span className="swatch band-outer" aria-hidden="true" />
            {BANDS.outer.words}
          </li>
          <li>
            <span className="swatch band-inner" aria-hidden="true" />
            {BANDS.inner.words}
          </li>
        </ul>
      ) : null}
      <p className="field-quiet" id={`${selectId}-status`} role="status">
        {panel.status === "loading"
          ? LOADING_TEXT
          : panel.status === "failed"
            ? panel.message
            : ensemble?.source}
      </p>
    </div>
  );
}

/**
 * Each day's chance of at least 1, 6 and 12 inches, as three rows of cells lined up with the day
 * band: one cell per day, as wide as that day's hours, so each starts at the charts' midnight line.
 * Each cell is the chance as a number over a small bar, white on the field.
 */
function ChanceRows({
  days,
  times,
  short = false,
  adjusted = false,
}: {
  days: AdjustedChances["days"];
  times: string[];
  short?: boolean;
  adjusted?: boolean;
}) {
  const cells = dayCells(times);
  const rows = chanceRows(
    days,
    cells.map((c) => c.date),
  );
  return (
    <div className={adjusted ? "chance-rows adjusted" : "chance-rows"}>
      {rows.map((row) => (
        <div key={row.atLeast} className="chance-row">
          <p className="chance-label">
            <Measure text={row.label} />
          </p>
          <ol
            className={short ? "chance-cells short" : "chance-cells"}
            aria-label={`${adjusted ? "Adjusted chance" : "Chance"} of ${spokenLengths(row.label)}`}
          >
            {row.cells.map((cell, i) => {
              const text = chanceText(cell.chance);
              return (
                <li
                  key={cell.date}
                  style={{ flexBasis: `${(cells[i]!.count / times.length) * 100}%` }}
                >
                  <span className="visually-hidden">{dayDate(cell.date)}: </span>
                  <span className="chance-number">
                    {text === "<1%" ? (
                      <>
                        <span aria-hidden="true">{chanceCellText("<1%", short)}</span>
                        <span className="visually-hidden">under 1%</span>
                      </>
                    ) : short && text ? (
                      <>
                        <span aria-hidden="true">{chanceCellText(text, true)}</span>
                        <span className="visually-hidden">{text}</span>
                      </>
                    ) : (
                      <Shown text={text} />
                    )}
                  </span>
                  {cell.chance === null ? null : (
                    <span className="chance-bar" aria-hidden="true">
                      <span style={{ width: `${Math.min(100, Math.max(0, cell.chance))}%` }} />
                    </span>
                  )}
                </li>
              );
            })}
          </ol>
        </div>
      ))}
    </div>
  );
}

type PlotHandlers = Partial<
  Record<
    "onPointerDown" | "onPointerMove" | "onPointerUp" | "onPointerCancel",
    (e: PointerEvent<HTMLDivElement>) => void
  >
>;

interface RowProps {
  reading: ReactNode;
  children: ReactNode;
  plot?: PlotHandlers;
  plotRef?: Ref<HTMLDivElement>;
  className?: string;
}

function Row({ reading, children, plot, plotRef, className = "" }: RowProps) {
  return (
    <div className={`field-row ${className}`}>
      <div className="reading">{reading}</div>
      <div className={plot ? "plot interactive" : "plot"} ref={plotRef} {...plot}>
        {children}
      </div>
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
  plot,
}: {
  group: Group;
  reading: ReactNode;
  children: ReactNode;
  plot: PlotHandlers;
}) {
  const bodyId = useId();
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
              <Held longest={LONGEST_HEADERS[group.id].reading}>
                <Shown text={group.header.reading} />
              </Held>
            </span>
            <span className="group-note">
              <Held longest={LONGEST_HEADERS[group.id].note}>{group.header.note}</Held>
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

function DayNames({ frame, days }: { frame: Frame; days: SnowDay[] }) {
  const shown = days.filter((day) => frame.times.some((t) => t.startsWith(day.date)));
  // Room per day: a whole name needs about 80 px, three letters about 32.
  const perDay = frame.width / Math.max(1, shown.length);
  const letters = perDay >= 80 ? undefined : perDay >= 32 ? 3 : 2;
  return (
    <Svg frame={frame} height={24} nights={false}>
      {shown.map((day) => {
        const first = frame.times.findIndex((t) => t.startsWith(day.date));
        const count = frame.times.filter((t) => t.startsWith(day.date)).length;
        const centre = frame.x(first + count / 2);
        return (
          <text key={day.date} className="tick" x={centre} y={18} textAnchor="middle">
            {letters ? day.dayName.slice(0, letters) : day.dayName}
          </text>
        );
      })}
    </Svg>
  );
}

export function SnowField({
  hourly: allHours,
  days,
  start,
  nights: allNights = [],
  startAsPhone = true,
  startDays,
  probabilities,
  startHidden = [],
  startClosed = DEFAULT_CLOSED,
  startChoices = {},
  startNow = null,
  skillHours,
  elevation,
}: {
  /** Every hour the page has, up to 14 days; the reader's range picks the first 3, 7 or 14. */
  hourly: HourlyForecast;
  days: SnowDay[];
  start: number;
  /** Night as [from, to] in hours from the first hour: each sunset to the next sunrise. */
  nights?: [number, number][];
  /** The layout of the first render, before the browser is measured. */
  startAsPhone?: boolean;
  /**
   * The range of the first render when the device holds no choice. Without it the range follows
   * the width: 3 days on phones, 7 above. Only tests pass this.
   */
  startDays?: RangeDays | undefined;
  /**
   * The chart groups closed on the first render: snow depth unless a test says
   * otherwise. After it, the reader's saved choice replaces them. Only tests pass this.
   */
  startClosed?: readonly ChartId[] | undefined;
  /** The chance bands. Without them the field has no layer controls and always shows lines. */
  probabilities?: ProbabilityPanel | undefined;
  /**
   * The ids of the models whose lines are off on the first render. After it, the reader's own
   * stored choice wins when the device holds one, even "every line on". Only tests pass this.
   */
  startHidden?: string[];
  /**
   * The layer choices of the first render. After it, the reader's saved choices win when the
   * device holds them. Only tests pass this.
   */
  startChoices?: Partial<ChartChoices>;
  /**
   * The clock for the first render, in milliseconds since 1970. Without it the current-hour line
   * waits for the browser's clock, so the server's and the browser's first render match.
   */
  startNow?: number | null | undefined;
  /**
   * The hours inside days 1 to 7, counting today as day 1 (MEDI-342). Every snow total ends there:
   * past it the snow total chart shows only the chance bands. Without it, totals run to the end.
   */
  skillHours?: number | undefined;
  /**
   * The point's elevation in feet, for the freezing level chart's dashed line (MEDI-303). Without
   * it the chart draws no dashed line.
   */
  elevation?: number | undefined;
}) {
  const { ref, width, phone } = usePlotSize(startAsPhone);
  // The range: the reader's saved choice once the browser has read it, else the width's default
  // (MEDI-301). A pressed day card past the range also sets it, without saving it. Every chart, the day band and the slider take the range's first hours.
  const [savedRange, setSavedRange] = useState<RangeDays | null>(null);
  useEffect(() => {
    setSavedRange(readRange(storage()));
  }, []);
  const span = savedRange ?? startDays ?? defaultRange(phone);
  const dates = useMemo(() => days.map((d) => d.date), [days]);
  // Snow totals end at day 7 (MEDI-342); every other series keeps each model's hours.
  const hourly = useMemo(() => {
    const first = firstHours(allHours, rangeHours(allHours.times, dates, span));
    return skillHours === undefined ? first : endSnowTotals(first, skillHours);
  }, [allHours, dates, span, skillHours]);
  const hours = hourly.times.length;
  /** The first hour of day 8 when the range shows it, else null. */
  const cut = skillHours !== undefined && skillHours < hours ? skillHours : null;
  const [picked, setHour] = useState(start);
  // The data was loaded again: `picked` counts from the old first hour, so it moves to the same
  // date and hour in the new ones before anything is drawn.
  const [drawn, setDrawn] = useState({ times: allHours.times, dates });
  if (drawn.times !== allHours.times) {
    const last = clampHour(picked, rangeHours(drawn.times, drawn.dates, span));
    setHour(hourAfterReload(drawn.times[last], allHours.times, start));
    setDrawn({ times: allHours.times, dates });
  }
  // A stake past the range's end sits on its last hour.
  const hour = clampHour(picked, hours);
  const chooseRange = (next: RangeDays) => {
    setSavedRange(next);
    writeRange(storage(), next);
    setHour((h) => clampHour(h, rangeHours(allHours.times, dates, next)));
  };
  // Which chart groups are closed: snow depth at first, then the reader's saved choice.
  const [closed, setClosed] = useState<ChartId[]>([...startClosed]);
  useEffect(() => {
    setClosed(readClosed(storage()));
  }, []);
  const toggleGroup = (id: ChartId) => setClosed(toggleClosed(closed, id, storage()));
  const hoursRef = useRef<HTMLDivElement>(null);
  // The 14-day strip marks the stake's day and moves the stake to 3 PM on a pressed day, when the
  // charts' hours include it; either way the charts scroll into view (MEDI-298).
  const link = useStakeLink();
  const stakeDate = hourly.times[hour]?.slice(0, 10) ?? null;
  const report = link?.report;
  const register = link?.register;
  useEffect(() => {
    report?.(stakeDate);
  }, [report, stakeDate]);
  useEffect(
    () =>
      register?.((date) => {
        // A day past the chosen range widens the charts for this visit; the saved choice stays.
        const wider = rangeShowing(dates, span, date);
        const shown = wider ?? span;
        const times = allHours.times.slice(0, rangeHours(allHours.times, dates, shown));
        const target = stakeHourOn(times, date);
        if (target !== null) {
          if (shown !== span) setSavedRange(shown);
          setHour(target);
        }
        hoursRef.current?.scrollIntoView({ block: "start" });
      }),
    [register, allHours.times, dates, span],
  );
  const [now, setNow] = useState<number | null>(startNow);
  useEffect(() => {
    const tick = () => setNow(Date.now());
    tick();
    const timer = setInterval(tick, 60_000);
    return () => clearInterval(timer);
  }, []);
  const [hidden, setHidden] = useState<string[]>(startHidden);
  const [openCard, setOpenCard] = useState<string | null>(null);
  // After the first render, the reader's stored choice replaces the starting one (model-lines.ts
  // holds the rule, so it is tested without a browser).
  useEffect(() => {
    setHidden((started) => hiddenAfterLoad(started, storage()));
  }, []);
  const toggleLine = (id: string) => setHidden(toggleAndKeep(hidden, id, storage()));
  const soloLine = (id: string) =>
    setHidden(
      keep(
        pressName(
          hidden,
          hourly.models.map((m) => m.id),
          id,
        ),
        storage(),
      ),
    );
  const showAllLines = () => setHidden(keep([], storage()));
  const hiddenSet = new Set(hidden);
  const shown = showOnly(hourly, hiddenSet);
  const someHidden = shown.models.length < hourly.models.length;
  // The layer checkboxes and the ensemble, like the lines, start from the defaults so the server's
  // and the browser's first render match, then take the reader's saved choice (MEDI-300).
  const [choices, setChoices] = useState<ChartChoices>({ ...DEFAULT_CHOICES, ...startChoices });
  useEffect(() => {
    const saved = readChoices(storage());
    if (saved) setChoices(saved);
  }, []);
  const choose = (next: ChartChoices) => {
    setChoices(next);
    writeChoices(storage(), next);
  };
  const ready = probabilities?.status === "ready" ? probabilities.view : null;
  const ensemble = ready ? pickEnsemble(ready, choices.ensemble) : null;
  // Without a panel there is no checkbox, so the lines always show.
  const linesOn = !probabilities || choices.lines;
  const shading = linesOn
    ? shadingText(shown.models.filter((m) => m.inConsensus).map((m) => m.name))
    : "";
  const bandsOn = ensemble !== null && choices.bands;
  // The bands cover every hour the page has; the charts draw the range's.
  const snowReady = ensemble ? ensemble.snowTotal.slice(0, hours) : null;
  const gustReady = ensemble?.hasGust ? ensemble.gust.slice(0, hours) : null;
  const snowBands = bandsOn ? snowReady : null;
  const gustBands = bandsOn ? gustReady : null;
  const sliderId = useId();
  const frame: Frame = {
    width,
    x: (i) => xAt(i, width, hours),
    times: hourly.times,
    hour,
    now: now === null ? null : nowHour(hourly.times, now),
    card: !phone,
    nights: nightsWithin(allNights, hours),
  };
  // Past day 7 no model's snowfall shows (MEDI-342): the blocks and the reading end at day 7.
  const read = readingsAt(shown, hour, cut ?? hours);
  const stakeTime = hourLabelParts(hourly.times[hour] ?? "");
  const blocks = snowBlocks(shown, cut ?? hours);
  const gustNoteText = noGustNote(hourly);
  const sky = skyDetails(read.sky);
  // The weather row reads every model in consensus, whichever lines are on (MEDI-427).
  const weather = useMemo(() => {
    const perHour = width / Math.max(1, hours);
    return weatherCells(
      hourly,
      nightsWithin(allNights, hours),
      weatherCellHours(perHour),
      Math.ceil(WEATHER_CELL_MIN_PX / perHour),
    );
  }, [hourly, allNights, width, hours]);
  const weatherNow = weatherReading(weather, hourly.precipChance, hour);
  // Past day 7 the snow total is the ensembles' likely range, or a dash, never a model total.
  const pastSkill = cut !== null && hour >= cut;
  const group = (id: ChartId, name: string): Group => ({
    id,
    name,
    header: headers[id],
    open: !closed.includes(id),
    onToggle: toggleGroup,
  });
  const words = ensemble
    ? {
        snow: snowWords(ensemble.snowTotal[hour] ?? null),
        gust: gustWords(ensemble.gust[hour] ?? null),
      }
    : null;
  const lateSnow =
    pastSkill && bandsOn && ensemble ? lateSnowWords(ensemble.snowTotal[hour] ?? null) : null;
  const baseHeaders = groupHeaders(read);
  const headers = pastSkill
    ? {
        ...baseHeaders,
        snow: { reading: lateSnow?.likely ?? null, note: LATE_SNOW_NOTE },
      }
    : baseHeaders;
  const lateNote = !pastSkill
    ? null
    : lateSnow
      ? LATE_SNOW.bands
      : ensemble && !choices.bands
        ? LATE_SNOW.off
        : LATE_SNOW.unavailable;
  // Past day 7 the note takes the place of the snow math line, in one block as tall as the longer.
  const snowNotes = [
    ...(linesOn ? LONGEST.snowMath : []),
    ...(cut === null ? [] : Object.values(LATE_SNOW)),
  ];
  const modelsShown = someHidden ? "Models shown" : "All models";
  const box = sliderBox(width, hours, THUMB);

  const moveTo = (e: PointerEvent<HTMLDivElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    setHour(hourAt(e.clientX - rect.left, rect.width, hours));
  };
  const plot = usePlotPointer(moveTo);

  const card = (values: ReactNode) =>
    phone ? null : (
      <StakeCard frame={frame} label={read.label}>
        {values}
      </StakeCard>
    );

  const linesOff = <p className="field-quiet">Model lines are off.</p>;

  return (
    <>
      <div className="field-head">
        <h2 id="field-heading">Hour by hour</h2>
        <RangeChoice days={span} onChoose={chooseRange} />
      </div>
      <p className="field-quiet">Drag the snow stake to read every chart at that hour.</p>
      <div className="field-board">
        {shading ? <p className="field-quiet">{shading}</p> : null}
        <p className="field-quiet coarse-note">{COARSE_NOTE}</p>
        {probabilities ? (
          <LayerControls
            panel={probabilities}
            choices={choices}
            ensemble={ensemble}
            onChange={choose}
          />
        ) : null}
        {/* The hourly charts. The stake row and the model key stick to the top of the screen while
          they scroll past, and let go after the last one (MEDI-282, MEDI-422). A day card scrolls
          them into view (MEDI-298). */}
        <div className="field-hours" ref={hoursRef}>
          <div className="field-sticky">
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
                  <p className="large-reading stake-time">
                    <span className="stake-weekday">{stakeTime.weekday} </span>
                    {stakeTime.dateTime}
                  </p>
                </>
              }
            >
              <input
                id={sliderId}
                className="stake-slider"
                type="range"
                min={0}
                max={hours - 1}
                step={1}
                value={hour}
                aria-valuetext={hourWords(hourly.times[hour] ?? "")}
                onChange={(e) => setHour(Number(e.currentTarget.value))}
                style={
                  {
                    marginLeft: box.left,
                    width: box.width,
                    "--thumb": `${THUMB}px`,
                  } as CSSProperties
                }
              />
              <DayBand times={hourly.times} short={span === 14} />
            </Row>
            <ModelKey
              models={hourly.models}
              hidden={hidden}
              open={openCard}
              onToggle={toggleLine}
              onName={soloLine}
              onShowAll={showAllLines}
              onOpen={setOpenCard}
            />
          </div>

          {/* Always open, so it has no group header (MEDI-427). */}
          <Row
            className="row-weather"
            plot={plot}
            reading={
              <>
                <h3 className="row-heading">Weather</h3>
                <p className="large-reading">
                  <Held longest={LONGEST_WEATHER.words}>
                    <Shown text={weatherNow.word} />
                  </Held>
                </p>
                <p className="field-quiet">
                  <Held longest={[LONGEST_WEATHER.chance]}>{weatherNow.chance}</Held>
                </p>
              </>
            }
          >
            <WeatherRow frame={frame} cells={weather} />
          </Row>

          {ensemble ? (
            <Row
              className="row-chances"
              reading={
                <>
                  <h3 className="row-heading">Chance of snow by day</h3>
                  <p className="field-quiet">
                    From the {ensemble.id === COMBINED_ID ? "ensembles" : ensemble.name}. A dash
                    means
                    {ensemble.id === COMBINED_ID ? " they don't" : " it doesn't"} cover the whole
                    day.{span === 14 ? " The numbers are percent." : null}
                  </p>
                </>
              }
            >
              {ensemble.adjusted ? <p className="chance-set">Raw</p> : null}
              <ChanceRows days={ensemble.days} times={hourly.times} short={span === 14} />
              {ensemble.adjusted ? (
                <>
                  <p className="chance-set">Adjusted for terrain</p>
                  <ChanceRows
                    days={ensemble.adjusted.days}
                    times={hourly.times}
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
            reading={
              // The same lines at every hour: past day 7 each model's total is a dash (MEDI-620).
              <>
                {linesOn ? <ModelReadings models={read.snow.models} /> : null}
                {bandsOn && words ? (
                  <p className={linesOn ? "field-quiet band-reading" : "large-reading"}>
                    <Held longest={[`Likely ${LONGEST.snowSpan}`]}>
                      <LikelyText words={pastSkill ? lateSnow : words.snow} />
                    </Held>
                  </p>
                ) : null}
                {linesOn ? (
                  <p className="field-quiet">
                    <Held
                      longest={[
                        bandsOn
                          ? `${modelsShown} ${LONGEST.snowSpan}`
                          : `${modelsShown} ${LONGEST.snowSpan}, average ${LONGEST.snow} (dotted)`,
                      ]}
                    >
                      {modelsShown} <Shown text={read.snow.range} />
                      {bandsOn ? null : (
                        <>
                          , average <Shown text={read.snow.middle} /> (dotted)
                        </>
                      )}
                    </Held>
                  </p>
                ) : null}
                {!linesOn && !bandsOn ? linesOff : null}
                {snowNotes.length > 0 ? (
                  <p className="field-quiet">
                    <Held longest={snowNotes}>
                      {pastSkill ? lateNote : linesOn ? read.snowMath : null}
                    </Held>
                  </p>
                ) : null}
              </>
            }
          >
            <SnowChart
              frame={frame}
              hourly={shown}
              phone={phone}
              lines={linesOn}
              bands={snowBands}
              bandsReady={snowReady}
              cut={cut}
            />
            {card(
              pastSkill ? (
                lateSnow ? (
                  <strong>
                    <LikelyText words={lateSnow} />
                  </strong>
                ) : (
                  <p>{ensemble && !choices.bands ? "Chance bands off" : "Chance unavailable"}</p>
                )
              ) : (
                <>
                  {linesOn ? <ModelCard models={read.snow.models} /> : null}
                  {bandsOn && words ? (
                    <strong>
                      <LikelyText words={words.snow} />
                    </strong>
                  ) : null}
                </>
              ),
            )}
          </GroupRow>

          <GroupRow
            group={group("snowfall", "Snowfall per 6 hours")}
            plot={plot}
            reading={
              <>
                <LargeReading text={read.snowfall.range} longest={LONGEST.blockSpan} />
                <p className="field-quiet">Pale bar: the highest model. Bright bar: the lowest.</p>
                <p className="field-quiet">
                  <Held longest={[LONGEST.blockWater, ...(cut === null ? [] : [LATE_SNOWFALL])]}>
                    {pastSkill ? LATE_SNOWFALL : read.snowfall.water}
                  </Held>
                </p>
                <p className="field-quiet">
                  <Held longest={[LONGEST.blockRain]}>{read.snowfall.rain}</Held>
                </p>
              </>
            }
          >
            <SnowfallChart frame={frame} blocks={blocks} />
            {card(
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
            reading={
              <>
                {linesOn ? (
                  <>
                    <ModelReadings models={read.temperature.models} unit="°F" />
                    <p className="field-quiet">
                      <Held longest={[`${modelsShown} ${LONGEST.temperatureSpan}°F`]}>
                        {modelsShown} <Shown text={read.temperature.range} unit="°F" />
                      </Held>
                    </p>
                  </>
                ) : (
                  linesOff
                )}
                <p className="field-quiet">
                  <Held longest={[`Dotted line: ${LONGEST.feelsLike}`, NO_FEELS_LIKE]}>
                    {read.temperature.feelsLike
                      ? `Dotted line: ${read.temperature.feelsLike}`
                      : NO_FEELS_LIKE}
                  </Held>
                </p>
              </>
            }
          >
            <TemperatureChart frame={frame} hourly={shown} lines={linesOn} />
            {card(
              <>
                {linesOn ? <ModelCard models={read.temperature.models} unit="°F" /> : null}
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
                ) : linesOn ? (
                  <ModelReadings models={read.freezing.models} />
                ) : (
                  linesOff
                )}
                <p className="field-quiet">
                  The height where it is 32°F. Where a line is above the dashed line, rain can reach
                  this point.
                </p>
              </>
            }
          >
            {elevation === undefined ? null : (
              <FreezingChart frame={frame} hourly={shown} elevation={elevation} lines={linesOn} />
            )}
            {elevation !== undefined && linesOn && read.freezing.sent
              ? card(<ModelCard models={read.freezing.models} />)
              : null}
          </GroupRow>

          <GroupRow
            group={group("wind", "Wind gusts")}
            plot={plot}
            reading={
              <>
                <LargeReading text={read.wind.speed} unit=" mph" longest={LONGEST.wind} />
                <p className="field-quiet">
                  <Held longest={LONGEST_HEADERS.wind.note.map((from) => `${from}. ${WIND_KEY}`)}>
                    {headers.wind.note}. {WIND_KEY}
                  </Held>
                </p>
                {linesOn && read.wind.gusts.length > 0 ? (
                  <ModelReadings models={read.wind.gusts} unit=" mph" />
                ) : (
                  <p className="field-quiet">
                    {linesOn ? "Gusts not given" : "Model lines are off."}
                  </p>
                )}
                {gustNoteText ? <p className="field-quiet">{gustNoteText}</p> : null}
                {gustBands && words ? (
                  <p className="field-quiet band-reading">
                    <Held longest={[`Gusts Likely ${LONGEST.gustSpan} mph`]}>
                      Gusts <LikelyText words={words.gust} unit=" mph" />
                    </Held>
                  </p>
                ) : null}
                {bandsOn && ready && gustNote(ready, ensemble) ? (
                  <p className="field-quiet">{gustNote(ready, ensemble)}</p>
                ) : null}
              </>
            }
          >
            <WindChart
              frame={frame}
              hourly={shown}
              lines={linesOn}
              bands={gustBands}
              bandsReady={gustReady}
            />
            {card(
              <>
                <strong>{read.wind.speed === null ? "—" : `Wind ${read.wind.speed} mph`}</strong>
                {linesOn && read.wind.gusts.length > 0 ? (
                  <ModelCard models={read.wind.gusts} unit=" mph" />
                ) : (
                  <p>{read.wind.gust.replace(/^g/, "G")}</p>
                )}
                {gustBands && words ? (
                  <p>
                    Gusts <LikelyText words={words.gust} unit=" mph" />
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
                <LargeReading text={read.sky.word} longest={LONGEST.sky} />
                <p className="field-quiet">
                  <Held longest={LONGEST.skyDetails}>{sky}</Held>
                </p>
                <p className="field-quiet">
                  Cloud at high, middle and low levels, every 3 hours. Brighter means more cloud.
                </p>
              </>
            }
          >
            <SkyChart frame={frame} hourly={hourly} />
            {card(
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
                  {linesOn ? <ModelReadings models={read.depth.models} /> : linesOff}
                  <p className="field-quiet">
                    Each model&apos;s estimate for its grid square, not a measurement. It can be far
                    from the depth at this point.
                  </p>
                </>
              }
            >
              <DepthChart frame={frame} hourly={shown} lines={linesOn} />
              {linesOn ? card(<ModelCard models={read.depth.models} />) : null}
            </GroupRow>
          ) : null}

          <Row className="row-day-names" plot={plot} reading={null}>
            <DayNames frame={frame} days={days} />
          </Row>
        </div>

        {ensemble ? (
          <p className="field-quiet">
            Ensembles run on a coarse grid, about {ENSEMBLE_GRID_KM} km across, so they can miss
            local mountain effects, such as snow a ridge squeezes out or blocks. The model lines
            include finer-grid models.
          </p>
        ) : null}
      </div>
    </>
  );
}

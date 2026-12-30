"use client";

// The snow field (design.md: The snow field): every model's hourly rows on one time axis, drawn as
// plain SVG at the measured pixel width so text never shrinks, with a snow stake that reads every
// model at the chosen hour. A switch turns the snow total, water and wind rows to ensemble
// percentile bands (MEDI-91). The rules live in stake.ts, probabilities.ts and chart-geometry.ts;
// this file draws.

import {
  useEffect,
  useId,
  useRef,
  useState,
  type CSSProperties,
  type PointerEvent,
  type ReactNode,
  type Ref,
} from "react";
import { bandPath, linearScale, linePath, markStep, niceDomain } from "./chart-geometry";
import {
  isNoSnow,
  listWords,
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
  ENSEMBLE_GRID_KM,
  SNOW_THRESHOLDS,
  chanceText,
  snowWords,
  waterWords,
  gustWords,
  type Band,
  type BandWords,
  type ProbabilityView,
} from "./probabilities";
import { LineSample, ModelKey } from "./model-key";
import { endHour, endLabels, hiddenAfterLoad, toggleAndKeep } from "./model-lines";
import {
  CARD_WIDTH,
  cardBox,
  dayCells,
  dayDate,
  dayRangeText,
  degrees,
  depthDomain,
  depthModels,
  dotOrder,
  hourAt,
  hourWords,
  FREEZING_LABEL_WIDTH,
  FREEZING_LEFT_X,
  LABEL_INSET,
  SOLID_NOTES,
  SCALE_LABEL_WIDTH,
  isSideways,
  labelSide,
  midnightHours,
  solidLabelRight,
  nowHour,
  readingsAt,
  sliderBox,
  snowTicks,
  snowTop,
  xAt,
  type ModelReading,
} from "./stake";

/** Width before the browser measures: the 360 px phone less its 16 px side padding. */
export const PHONE_PLOT_WIDTH = 328;
/** The slider thumb's width in px; globals.css sizes the thumb from the same number. */
export const THUMB = 24;
const PHONE_QUERY = "(max-width: 700px)";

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
}

function Svg({ frame, height, children }: { frame: Frame; height: number; children: ReactNode }) {
  return (
    <svg
      width={frame.width}
      height={height}
      viewBox={`0 0 ${frame.width} ${height}`}
      aria-hidden="true"
    >
      {children}
    </svg>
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

/** Tick values above their gridlines, drawn over the data. The unit is on the top one only. */
function TickLabels({
  frame,
  y,
  ticks,
  unit,
  side: preferred = "right",
}: {
  frame: Frame;
  y: (v: number) => number;
  ticks: number[];
  unit: string;
  side?: "left" | "right";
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
          {t}
          {i === ticks.length - 1 ? unit : ""}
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

function SnowChart({
  frame,
  hourly,
  phone,
}: {
  frame: Frame;
  hourly: HourlyForecast;
  phone: boolean;
}) {
  const height = phone ? 230 : 300;
  const top = 16;
  const bottom = height - 1;
  const highs = hourly.snowTotal.flatMap((s) => (s ? [s.high] : []));
  const domainTop = snowTop(highs);
  const y = linearScale([0, domainTop], [bottom, top]);
  const ticks = snowTicks(domainTop);
  const xs = frame.times.map((_, i) => frame.x(i));
  const lows = lowsOf(hourly.snowTotal);
  const lines = hourly.models.map((model) => ({ model, values: model.snowTotal }));
  const solidHeights = lows.map((v) => (v === null ? null : bottom - y(v)));
  const stakeX = frame.x(frame.hour);
  const note = SOLID_NOTES.slice(phone ? 1 : 0)
    .map(({ text, width }) => ({
      text,
      right: solidLabelRight(xs, solidHeights, width, 28, stakeX),
    }))
    .find((n) => n.right !== null) as { text: string; right: number } | undefined;
  const ends = endLabels(
    lines.flatMap(({ model, values }) => {
      const end = endHour(values);
      return end === null
        ? []
        : [{ id: model.id, name: model.name, x: frame.x(end), y: y(values[end]!) }];
    }),
    frame.width,
    top,
  );
  return (
    <Svg frame={frame} height={height}>
      <Grid frame={frame} y={y} ticks={ticks} top={top} bottom={bottom} />
      <path
        className="range"
        d={bandPath(xs, scaled(lows, y), scaled(highsOf(hourly.snowTotal), y))}
      />
      <path
        className="solid"
        d={bandPath(
          xs,
          lows.map((v) => (v === null ? null : y(0))),
          scaled(lows, y),
        )}
      />
      {note ? (
        <text className="solid-label" x={note.right} y={bottom - 12} textAnchor="end">
          {note.text}
        </text>
      ) : null}
      <path
        className="middle"
        d={linePath(hourly.snowTotal.map((s, i) => [xs[i]!, s ? y(s.middle) : null]))}
      />
      <ModelLines frame={frame} y={y} lines={lines} />
      <g>
        {ends.map((end) => (
          <text key={end.id} className="tick end-label" x={end.x} y={end.y} textAnchor={end.anchor}>
            {end.text}
          </text>
        ))}
      </g>
      <TickLabels frame={frame} y={y} ticks={ticks} unit=" in" />
      <StakeLine frame={frame} top={phone ? 0 : -16} bottom={top} />
      <Pole frame={frame} y={y} top={domainTop} />
      <Dots frame={frame} y={y} lines={lines} />
    </Svg>
  );
}

function TemperatureChart({ frame, hourly }: { frame: Frame; hourly: HourlyForecast }) {
  const height = 128;
  const top = 16;
  const bottom = height - 1;
  const present = hourly.temperature.filter((s): s is Spread => s !== null);
  const min = Math.min(32, ...present.map((s) => s.low));
  const max = Math.max(32, ...present.map((s) => s.high));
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
      <path
        className="range"
        d={bandPath(
          xs,
          scaled(lowsOf(hourly.temperature), y),
          scaled(highsOf(hourly.temperature), y),
        )}
      />
      <line className="freezing" x1={0} x2={frame.width} y1={y(32)} y2={y(32)} />
      <ModelLines frame={frame} y={y} lines={lines} />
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
      <Dots frame={frame} y={y} lines={lines} />
    </Svg>
  );
}

function WaterChart({ frame, hourly }: { frame: Frame; hourly: HourlyForecast }) {
  const hatch = `rain-hatch-${useId().replace(/[^a-zA-Z0-9]/g, "")}`;
  const height = 84;
  const top = 16;
  const bottom = height - 1;
  const totals = hourly.snowWater.map((s, i) => (s ?? 0) + (hourly.rainWater[i] ?? 0));
  const { domain, ticks } = niceDomain(0, Math.max(0.01, ...totals), 2);
  const y = linearScale(domain, [bottom, top]);
  const barWidth = Math.max(1, frame.x(1) - frame.x(0) - 1);
  return (
    <Svg frame={frame} height={height}>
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
      <Grid frame={frame} y={y} ticks={ticks} top={top} bottom={bottom} />
      {frame.times.map((time, i) => {
        const snow = hourly.snowWater[i] ?? null;
        const rain = hourly.rainWater[i] ?? null;
        const x = frame.x(i);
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
      <TickLabels frame={frame} y={y} ticks={ticks.slice(-1)} unit=" in" />
      <StakeLine frame={frame} top={0} bottom={height} />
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

function WindChart({ frame, hourly }: { frame: Frame; hourly: HourlyForecast }) {
  const height = 136;
  const arrowRow = ARROW_ROW;
  const top = arrowRow + 16;
  const bottom = height - 1;
  const values = [...hourly.wind, ...hourly.gust].filter((v): v is number => v !== null);
  const { domain, ticks } = niceDomain(0, Math.max(1, ...values), 3);
  const y = linearScale(domain, [bottom, top]);
  const xs = frame.times.map((_, i) => frame.x(i));
  return (
    <Svg frame={frame} height={height}>
      <Grid frame={frame} y={y} ticks={ticks} top={arrowRow} bottom={bottom} />
      <path className="range" d={bandPath(xs, scaled(hourly.wind, y), scaled(hourly.gust, y))} />
      <path className="line gust" d={linePath(xs.map((x, i) => [x, scaled(hourly.gust, y)[i]!]))} />
      <path className="line wind" d={linePath(xs.map((x, i) => [x, scaled(hourly.wind, y)[i]!]))} />
      <Arrows frame={frame} direction={hourly.direction} />
      <TickLabels frame={frame} y={y} ticks={ticks.slice(-1)} unit=" mph" />
      <StakeLine frame={frame} top={0} bottom={height} />
    </Svg>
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
      <path
        className="range"
        d={bandPath(xs, scaled(lowsOf(hourly.snowDepth), y), scaled(highsOf(hourly.snowDepth), y))}
      />
      <ModelLines frame={frame} y={y} lines={lines} />
      <TickLabels frame={frame} y={y} ticks={ticks.slice(-1)} unit=" in" />
      <StakeLine frame={frame} top={0} bottom={height} />
      <Dots frame={frame} y={y} lines={lines} />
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

function BandSnowChart({
  frame,
  bands,
  phone,
}: {
  frame: Frame;
  bands: (Band | null)[];
  phone: boolean;
}) {
  const height = phone ? 230 : 300;
  const top = 16;
  const bottom = height - 1;
  const domainTop = snowTop(highsOfBands(bands));
  const y = linearScale([0, domainTop], [bottom, top]);
  const ticks = snowTicks(domainTop);
  return (
    <Svg frame={frame} height={height}>
      <Grid frame={frame} y={y} ticks={ticks} top={top} bottom={bottom} />
      <Bands frame={frame} y={y} bands={bands} />
      <TickLabels frame={frame} y={y} ticks={ticks} unit=" in" />
      <StakeLine frame={frame} top={phone ? 0 : -16} bottom={top} />
      <Pole frame={frame} y={y} top={domainTop} />
      <MiddleDot frame={frame} y={y} bands={bands} />
    </Svg>
  );
}

function BandWaterChart({ frame, bands }: { frame: Frame; bands: (Band | null)[] }) {
  const height = 84;
  const top = 16;
  const bottom = height - 1;
  const { domain, ticks } = niceDomain(0, Math.max(0.01, ...highsOfBands(bands)), 2);
  const y = linearScale(domain, [bottom, top]);
  return (
    <Svg frame={frame} height={height}>
      <Grid frame={frame} y={y} ticks={ticks} top={top} bottom={bottom} />
      <Bands frame={frame} y={y} bands={bands} />
      <TickLabels frame={frame} y={y} ticks={ticks.slice(-1)} unit=" in" />
      <StakeLine frame={frame} top={0} bottom={height} />
      <MiddleDot frame={frame} y={y} bands={bands} />
    </Svg>
  );
}

function BandWindChart({
  frame,
  bands,
  direction,
}: {
  frame: Frame;
  bands: (Band | null)[];
  direction: Value[];
}) {
  const height = 136;
  const top = ARROW_ROW + 16;
  const bottom = height - 1;
  const { domain, ticks } = niceDomain(0, Math.max(1, ...highsOfBands(bands)), 3);
  const y = linearScale(domain, [bottom, top]);
  return (
    <Svg frame={frame} height={height}>
      <Grid frame={frame} y={y} ticks={ticks} top={ARROW_ROW} bottom={bottom} />
      <Bands frame={frame} y={y} bands={bands} />
      <Arrows frame={frame} direction={direction} />
      <TickLabels frame={frame} y={y} ticks={ticks.slice(-1)} unit=" mph" />
      <StakeLine frame={frame} top={0} bottom={height} />
      <MiddleDot frame={frame} y={y} bands={bands} />
    </Svg>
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
  return (
    <>
      {text}
      {unit}
    </>
  );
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
    <div className="stake-card" aria-hidden="true" style={{ ...place, maxWidth: CARD_WIDTH }}>
      <p>{label}</p>
      {children}
    </div>
  );
}

export function ModelCard({ models, unit }: { models: ModelReading[]; unit: string }) {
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

/** What the field knows about the probability view: on its way, why it isn't there, or ready. */
export type ProbabilityPanel =
  | { status: "loading" }
  | { status: "failed"; message: string }
  | { status: "ready"; view: ProbabilityView };

export type ChartView = "models" | "probability";

/** A band at the stake in words: "Likely 3.1 to 7.0 in", then the outer band and the median. */
function BandReading({ words, unit }: { words: BandWords | null; unit: string }) {
  if (!words) {
    return (
      <p className="large-reading">
        <Shown text={null} />
      </p>
    );
  }
  return (
    <>
      <p className="large-reading">
        Likely {words.likely}
        {unit}
      </p>
      <p className="field-quiet">
        Possible {words.possible}
        {unit}, median {words.middle}
        {unit}. {words.members} members.
      </p>
    </>
  );
}

function BandCard({ words, unit }: { words: BandWords | null; unit: string }) {
  if (!words) return <strong>—</strong>;
  return (
    <>
      <strong>
        Likely {words.likely}
        {unit}
      </strong>
      <p>
        Possible {words.possible}
        {unit}
      </p>
      <p>
        Median {words.middle}
        {unit}
      </p>
    </>
  );
}

const VIEW_STATUS: Record<ChartView, string> = {
  models: "Showing every model's line, with shading from the lowest to the highest model.",
  probability:
    "Showing ensemble percentile bands for snow total, precipitation and wind. Temperature and snow depth still show the models.",
};

/**
 * The labelled choice between the two views. Radio buttons, so arrow keys move between them and
 * screen readers say which is chosen; the status line under them says what the charts now show.
 */
function ViewSwitch({
  view,
  panel,
  onChange,
}: {
  view: ChartView;
  panel: ProbabilityPanel;
  onChange: (view: ChartView) => void;
}) {
  const name = useId();
  const ready = panel.status === "ready";
  const status =
    panel.status === "loading"
      ? "Loading the probabilities. The models view shows until they arrive."
      : panel.status === "failed"
        ? panel.message
        : VIEW_STATUS[view];
  return (
    <fieldset className="view-switch">
      <legend className="row-heading">Chart view</legend>
      <div className="view-options">
        {(["models", "probability"] as const).map((option) => (
          <label key={option} className={option !== "models" && !ready ? "disabled" : undefined}>
            <input
              type="radio"
              name={name}
              value={option}
              checked={view === option}
              disabled={option === "probability" && !ready}
              onChange={() => onChange(option)}
            />
            {option === "models" ? "Models" : "Probability"}
          </label>
        ))}
      </div>
      <p className="field-quiet" role="status">
        {status}
      </p>
    </fieldset>
  );
}

function BandKey() {
  return (
    <ul className="model-key" aria-label="Bands">
      <li>
        <span className="swatch band-outer" aria-hidden="true" />
        {BANDS.outer.words}
      </li>
      <li>
        <span className="swatch band-inner" aria-hidden="true" />
        {BANDS.inner.words}
      </li>
      <li>
        <span className="swatch band-middle" aria-hidden="true" />
        {BANDS.middle.words} (line)
      </li>
    </ul>
  );
}

/** Each day's chance of at least 1, 6 and 12 inches, with the members behind it. */
function ChanceTable({ view }: { view: ProbabilityView }) {
  const thresholds = SNOW_THRESHOLDS.map((t) => `${t} in`);
  return (
    <div className="chances">
      <h3 className="row-heading">Chance of snow by day</h3>
      <table className="chance-table">
        <caption className="field-quiet">
          The chance of at least {SNOW_THRESHOLDS.slice(0, -1).join(", ")} and{" "}
          {SNOW_THRESHOLDS.at(-1)} inches of snow each day, from {view.members} members of the{" "}
          {listWords(view.modelNames) || "ensembles"}, each model counted equally. A dash means the
          ensembles don&apos;t cover the whole day.
        </caption>
        <thead>
          <tr>
            <th scope="col">Day</th>
            {thresholds.map((t) => (
              <th key={t} scope="col">
                <span className="visually-hidden">At least </span>
                {t}
              </th>
            ))}
            <th scope="col">Members</th>
          </tr>
        </thead>
        <tbody>
          {view.days.map((day) => (
            <tr key={day.date}>
              {/* Two weeks repeat every weekday, so each row has its date (MEDI-276). */}
              <th scope="row">
                <abbr title={day.dayName}>{day.dayName.slice(0, 3)}</abbr>
                {dayDate(day.date).slice(3)}
              </th>
              {day.chances.map((chance, i) => (
                <td key={thresholds[i]}>
                  {chanceText(chance) === "<1%" ? (
                    <>
                      <span aria-hidden="true">&lt;1%</span>
                      <span className="visually-hidden">under 1%</span>
                    </>
                  ) : (
                    <Shown text={chanceText(chance)} />
                  )}
                </td>
              ))}
              <td>{day.members}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <p className="field-quiet">
        Ensembles run on a coarse grid, about {ENSEMBLE_GRID_KM} km across, so they can miss local
        mountain effects, such as snow a ridge squeezes out or blocks. The models view has
        finer-grid models.
      </p>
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

function DayRanges({ days, hours, times }: { days: SnowDay[]; hours: number; times: string[] }) {
  return (
    <ol className="day-ranges">
      {days.map((day) => {
        const count = times.filter((t) => t.startsWith(day.date)).length;
        return (
          <li key={day.date} style={{ flexBasis: `${(count / hours) * 100}%` }}>
            <span className="day-name">
              <span className="long">{day.dayName}</span>
              <span className="short" aria-hidden="true">
                {day.dayName.slice(0, 3)}
              </span>
            </span>
            <span className={day.snow && !isNoSnow(day.snow) ? "day-range" : "day-range day-none"}>
              {dayRangeText(day)}
            </span>
            <span className="day-temps">
              <span aria-hidden="true">
                {day.highF === null ? "—" : `${degrees(day.highF)}°`} /{" "}
                {day.lowF === null ? "—" : `${degrees(day.lowF)}°`}
              </span>
              <span className="visually-hidden">
                High {day.highF === null ? "no data" : `${degrees(day.highF)}°F`}, low{" "}
                {day.lowF === null ? "no data" : `${degrees(day.lowF)}°F`}
              </span>
            </span>
          </li>
        );
      })}
    </ol>
  );
}

/**
 * One cell per local date, as wide as that date's hours on the charts' time scale, so each cell's
 * left edge is the charts' midnight line. Hidden from screen readers: the slider says the date.
 */
export function DayBand({ times }: { times: string[] }) {
  const hours = times.length;
  return (
    <ol className="day-band" aria-hidden="true">
      {dayCells(times).map((cell) => {
        const [weekday, month, day] = dayDate(cell.date).split(" ");
        return (
          <li key={cell.date} style={{ flexBasis: `${(cell.count / hours) * 100}%` }}>
            <span>{weekday}</span> <span>{`${month} ${day}`}</span>
          </li>
        );
      })}
    </ol>
  );
}

function DayNames({ frame, days }: { frame: Frame; days: SnowDay[] }) {
  return (
    <Svg frame={frame} height={24}>
      {days.map((day) => {
        const first = frame.times.findIndex((t) => t.startsWith(day.date));
        const count = frame.times.filter((t) => t.startsWith(day.date)).length;
        const centre = frame.x(first + count / 2);
        return (
          <text key={day.date} className="tick" x={centre} y={18} textAnchor="middle">
            {frame.width < 560 ? day.dayName.slice(0, 3) : day.dayName}
          </text>
        );
      })}
    </Svg>
  );
}

export function SnowField({
  hourly,
  days,
  start,
  startAsPhone = true,
  probabilities,
  startHidden = [],
  startView = "models",
  startNow = null,
}: {
  hourly: HourlyForecast;
  days: SnowDay[];
  start: number;
  /** The layout of the first render, before the browser is measured. */
  startAsPhone?: boolean;
  /** The probability view. Without it the field has no view switch. */
  probabilities?: ProbabilityPanel | undefined;
  /**
   * The ids of the models whose lines are off on the first render. After it, the reader's own
   * stored choice wins when the device holds one, even "every line on". Only tests pass this.
   */
  startHidden?: string[];
  /** The view of the first render. Probability only shows once its data is ready. */
  startView?: ChartView;
  /**
   * The clock for the first render, in milliseconds since 1970. Without it the current-hour line
   * waits for the browser's clock, so the server's and the browser's first render match.
   */
  startNow?: number | null | undefined;
}) {
  const { ref, width, phone } = usePlotSize(startAsPhone);
  const [hour, setHour] = useState(start);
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
  const hiddenSet = new Set(hidden);
  const shown = showOnly(hourly, hiddenSet);
  const someHidden = shown.models.length < hourly.models.length;
  const [chosen, setChosen] = useState<ChartView>(startView);
  const bands = probabilities?.status === "ready" ? probabilities.view : null;
  const view: ChartView = bands ? chosen : "models";
  const press = useRef<{ x: number; y: number; dragging: boolean } | null>(null);
  const sliderId = useId();
  const hours = hourly.times.length;
  const frame: Frame = {
    width,
    x: (i) => xAt(i, width, hours),
    times: hourly.times,
    hour,
    now: now === null ? null : nowHour(hourly.times, now),
    card: !phone,
  };
  const read = readingsAt(shown, hour);
  const words = bands
    ? {
        snow: snowWords(bands.snowTotal[hour] ?? null),
        water: waterWords(bands.precipitationTotal[hour] ?? null),
        gust: gustWords(bands.gust[hour] ?? null),
      }
    : null;
  const box = sliderBox(width, hours, THUMB);

  const moveTo = (e: PointerEvent<HTMLDivElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    setHour(hourAt(e.clientX - rect.left, rect.width, hours));
  };
  // A finger that lands on a chart may only want to scroll the page, so touch moves the stake once
  // it goes sideways, or on a tap. The browser cancels the pointer when it takes over a scroll.
  const plot = {
    onPointerDown: (e: PointerEvent<HTMLDivElement>) => {
      const mouse = e.pointerType === "mouse";
      press.current = { x: e.clientX, y: e.clientY, dragging: mouse };
      if (!mouse) return;
      e.currentTarget.setPointerCapture?.(e.pointerId);
      moveTo(e);
    },
    onPointerMove: (e: PointerEvent<HTMLDivElement>) => {
      const start = press.current;
      if (start && !start.dragging && isSideways(e.clientX - start.x, e.clientY - start.y)) {
        start.dragging = true;
        e.currentTarget.setPointerCapture?.(e.pointerId);
      }
      if (e.pointerType === "mouse" || start?.dragging) moveTo(e);
    },
    onPointerUp: (e: PointerEvent<HTMLDivElement>) => {
      const start = press.current;
      press.current = null;
      const tap = start && Math.hypot(e.clientX - start.x, e.clientY - start.y) < 6;
      if (tap && !start.dragging) moveTo(e);
    },
    onPointerCancel: () => {
      press.current = null;
    },
  };

  const card = (values: ReactNode) =>
    phone ? null : (
      <StakeCard frame={frame} label={read.label}>
        {values}
      </StakeCard>
    );

  const banded = view === "probability" && bands !== null && words !== null;

  return (
    <div className="field-board">
      {probabilities ? <ViewSwitch view={view} panel={probabilities} onChange={setChosen} /> : null}
      {banded ? <BandKey /> : null}
      <ModelKey
        models={hourly.models}
        hidden={hiddenSet}
        hour={hour}
        open={openCard}
        shading={
          banded ? "" : shadingText(shown.models.filter((m) => m.inConsensus).map((m) => m.name))
        }
        onToggle={toggleLine}
        onOpen={setOpenCard}
      />
      <Row
        className="row-days"
        reading={
          <>
            <h3 className="row-heading">Snow by day</h3>
            <p className="field-quiet">Lowest to highest model, inches. High and low °F.</p>
          </>
        }
      >
        <DayRanges days={days} hours={hours} times={hourly.times} />
      </Row>

      {/* The hourly charts. The stake row sticks to the top of the screen while they scroll past,
          and lets go after the last one. */}
      <div className="field-hours">
        <Row
          className="row-slider"
          plotRef={ref}
          reading={
            <>
              <label className="row-heading" htmlFor={sliderId}>
                Snow stake hour
              </label>
              <p className="large-reading">{read.label}</p>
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
              { marginLeft: box.left, width: box.width, "--thumb": `${THUMB}px` } as CSSProperties
            }
          />
          <DayBand times={hourly.times} />
        </Row>

        {banded ? (
          <Row
            plot={plot}
            reading={
              <>
                <h3 className="row-heading">Snow total</h3>
                <BandReading words={words.snow} unit=" in" />
              </>
            }
          >
            <BandSnowChart frame={frame} bands={bands.snowTotal} phone={phone} />
            {card(<BandCard words={words.snow} unit=" in" />)}
          </Row>
        ) : (
          <Row
            plot={plot}
            reading={
              <>
                <h3 className="row-heading">Snow total</h3>
                <ModelReadings models={read.snow.models} unit=" in" />
                <p className="field-quiet">
                  {someHidden ? "Models shown" : "All models"} <Shown text={read.snow.range} />,
                  middle <Shown text={read.snow.middle} /> (dotted)
                </p>
                {read.snowMath ? (
                  <p className="field-quiet snow-math-line">{read.snowMath}</p>
                ) : null}
              </>
            }
          >
            <SnowChart frame={frame} hourly={shown} phone={phone} />
            {card(<ModelCard models={read.snow.models} unit=" in" />)}
          </Row>
        )}

        {read.depth ? (
          <Row
            plot={plot}
            reading={
              <>
                <h3 className="row-heading">Snow depth</h3>
                <ModelReadings models={read.depth.models} unit=" in" />
                <p className="field-quiet">
                  Each model&apos;s estimate for its grid square, not a measurement. It can be far
                  from the depth at this point.
                </p>
              </>
            }
          >
            <DepthChart frame={frame} hourly={shown} />
            {card(<ModelCard models={read.depth.models} unit=" in" />)}
          </Row>
        ) : null}

        <Row
          plot={plot}
          reading={
            <>
              <h3 className="row-heading">Temperature</h3>
              <ModelReadings models={read.temperature.models} unit="°F" />
              <p className="field-quiet">
                {someHidden ? "Models shown" : "All models"}{" "}
                <Shown text={read.temperature.range} unit="°F" />
              </p>
            </>
          }
        >
          <TemperatureChart frame={frame} hourly={shown} />
          {card(<ModelCard models={read.temperature.models} unit="°F" />)}
        </Row>

        {banded ? (
          <Row
            plot={plot}
            reading={
              <>
                <h3 className="row-heading">Precipitation total</h3>
                <BandReading words={words.water} unit=" in" />
                <p className="field-quiet">Rain and snow as water, from the first hour.</p>
              </>
            }
          >
            <BandWaterChart frame={frame} bands={bands.precipitationTotal} />
            {card(<BandCard words={words.water} unit=" in" />)}
          </Row>
        ) : (
          <Row
            plot={plot}
            reading={
              <>
                <h3 className="row-heading">Water per hour</h3>
                <p className="large-reading">
                  <Shown text={read.water} />
                </p>
                <ul className="water-key field-quiet" aria-label="Key">
                  <li>
                    <span className="swatch snow-swatch" aria-hidden="true" />
                    Snow
                  </li>
                  <li>
                    <span className="swatch rain-swatch" aria-hidden="true" />
                    Rain
                  </li>
                </ul>
              </>
            }
          >
            <WaterChart frame={frame} hourly={hourly} />
            {card(
              (read.water ?? "—").split(", ").map((part) => <strong key={part}>{part}</strong>),
            )}
          </Row>
        )}

        {banded ? (
          <Row
            plot={plot}
            reading={
              <>
                <h3 className="row-heading">Gusts</h3>
                <BandReading words={words.gust} unit=" mph" />
                <p className="field-quiet">
                  {read.wind.direction
                    ? `Wind from the ${read.wind.direction}.`
                    : "Direction not given."}{" "}
                  Only the GFS and ECMWF ensembles send gusts.
                </p>
              </>
            }
          >
            <BandWindChart frame={frame} bands={bands.gust} direction={hourly.direction} />
            {card(<BandCard words={words.gust} unit=" mph" />)}
          </Row>
        ) : (
          <Row
            plot={plot}
            reading={
              <>
                <h3 className="row-heading">Wind and gusts</h3>
                <p className="large-reading">
                  <Shown text={read.wind.speed} unit=" mph" />
                </p>
                <p className="field-quiet">
                  {read.wind.direction ? `From the ${read.wind.direction}` : "Direction not given"},{" "}
                  {read.wind.gust}
                </p>
              </>
            }
          >
            <WindChart frame={frame} hourly={hourly} />
            {card(
              <>
                <strong>{read.wind.speed === null ? "—" : `Wind ${read.wind.speed} mph`}</strong>
                <p>{read.wind.gust.replace(/^g/, "G")}</p>
              </>,
            )}
          </Row>
        )}

        <Row className="row-day-names" plot={plot} reading={null}>
          <DayNames frame={frame} days={days} />
        </Row>
      </div>

      {banded ? <ChanceTable view={bands} /> : null}
    </div>
  );
}

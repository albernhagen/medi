"use client";

// The snow field (design.md: The snow field): every model's hourly rows on one time axis, drawn as
// plain SVG at the measured pixel width so text never shrinks, with a snow stake that reads every
// model at the chosen hour. The rules live in stake.ts and chart-geometry.ts; this file draws.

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
import type { HourlyForecast, ModelSeries, SnowDay, Spread, Value } from "./forecast";
import {
  NAMED_KEYS,
  dayRangeText,
  degrees,
  hourAt,
  readingsAt,
  sliderBox,
  snowTop,
  xAt,
  type ModelReading,
} from "./stake";

/** Width before the browser measures: the 360 px phone less its 16 px side padding. */
export const PHONE_PLOT_WIDTH = 328;
/** The slider thumb's width in px; globals.css sizes the thumb from the same number. */
export const THUMB = 24;
const PHONE_QUERY = "(max-width: 700px)";

function usePlotSize() {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(PHONE_PLOT_WIDTH);
  const [phone, setPhone] = useState(true);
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
}

const named = (models: ModelSeries[]) =>
  NAMED_KEYS.map((key) => models.find((m) => m.key === key)).filter(
    (m): m is ModelSeries => m !== undefined,
  );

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

/** Gridlines at the ticks, tick values at the left, and a line at each midnight. */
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
        <g key={t}>
          <line className="grid" x1={0} x2={frame.width} y1={y(t)} y2={y(t)} />
          <text className="tick" x={4} y={y(t) - 4}>
            {t}
          </text>
        </g>
      ))}
      <Midnights frame={frame} top={top} bottom={bottom} />
    </g>
  );
}

function Midnights({ frame, top, bottom }: { frame: Frame; top: number; bottom: number }) {
  return (
    <g>
      {frame.times.map((time, i) =>
        time.endsWith("T00:00") && i > 0 ? (
          <line key={time} className="grid" x1={frame.x(i)} x2={frame.x(i)} y1={top} y2={bottom} />
        ) : null,
      )}
    </g>
  );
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
  // NBM is drawn last, on top of the others.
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
  const ticks = Array.from({ length: domainTop / 2 + 1 }, (_, k) => k * 2);
  const xs = frame.times.map((_, i) => frame.x(i));
  const lows = lowsOf(hourly.snowTotal);
  const lines = named(hourly.models).map((model) => ({ model, values: model.snowTotal }));
  const lastLow = lows.findLastIndex((v) => v !== null);
  const solidTop = lastLow < 0 ? bottom : y(lows[lastLow]!);
  const stakeX = frame.x(frame.hour);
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
      {bottom - solidTop >= 24 ? (
        <text className="solid-label" x={frame.x(lastLow)} y={bottom - 8} textAnchor="end">
          {phone ? "Every model has this" : "Every model has at least this much"}
        </text>
      ) : null}
      <path
        className="middle"
        d={linePath(hourly.snowTotal.map((s, i) => [xs[i]!, s ? y(s.middle) : null]))}
      />
      <ModelLines frame={frame} y={y} lines={lines} />
      <g className="pole">
        {Array.from({ length: domainTop }, (_, k) => (
          <rect
            key={k}
            className={k % 2 === 0 ? "pole-navy" : "pole-white"}
            x={stakeX - 4}
            width={8}
            y={y(k + 1)}
            height={y(k) - y(k + 1)}
          />
        ))}
      </g>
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
  const { domain, ticks } = niceDomain(min, max, 3);
  const y = linearScale(domain, [bottom, top]);
  const xs = frame.times.map((_, i) => frame.x(i));
  const lines = named(hourly.models).map((model) => ({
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
      <text className="tick" x={frame.width - 4} y={y(32) - 4} textAnchor="end">
        Freezing, 32°F
      </text>
      <ModelLines frame={frame} y={y} lines={lines} />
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
      <StakeLine frame={frame} top={0} bottom={height} />
    </Svg>
  );
}

const ARROW = 12;

function WindChart({ frame, hourly }: { frame: Frame; hourly: HourlyForecast }) {
  const height = 136;
  const arrowRow = ARROW + 8;
  const top = arrowRow + 16;
  const bottom = height - 1;
  const values = [...hourly.wind, ...hourly.gust].filter((v): v is number => v !== null);
  const { domain, ticks } = niceDomain(0, Math.max(1, ...values), 2);
  const y = linearScale(domain, [bottom, top]);
  const xs = frame.times.map((_, i) => frame.x(i));
  // One arrow every 3 hours, or every 6, 9... when 3 hours is narrower than an arrow.
  const every = markStep(frame.x(1) - frame.x(0), ARROW + 4, 3);
  return (
    <Svg frame={frame} height={height}>
      <Grid frame={frame} y={y} ticks={ticks} top={arrowRow} bottom={bottom} />
      <path className="range" d={bandPath(xs, scaled(hourly.wind, y), scaled(hourly.gust, y))} />
      <path className="line gust" d={linePath(xs.map((x, i) => [x, scaled(hourly.gust, y)[i]!]))} />
      <path className="line wind" d={linePath(xs.map((x, i) => [x, scaled(hourly.wind, y)[i]!]))} />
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
      <StakeLine frame={frame} top={0} bottom={height} />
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
        <li key={m.key}>
          <span className={`swatch model-${m.key}`} aria-hidden="true" />
          <span className="model-name">{m.name}</span>{" "}
          <span className="stake-value">
            <Shown text={m.text} unit={unit} />
          </span>
        </li>
      ))}
    </ul>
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
            <span className="day-range">{dayRangeText(day)}</span>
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
}: {
  hourly: HourlyForecast;
  days: SnowDay[];
  start: number;
}) {
  const { ref, width, phone } = usePlotSize();
  const [hour, setHour] = useState(start);
  const pressed = useRef(false);
  const sliderId = useId();
  const hours = hourly.times.length;
  const frame: Frame = {
    width,
    x: (i) => xAt(i, width, hours),
    times: hourly.times,
    hour,
  };
  const read = readingsAt(hourly, hour);
  const box = sliderBox(width, hours, THUMB);

  const moveTo = (e: PointerEvent<HTMLDivElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    setHour(hourAt(e.clientX - rect.left, rect.width, hours));
  };
  const release = () => {
    pressed.current = false;
  };
  const plot = {
    onPointerDown: (e: PointerEvent<HTMLDivElement>) => {
      pressed.current = true;
      e.currentTarget.setPointerCapture?.(e.pointerId);
      moveTo(e);
    },
    onPointerMove: (e: PointerEvent<HTMLDivElement>) => {
      if (e.pointerType === "mouse" || pressed.current) moveTo(e);
    },
    onPointerUp: release,
    onPointerCancel: release,
  };

  return (
    <div className="field-board">
      <Row
        className="row-days"
        reading={
          <>
            <h3 className="row-heading">Snow by day</h3>
            <p className="field-quiet">Lowest to highest model, in. High and low °F.</p>
          </>
        }
      >
        <DayRanges days={days} hours={hours} times={hourly.times} />
      </Row>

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
          aria-valuetext={read.label}
          onChange={(e) => setHour(Number(e.currentTarget.value))}
          style={
            { marginLeft: box.left, width: box.width, "--thumb": `${THUMB}px` } as CSSProperties
          }
        />
      </Row>

      <Row
        plot={plot}
        reading={
          <>
            <h3 className="row-heading">Snow total, in</h3>
            <ModelReadings models={read.snow.models} />
            <p className="field-quiet">
              All models <Shown text={read.snow.range} />, middle <Shown text={read.snow.middle} />
            </p>
          </>
        }
      >
        <SnowChart frame={frame} hourly={hourly} phone={phone} />
      </Row>

      <Row
        plot={plot}
        reading={
          <>
            <h3 className="row-heading">Temperature, °F</h3>
            <ModelReadings models={read.temperature.models} unit="°" />
            <p className="field-quiet">
              All models <Shown text={read.temperature.range} unit="°" />
            </p>
          </>
        }
      >
        <TemperatureChart frame={frame} hourly={hourly} />
      </Row>

      <Row
        plot={plot}
        reading={
          <>
            <h3 className="row-heading">Water per hour, in</h3>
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
      </Row>

      <Row
        plot={plot}
        reading={
          <>
            <h3 className="row-heading">Wind, mph</h3>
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
      </Row>

      <Row className="row-day-names" plot={plot} reading={null}>
        <DayNames frame={frame} days={days} />
      </Row>
    </div>
  );
}

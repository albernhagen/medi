"use client";
// The sample snow chart on /welcome (design.md: The snow field): one line per model, shading from the
// lowest to the highest, and a stake the reader moves. The values are in sample.ts, so moving the
// stake asks nothing of the network. The server draws it at Tuesday 6 AM, so it reads without
// JavaScript. The drawing is measured in steps across and inches up, and stretches to its box; its
// text is HTML, so it never shrinks.
import { useId, useState, type CSSProperties, type PointerEvent } from "react";
import { Measure } from "../../components/measure";
import { spokenLengths, tickLabel } from "../../lib/units";
import { bandPath, linePath } from "../forecast/chart-geometry";
import { LineSample } from "../forecast/model-key";
import { usePlotPointer } from "../forecast/plot-pointer";
import { hourAt, sliderBox } from "../forecast/stake";
import {
  DAYS,
  readingAt,
  SAMPLE_MODELS,
  SNOW_TOP,
  spreadAt,
  START_STEP,
  STEPS,
  STEPS_PER_DAY,
} from "./sample";

/** The slider thumb's width in px. */
const THUMB = 24;
const TICKS = [0, 5, 10, 15, 20, SNOW_TOP];

const xs = Array.from({ length: STEPS }, (_, step) => step);
const y = (inches: number) => SNOW_TOP - inches;
const left = (step: number) => `${(step / STEPS) * 100}%`;
const top = (inches: number) => `${(y(inches) / SNOW_TOP) * 100}%`;

const RANGE = bandPath(
  xs,
  xs.map((step) => y(spreadAt(step).low)),
  xs.map((step) => y(spreadAt(step).high)),
);
const LINES = SAMPLE_MODELS.map((model) => ({
  key: model.key,
  name: model.name,
  path: linePath(model.totals.map((total, step) => [step, y(total)])),
  end: model.totals.at(-1)!,
}));

/** The chart and its state: the step the stake stands at. */
export function SampleChart() {
  const [step, setStep] = useState(START_STEP);
  return <SampleChartView step={step} onStep={setStep} />;
}

/** What the chart shows at one step, apart from the state so tests can render it. */
export function SampleChartView({
  step,
  onStep,
}: {
  step: number;
  onStep: (step: number) => void;
}) {
  const sliderId = useId();
  const reading = readingAt(step);
  const pointer = usePlotPointer((e: PointerEvent<HTMLDivElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    onStep(hourAt(e.clientX - rect.left, rect.width, STEPS));
  });

  return (
    <div className="welcome-board">
      <div>
        <p className="welcome-row-heading">Snow by {reading.hour}</p>
        <p className="welcome-range">
          <Measure text={reading.range} />
        </p>
        <ul className="model-readings">
          {reading.models.map((model) => (
            <li key={model.key}>
              <LineSample modelKey={model.key} />
              <span className="model-name">{model.name}</span>{" "}
              <span className="stake-value">
                <Measure text={model.text} />
              </span>
            </li>
          ))}
        </ul>
      </div>

      <div className="welcome-chart">
        <div className="plot interactive welcome-plot" aria-hidden="true" {...pointer}>
          <svg
            width="100%"
            height="100%"
            viewBox={`0 0 ${STEPS} ${SNOW_TOP}`}
            preserveAspectRatio="none"
          >
            {TICKS.map((inches) => (
              <line
                key={inches}
                className="grid"
                x1={0}
                x2={STEPS}
                y1={y(inches)}
                y2={y(inches)}
                vectorEffect="non-scaling-stroke"
              />
            ))}
            {DAYS.slice(1).map((day, i) => (
              <line
                key={day}
                className="grid"
                x1={(i + 1) * STEPS_PER_DAY}
                x2={(i + 1) * STEPS_PER_DAY}
                y1={0}
                y2={SNOW_TOP}
                vectorEffect="non-scaling-stroke"
              />
            ))}
            <path className="range" d={RANGE} />
            {LINES.map((line) => (
              <path
                key={line.key}
                className={`line model-${line.key}`}
                d={line.path}
                vectorEffect="non-scaling-stroke"
              />
            ))}
          </svg>
          {TICKS.map((inches) => (
            <span key={inches} className="welcome-tick" style={{ top: top(inches) }}>
              {tickLabel(inches, inches === SNOW_TOP)}
            </span>
          ))}
          {LINES.map((line) => (
            <span
              key={line.key}
              className={`welcome-name welcome-${line.key}`}
              style={{ left: left(STEPS - 1), top: top(line.end) }}
            >
              {line.name}
            </span>
          ))}
          <svg
            className="welcome-stake"
            style={{ left: left(step) }}
            viewBox={`0 0 1 ${SNOW_TOP}`}
            preserveAspectRatio="none"
          >
            {Array.from({ length: SNOW_TOP }, (_, inch) => (
              <rect
                key={inch}
                className={inch % 2 === 0 ? "pole-white" : "pole-black"}
                y={inch}
                width={1}
                height={1}
              />
            ))}
          </svg>
          {reading.models.map((model) => (
            <span
              key={model.key}
              className={`welcome-dot welcome-${model.key}`}
              style={{ left: left(step), top: top(model.value) }}
            />
          ))}
        </div>
        <label className="welcome-slider-label" htmlFor={sliderId}>
          Day and hour
        </label>
        <input
          id={sliderId}
          className="stake-slider"
          type="range"
          min={0}
          max={STEPS - 1}
          step={1}
          value={step}
          autoComplete="off"
          aria-valuetext={`${reading.hourWords}: ${spokenLengths(reading.range)}`}
          onChange={(e) => onStep(Number(e.currentTarget.value))}
          style={
            {
              marginLeft: -THUMB / 2,
              width: `calc(${sliderBox(100, STEPS, 0).width}% + ${THUMB}px)`,
              "--thumb": `${THUMB}px`,
            } as CSSProperties
          }
        />
        <div className="welcome-days" aria-hidden="true">
          {DAYS.map((day) => (
            <span key={day}>{day.slice(0, 3)}</span>
          ))}
        </div>
      </div>
    </div>
  );
}

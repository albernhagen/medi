// The Light strip under the weather symbols (MEDI-661; docs/features/light.md): its drawing, its key,
// the text screen readers get and what the four words mean. The rule is in light.ts.
import { useId, type ReactNode } from "react";
import { useUnits } from "../../components/account-units";
import { Measure } from "../../components/measure";
import { distance, type UnitSystem } from "../../lib/units";
import {
  BLUEBIRD_CLOUD,
  FLAT_CLOUD,
  FLAT_MID_LOW_CLOUD,
  LIGHT_WORDS,
  LIGHTS,
  SOCKED_HUMIDITY,
  SOCKED_LOW_CLOUD,
  type ForecastLight,
  type Light,
  type LightCell,
} from "./light";
import { dayDate } from "./stake";

/** The strip's cells, and the gap that parts them from the symbols above, in px. */
const CELL_PX = 12;
const GAP_PX = 4;
/** The whole drawing's height, whatever the data. */
export const LIGHT_STRIP_PX = GAP_PX + CELL_PX;
const KEY_PX = 12;

/** Dark stripes over Socked in, so the darkest step never rests on its colour alone. */
function Hatch({ id }: { id: string }) {
  return (
    <pattern
      id={id}
      width={5}
      height={5}
      patternUnits="userSpaceOnUse"
      patternTransform="rotate(45)"
    >
      <rect className="light-hatch" width={2} height={5} />
    </pattern>
  );
}

function LightRect({
  light,
  hatch,
  ...box
}: {
  light: Light;
  /** The id of the drawing's own Hatch. */
  hatch: string;
  x: number;
  y: number;
  width: number;
  height: number;
}) {
  return (
    <>
      <rect className={`light-cell light-${light}`} {...box} />
      {light === "socked-in" ? <rect {...box} fill={`url(#${hatch})`} /> : null}
    </>
  );
}

/**
 * One cell per weather symbol's block, coloured by its light. A night cell has only the night tint,
 * and a daytime one with no data is bare. The drawing is hidden from screen readers, which get
 * LightByDay. `children` are the lines every chart shares, drawn over the cells.
 */
export function LightStrip({
  width,
  x,
  cells,
  children,
}: {
  width: number;
  /** An hour's place in px. */
  x: (hour: number) => number;
  cells: LightCell[];
  children?: ReactNode;
}) {
  const hatch = useId();
  return (
    <svg
      className="light-strip"
      width={width}
      height={LIGHT_STRIP_PX}
      viewBox={`0 0 ${width} ${LIGHT_STRIP_PX}`}
      aria-hidden="true"
    >
      <defs>
        <Hatch id={hatch} />
      </defs>
      {cells.map(({ from, to, light }) => {
        const box = { x: x(from), y: GAP_PX, height: CELL_PX };
        const cell = x(to) - x(from);
        if (light === null) return null;
        if (light === "night") {
          return <rect key={from} className="night" {...box} width={cell} />;
        }
        return (
          <LightRect
            key={from}
            light={light}
            hatch={hatch}
            {...box}
            width={Math.max(1, cell - 1)}
          />
        );
      })}
      {children}
    </svg>
  );
}

/** The strip in words: the light of each day shown, over its daytime hours. */
export function LightByDay({ days }: { days: ForecastLight["days"] }) {
  if (days.length === 0) return null;
  return (
    <ul className="visually-hidden" aria-label="Daytime light by day">
      {days.map(({ date, light }) => (
        <li key={date}>{`${dayDate(date)}: ${light ? LIGHT_WORDS[light.light] : "no data"}`}</li>
      ))}
    </ul>
  );
}

/** The four words beside their colours, best light first. */
export function LightKey() {
  const hatch = useId();
  return (
    <ul className="light-key" aria-label="Light strip colours">
      {LIGHTS.map((light) => (
        <li key={light}>
          <svg className="light-sample" width={KEY_PX} height={KEY_PX} aria-hidden="true">
            {light === "socked-in" ? (
              <defs>
                <Hatch id={hatch} />
              </defs>
            ) : null}
            <LightRect light={light} hatch={hatch} x={0} y={0} width={KEY_PX} height={KEY_PX} />
          </svg>
          {LIGHT_WORDS[light]}
        </li>
      ))}
    </ul>
  );
}

const meanings = (units: UnitSystem): Record<Light, string> => ({
  bluebird: `sun all day. Under ${BLUEBIRD_CLOUD}% cloud and no snow or rain in the daytime.`,
  "mixed-sun": "sun and cloud by turns. Anything between Bluebird and Flat light.",
  "flat-light": `no shadows, so bumps are hard to see. Cloud of ${FLAT_CLOUD}% or more, middle and low cloud adding up to ${FLAT_MID_LOW_CLOUD}% or more, or snow or rain in at least half the daytime hours.`,
  "socked-in": `you are in the cloud. In at least half the daytime hours, low cloud of ${SOCKED_LOW_CLOUD}% or more with visibility under ${distance(1, units)} or humidity of ${SOCKED_HUMIDITY}% or more.`,
});

/** What each word means, one line per word, closed under the hourly charts. */
export function LightMeanings() {
  const words = meanings(useUnits());
  return (
    <details className="how-to-read light-words">
      <summary>What the light words mean</summary>
      <div className="how-to-read-body">
        {LIGHTS.map((light) => (
          <p key={light}>
            <strong>{LIGHT_WORDS[light]}:</strong> <Measure text={words[light]} />
          </p>
        ))}
      </div>
    </details>
  );
}

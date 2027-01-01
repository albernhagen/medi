// The aspect and elevation rose (design.md, Avalanche problem): one drawing for the forecast's problems and
// the avalanches reported nearby (MEDI-693), so the two compare at a glance. It carries no text but the
// compass letters; what it shows stands in words beside it, so it is hidden from screen readers.
import { ASPECTS, type Band } from "./avalanche-forecast";

const RINGS: Record<Band, [number, number]> = {
  upper: [0, 18],
  middle: [18, 34],
  lower: [34, 50],
};

function sectorPath(index: number, [inner, outer]: [number, number]): string {
  const start = ((index * 45 - 22.5 - 90) * Math.PI) / 180;
  const end = ((index * 45 + 22.5 - 90) * Math.PI) / 180;
  const point = (r: number, a: number) =>
    `${(r * Math.cos(a)).toFixed(2)},${(r * Math.sin(a)).toFixed(2)}`;
  if (inner === 0) {
    return `M0,0L${point(outer, start)}A${outer},${outer} 0 0 1 ${point(outer, end)}Z`;
  }
  return (
    `M${point(inner, start)}L${point(outer, start)}` +
    `A${outer},${outer} 0 0 1 ${point(outer, end)}` +
    `L${point(inner, end)}A${inner},${inner} 0 0 0 ${point(inner, start)}Z`
  );
}

/** Eight aspects around three rings: above treeline in the centre, below treeline outside. */
export function AspectRose({
  locations,
  strengths,
}: {
  /** "north upper" style keys: an aspect and a band. */
  locations: ReadonlySet<string>;
  /** How strongly each is filled, above 0 to 1; all fully when missing (MEDI-695). */
  strengths?: ReadonlyMap<string, number>;
}) {
  return (
    <svg width="140" height="140" viewBox="-70 -70 140 140" aria-hidden="true">
      {(Object.keys(RINGS) as Band[]).flatMap((band) =>
        ASPECTS.map((aspect, i) => (
          <path
            key={`${aspect}-${band}`}
            className={locations.has(`${aspect} ${band}`) ? "rose-on" : "rose-off"}
            fillOpacity={strengths?.get(`${aspect} ${band}`)}
            d={sectorPath(i, RINGS[band])}
          />
        )),
      )}
      <text className="axis" x="0" y="-54" textAnchor="middle">
        N
      </text>
      <text className="axis" x="58" y="4" textAnchor="middle">
        E
      </text>
      <text className="axis" x="0" y="64" textAnchor="middle">
        S
      </text>
      <text className="axis" x="-58" y="4" textAnchor="middle">
        W
      </text>
    </svg>
  );
}

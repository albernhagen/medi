// Avalanche danger block and problem rose (design.md, Components). Server components: plain SVG
// with the meaning in text beside it, so the drawings are hidden from screen readers.

import { ASPECTS, type AvalancheProblem, type Band, type DangerRow } from "./forecast";

function dangerClass(row: DangerRow): string {
  return row.level === null ? "danger-none" : `danger-${row.level}`;
}

/** A mountain cut into three elevation bands, top band first, each in its danger colour. */
export function DangerBlock({ rows }: { rows: DangerRow[] }) {
  // Band edges on a 96 px tall triangle with a 120 px base.
  const bands = ["M60,4L84,36L36,36Z", "M36,36L84,36L108,68L12,68Z", "M12,68L108,68L124,92L-4,92Z"];
  return (
    <div className="danger-block">
      <svg width="128" height="96" viewBox="-4 0 128 96" aria-hidden="true">
        {rows.map((row, i) => (
          <path key={row.band} className={`band ${dangerClass(row)}`} d={bands[i]} />
        ))}
      </svg>
      <ul className="danger-rows">
        {rows.map((row) => (
          <li key={row.band}>
            <span className={`danger-chip ${dangerClass(row)}`}>{row.label}</span>
            <span>, {row.bandName}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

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
export function ProblemRose({ problem }: { problem: AvalancheProblem }) {
  return (
    <svg width="140" height="140" viewBox="-70 -70 140 140" aria-hidden="true">
      {(Object.keys(RINGS) as Band[]).flatMap((band) =>
        ASPECTS.map((aspect, i) => (
          <path
            key={`${aspect}-${band}`}
            className={problem.locations.has(`${aspect} ${band}`) ? "rose-on" : "rose-off"}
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

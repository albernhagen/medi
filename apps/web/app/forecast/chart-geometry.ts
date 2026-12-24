// Pure drawing helpers for the forecast charts: scales, SVG paths and label placement.
// No React, so the rules design.md sets for charts are unit tested here.

export type Point = [x: number, y: number | null];

export interface LinearScale {
  (value: number): number;
  domain: [number, number];
}

export function linearScale([d0, d1]: [number, number], [r0, r1]: [number, number]): LinearScale {
  const span = d1 - d0 || 1;
  const scale = ((value: number) => r0 + ((value - d0) / span) * (r1 - r0)) as LinearScale;
  scale.domain = [d0, d1];
  return scale;
}

/** A round step (1, 2 or 5 times a power of ten) that splits the range into about `count` parts. */
export function niceStep(range: number, count: number): number {
  if (!(range > 0)) return 1;
  const raw = range / count;
  const power = 10 ** Math.floor(Math.log10(raw));
  const unit = raw / power;
  const nice = unit <= 1 ? 1 : unit <= 2 ? 2 : unit <= 5 ? 5 : 10;
  return nice * power;
}

/** Domain widened to round numbers, plus the tick values inside it. */
export function niceDomain(
  min: number,
  max: number,
  count = 3,
): { domain: [number, number]; ticks: number[] } {
  const low = Math.min(min, max);
  const high = Math.max(min, max, low + 1e-9);
  const step = niceStep(high - low, count);
  const d0 = Math.floor(low / step) * step;
  const d1 = Math.ceil(high / step) * step;
  const ticks: number[] = [];
  for (let t = d0; t <= d1 + step / 2; t += step) ticks.push(Number(t.toFixed(6)));
  return { domain: [d0, d1], ticks };
}

const round = (n: number) => Math.round(n * 10) / 10;

/** An SVG path through the points that lifts the pen over missing values, so a gap stays a gap. */
export function linePath(points: Point[]): string {
  let path = "";
  let drawing = false;
  for (const [x, y] of points) {
    if (y === null) {
      drawing = false;
      continue;
    }
    path += `${drawing ? "L" : "M"}${round(x)},${round(y)}`;
    drawing = true;
  }
  return path;
}

/** Closed shapes between a low and a high line, one per run of hours where both are present. */
export function bandPath(xs: number[], lows: (number | null)[], highs: (number | null)[]): string {
  let path = "";
  let run: number[] = [];
  const flush = () => {
    if (run.length > 0) {
      const top = run.map((i, n) => `${n === 0 ? "M" : "L"}${round(xs[i]!)},${round(highs[i]!)}`);
      const bottom = [...run].reverse().map((i) => `L${round(xs[i]!)},${round(lows[i]!)}`);
      path += `${top.join("")}${bottom.join("")}Z`;
    }
    run = [];
  };
  xs.forEach((_, i) => {
    if (lows[i] === null || lows[i] === undefined || highs[i] === null || highs[i] === undefined) {
      flush();
    } else {
      run.push(i);
    }
  });
  flush();
  return path;
}

/**
 * Moves end-of-line labels apart so none overlap (design.md: labels that would overlap are moved
 * apart vertically). Keeps the order of `ys`, keeps each label at least `gap` from the next and
 * inside `min`..`max`. Returns the new positions in the input order.
 */
export function spreadLabels(ys: number[], gap: number, min: number, max: number): number[] {
  const order = ys.map((y, i) => ({ y, i })).sort((a, b) => a.y - b.y || a.i - b.i);
  const placed = order.map((o) => Math.min(Math.max(o.y, min), max));
  for (let k = 1; k < placed.length; k++) {
    placed[k] = Math.max(placed[k]!, placed[k - 1]! + gap);
  }
  // Pushed past the bottom: slide the stack back up, still keeping the gap.
  const overflow = placed.length ? placed[placed.length - 1]! - max : 0;
  if (overflow > 0) {
    for (let k = placed.length - 1; k >= 0; k--) {
      const limit = k === placed.length - 1 ? max : placed[k + 1]! - gap;
      placed[k] = Math.min(placed[k]!, limit);
    }
  }
  const result = new Array<number>(ys.length);
  order.forEach((o, k) => {
    result[o.i] = placed[k]!;
  });
  return result;
}

/** How many hours apart to put marks so each gets at least `minPixels`, in steps of `base` hours. */
export function markStep(pixelsPerHour: number, minPixels: number, base: number): number {
  if (!(pixelsPerHour > 0)) return base;
  return Math.max(1, Math.ceil(minPixels / (pixelsPerHour * base))) * base;
}

const COMPASS = [
  "north",
  "northeast",
  "east",
  "southeast",
  "south",
  "southwest",
  "west",
  "northwest",
];

/** Compass word for the direction the wind blows from, such as "southwest". */
export function compassWord(degrees: number): string {
  const index = Math.round((((degrees % 360) + 360) % 360) / 45) % 8;
  return COMPASS[index]!;
}

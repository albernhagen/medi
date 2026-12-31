// Domain for Overview, the area page's short first view (MEDI-707): the words of its warning lines and
// its danger summary. Pure functions only: no React, no fetch, no clock.
import {
  ASPECTS,
  dangerLabel,
  warningsShown,
  type ApiAvalancheForecast,
  type AvalancheProblem,
  type DangerRow,
} from "./avalanche-forecast";
import type { ApiAlert } from "./town-forecast";
import { formatTime } from "./time-text";

/** A warning in one line: its name, and how long it runs when the source says. */
export interface WarningLine {
  title: string;
  runs: string | null;
}

/** Environment Canada's alerts, a line each. */
export function weatherWarningLines(alerts: ApiAlert[], zone: string): WarningLine[] {
  return alerts.map(({ name, expiresAt }) => ({
    title: name.charAt(0).toUpperCase() + name.slice(1),
    runs: expiresAt
      ? `until ${formatTime(expiresAt, zone)}`
      : "Environment Canada gave no expiry time",
  }));
}

/**
 * The avalanche center's warnings, watches and bulletins in effect, a line each. The API sends no end
 * time of their own, so the line gives the forecast's; once that has passed it gives none.
 */
export function avalancheWarningLines(forecast: ApiAvalancheForecast, zone: string): WarningLine[] {
  const { expired, expiresAt } = forecast;
  const runs =
    expiresAt && !expired
      ? `with the forecast that runs until ${formatTime(expiresAt, zone)}`
      : null;
  return warningsShown(forecast).map(({ title }) => ({ title, runs }));
}

/**
 * The word beside a band's numbered chip: the center's own label without its number, so "3 -
 * Considerable" reads "Considerable". A band with no level has no chip and keeps its whole label.
 */
export function dangerWord(row: DangerRow): string {
  if (row.level === null) return row.label;
  const strip = (label: string) => label.replace(/^\s*[1-5]\s*[-–—:]?\s*/, "");
  return strip(row.label) || strip(dangerLabel(row.level));
}

/**
 * The slopes a problem is on, at any elevation, going clockwise: "northwest to east", "north and
 * northeast", "all aspects". Separate stretches are joined by commas. Null when it names none.
 */
export function aspectRange(locations: ReadonlySet<string>): string | null {
  const on = ASPECTS.map((aspect) => [...locations].some((at) => at.startsWith(`${aspect} `)));
  if (!on.includes(true)) return null;
  if (!on.includes(false)) return "all aspects";
  const count = ASPECTS.length;
  const stretches = ASPECTS.flatMap((first, start) => {
    if (!on[start] || on[(start + count - 1) % count]) return [];
    let length = 1;
    while (on[(start + length) % count]) length++;
    const last = ASPECTS[(start + length - 1) % count]!;
    return [length === 1 ? first : `${first} ${length === 2 ? "and" : "to"} ${last}`];
  });
  return stretches.join(", ");
}

/** A problem's quiet text: "Likely, size 1 to 2, northwest to east". Empty when it has none. */
export function problemFacts(problem: AvalancheProblem): string {
  const facts = [problem.likelihood, problem.size, aspectRange(problem.locations)]
    .filter((fact) => fact !== null)
    .map((fact) => fact.toLowerCase())
    .join(", ");
  return facts.charAt(0).toUpperCase() + facts.slice(1);
}

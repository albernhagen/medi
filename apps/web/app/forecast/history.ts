// Domain for the area page's "History" section (MEDI-701): which days each range covers, the API's GET
// /history answer (docs/features/area-history.md) and what the section shows from it. Pure functions only:
// no React, no fetch and no clock.
import type { Coordinates } from "../../lib/coordinates";
import type { RateLimited } from "../../lib/rate-limit";
import {
  bandRow,
  likelihoodSteps,
  likelihoodWords,
  type ApiDangerBand,
  type Band,
} from "./avalanche-forecast";

/** The address's parameter for the range shown. */
export const HISTORY_PARAM = "history";

/** The ranges, as the address names them, in the switch's order. The first is the one it opens on. */
export const HISTORY_RANGES = ["7", "30", "season"] as const;
export type HistoryRange = (typeof HISTORY_RANGES)[number];

export const RANGE_LABELS: Record<HistoryRange, string> = {
  "7": "7 days",
  "30": "30 days",
  season: "Season",
};

/** The most days the API gives in one answer: October 1 to June 7. */
export const HISTORY_MAX_DAYS = 250;

/** The range a parameter names; 7 days for anything else. */
export function historyRange(value: unknown): HistoryRange {
  return HISTORY_RANGES.find((range) => range === value) ?? HISTORY_RANGES[0];
}

export interface ApiHistoryProblem {
  name: string;
  /** The API's word, such as "veryLikely", or null when it isn't one of the scale. */
  likelihood: string | null;
  /** The center's words when it isn't one value of the scale: "Likely to very likely". */
  likelihoodText: string | null;
}

export interface ApiHistoryAvalanche {
  center: { name: string; url: string };
  /** Null when the forecast doesn't rate the day. */
  danger: Record<Band, ApiDangerBand> | null;
  /** Empty when the forecast lists none; null when Medi saved it without its problems. */
  problems: ApiHistoryProblem[] | null;
}

export interface ApiHistoryDay {
  /** "2026-12-28". */
  date: string;
  /** The last forecast issued for the day. Null means Medi saved none, never low danger. */
  avalanche: ApiHistoryAvalanche | null;
}

/** The days asked for: the first and the last, both included. */
export interface DaySpan {
  from: string;
  to: string;
}

// "daily_limit": the day's history reads for everyone are used up. "unavailable": any other failure.
export type HistoryResult =
  | { ok: true; days: ApiHistoryDay[] }
  | { ok: false; failure: "daily_limit" | "unavailable" }
  | RateLimited;

/** Port: where a point's stored days come from. lib/medi-api-client.ts is the adapter. */
export interface HistorySource {
  getHistory(coordinates: Coordinates, span: DaySpan): Promise<HistoryResult>;
}

function daysAfter(date: string, days: number): string {
  const at = new Date(`${date}T00:00:00Z`);
  at.setUTCDate(at.getUTCDate() + days);
  return at.toISOString().slice(0, 10);
}

/**
 * The days a range covers, up to `today` in the point's zone. The season starts on October 1 of the winter
 * `today` is in or, in summer, of the last one; it then ends on June 7, the most the API gives.
 */
export function historySpan(range: HistoryRange, today: string): DaySpan {
  if (range !== "season") return { from: daysAfter(today, 1 - Number(range)), to: today };
  const year = Number(today.slice(0, 4)) - (today.slice(5) < "10-01" ? 1 : 0);
  const from = `${year}-10-01`;
  const last = daysAfter(from, HISTORY_MAX_DAYS - 1);
  return { from, to: today < last ? today : last };
}

// --- What the section shows ---

/** A day of the danger strip. */
export interface DangerCell {
  /** 1 to 5, or null for a day with no saved forecast or no rating: an outline, never a colour. */
  level: number | null;
  /** "3 Considerable", the center's own words, "Early season, no rating" or "No forecast saved". */
  words: string;
  /** "Mon, Dec 28, Alpine: 3 Considerable". */
  name: string;
}

/** A day a problem was listed. */
export interface ProblemBar {
  /** The day's place in the range, from 0. */
  day: number;
  /** 0 (Unlikely) to 4 (Almost certain), or null when the center gave no likelihood. */
  likelihood: number | null;
  /** "Mon, Dec 28, Wind Slab: possible". */
  name: string;
}

/** A label on the days' axis. */
export interface DateTick {
  day: number;
  /** "Dec 28", "28" or "Dec". */
  text: string;
  /** "Mon", when every day has a label. */
  weekday: string | null;
  /** So near today that the label may not fit to its right. */
  late: boolean;
}

/** One day in the table for screen readers. */
export interface HistoryRow {
  date: string;
  /** Top band first; one for the whole day when nothing was saved. */
  danger: string[];
  problems: string;
}

export interface HistoryStrips {
  kind: "shown";
  range: HistoryRange;
  count: number;
  ticks: DateTick[];
  /** Alpine, treeline and below treeline, one cell a day. */
  danger: { band: string; cells: DangerCell[] }[];
  /** One row for each problem listed in the range, by the first day it was. */
  problems: { name: string; bars: ProblemBar[] }[];
  /** The likelihoods in the legend, lowest first. */
  likelihoods: { step: number | null; words: string }[];
  /** What an outlined cell means: a forecast that gave no rating looks the same. */
  emptyWords: string;
  /** Whole sentences about what is missing from the range. */
  notes: string[];
  /** The centers that issued the forecasts, newest first. */
  centers: { name: string; url: string }[];
  rows: HistoryRow[];
}

/** What the section shows for one range. */
export type HistoryShown =
  | HistoryStrips
  | { kind: "empty"; range: HistoryRange }
  | { kind: "rate_limited"; range: HistoryRange; retryAfterSeconds: number | null }
  | { kind: "daily_limit" | "failed"; range: HistoryRange };

const BANDS: readonly { band: Band; name: string }[] = [
  { band: "upper", name: "Alpine" },
  { band: "middle", name: "Treeline" },
  { band: "lower", name: "Below treeline" },
];

const NO_FORECAST = "No forecast saved";

const LIKELIHOODS = ["Unlikely", "Possible", "Likely", "Very likely", "Almost certain"];
/** The steps the legend always names. The two ends join them when the range has one. */
const USUAL_STEPS = [1, 2, 3];

const part = (options: Intl.DateTimeFormatOptions) => {
  const format = new Intl.DateTimeFormat("en-US", { ...options, timeZone: "UTC" });
  return (date: string) => format.format(new Date(`${date}T00:00:00Z`));
};
const weekday = part({ weekday: "short" });
const monthDay = part({ month: "short", day: "numeric" });
const month = part({ month: "short" });
const dayName = part({ weekday: "short", month: "short", day: "numeric" });

/** The axis labels: every day of 7, the Mondays of 30, and the 1st of each month of a season. */
function dateTicks(range: HistoryRange, dates: readonly string[]): DateTick[] {
  return dates.flatMap((date, day): DateTick[] => {
    const late = day / dates.length > 0.88;
    if (range === "7") {
      // The month only where it starts, so seven labels fit a phone.
      const text = day === 0 || date.endsWith("-01") ? monthDay(date) : String(+date.slice(8));
      return [{ day, text, weekday: weekday(date), late: false }];
    }
    if (range === "season") {
      return date.endsWith("-01") ? [{ day, text: month(date), weekday: null, late }] : [];
    }
    return weekday(date) === "Mon" ? [{ day, text: monthDay(date), weekday: null, late }] : [];
  });
}

function dangerCell({ date, avalanche }: ApiHistoryDay, { band, name }: (typeof BANDS)[number]) {
  const cell = (level: number | null, words: string): DangerCell => ({
    level,
    words,
    name: `${dayName(date)}, ${name}: ${level === null ? words.toLowerCase() : words}`,
  });
  if (!avalanche) return cell(null, NO_FORECAST);
  if (!avalanche.danger) return cell(null, "No rating");
  const { level, label } = bandRow(band, avalanche.danger[band], name);
  // The center's own words, such as "Spring", don't say by themselves that there is no rating.
  return cell(level, level !== null || /rating/i.test(label) ? label : `${label}, no rating`);
}

/** The likelihood in words, and its highest step on the scale. */
function likelihoodOf({ likelihood, likelihoodText }: ApiHistoryProblem) {
  const words = likelihood ? likelihoodWords(likelihood) : likelihoodText?.trim() || null;
  const step = words ? (likelihoodSteps(words)?.lastIndexOf(true) ?? null) : null;
  return { step, words: words?.toLowerCase() ?? "likelihood not given" };
}

interface Listed {
  name: string;
  step: number | null;
  words: string;
}

/** A day's problems, each once: one listed twice, such as two wind slabs, keeps its highest likelihood. */
function listedOn({ avalanche }: ApiHistoryDay): Listed[] {
  const byName = new Map<string, Listed>();
  for (const problem of avalanche?.problems ?? []) {
    const listed = { name: problem.name, ...likelihoodOf(problem) };
    const key = problem.name.toLowerCase();
    const before = byName.get(key);
    if (!before || (listed.step ?? -1) > (before.step ?? -1)) byName.set(key, listed);
  }
  return [...byName.values()];
}

function problemRows(days: readonly ApiHistoryDay[]): HistoryStrips["problems"] {
  const rows = new Map<string, HistoryStrips["problems"][number]>();
  days.forEach((day, at) => {
    for (const { name, step, words } of listedOn(day)) {
      const key = name.toLowerCase();
      const row = rows.get(key) ?? { name, bars: [] };
      rows.set(key, row);
      row.bars.push({
        day: at,
        likelihood: step,
        name: `${dayName(day.date)}, ${name}: ${words}`,
      });
    }
  });
  return [...rows.values()];
}

function likelihoodLegend(problems: HistoryStrips["problems"]): HistoryStrips["likelihoods"] {
  if (problems.length === 0) return [];
  const found = new Set(problems.flatMap(({ bars }) => bars.map((bar) => bar.likelihood)));
  const steps = LIKELIHOODS.flatMap((words, step) =>
    USUAL_STEPS.includes(step) || found.has(step) ? [{ step, words }] : [],
  );
  return found.has(null) ? [...steps, { step: null, words: "Likelihood not given" }] : steps;
}

/** What is missing from a range that has at least one saved forecast, in whole sentences. */
function notesOn(
  range: HistoryRange,
  days: readonly ApiHistoryDay[],
  problems: HistoryStrips["problems"],
): string[] {
  const notes: string[] = [];
  const first = days.find((day) => day.avalanche !== null);
  if (first && first !== days[0]) {
    const date = dayName(first.date);
    // Only a whole season says when saving began: a shorter range can start in a gap.
    notes.push(
      range === "season"
        ? `History starts on ${date}.`
        : `The first forecast saved in these days is from ${date}.`,
    );
  }
  const saved = days.filter((day) => day.avalanche !== null).length;
  const unread = days.filter((day) => day.avalanche?.problems === null).length;
  if (unread > 0) {
    notes.push(
      `Medi saved the danger but not the problems for ${unread === 1 ? "1 day" : `${unread} days`} here.`,
    );
  }
  if (problems.length === 0 && unread < saved) {
    notes.push(
      unread > 0
        ? "The other forecasts list no problems."
        : "No problems were listed on these days.",
    );
  }
  return notes;
}

/** Each center once, newest first, with the link its newest forecast gave. */
function centersOf(days: readonly ApiHistoryDay[]): HistoryStrips["centers"] {
  const centers = new Map<string, { name: string; url: string }>();
  for (const { avalanche } of days.toReversed()) {
    if (avalanche && !centers.has(avalanche.center.name)) {
      centers.set(avalanche.center.name, avalanche.center);
    }
  }
  return [...centers.values()];
}

function tableRow(day: ApiHistoryDay, danger: string[]): HistoryRow {
  const date = dayName(day.date);
  if (!day.avalanche) return { date, danger: [NO_FORECAST], problems: NO_FORECAST };
  const listed = listedOn(day).map(({ name, words }) => `${name} (${words})`);
  const problems =
    day.avalanche.problems === null ? "Not saved" : listed.join(", ") || "None listed";
  return { date, danger, problems };
}

/** Everything the section shows for a range, from the API's answer for its days. */
export function historyShown(range: HistoryRange, result: HistoryResult): HistoryShown {
  if (!result.ok) {
    switch (result.failure) {
      case "rate_limited":
        return { kind: "rate_limited", range, retryAfterSeconds: result.retryAfterSeconds };
      case "daily_limit":
        return { kind: "daily_limit", range };
      case "unavailable":
        return { kind: "failed", range };
    }
  }
  const { days } = result;
  if (days.every((day) => day.avalanche === null)) return { kind: "empty", range };
  const danger = BANDS.map((band) => ({
    band: band.name,
    cells: days.map((day) => dangerCell(day, band)),
  }));
  const problems = problemRows(days);
  const unrated = days.some(
    (day, at) => day.avalanche !== null && danger.some(({ cells }) => cells[at]!.level === null),
  );
  return {
    kind: "shown",
    range,
    count: days.length,
    ticks: dateTicks(
      range,
      days.map((day) => day.date),
    ),
    danger,
    problems,
    likelihoods: likelihoodLegend(problems),
    emptyWords: unrated ? `${NO_FORECAST}, or no rating` : NO_FORECAST,
    notes: notesOn(range, days, problems),
    centers: centersOf(days),
    rows: days.map((day, at) =>
      tableRow(
        day,
        danger.map(({ cells }) => cells[at]!.words),
      ),
    ),
  };
}

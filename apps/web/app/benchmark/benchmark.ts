// The benchmark page (MEDI-369), apart from Next.js and the network: the API's GET
// /forecast-scores/benchmark answer once checked, the port the API client implements, and what the
// page writes for each site. The route is described in docs/features/benchmark-scores.md.
import type { RateLimited } from "../../lib/rate-limit";
import { periodText } from "../forecast/forecast-accuracy";

export const BENCHMARK_PATH = "/benchmark";

/** The days-ahead values the API scores, in the table's column order. */
export const DAYS_AHEAD = [1, 2, 3] as const;

/** Open-Meteo's model ids, as the scores name them, and the names the forecast page uses. */
const MODEL_NAMES: Record<string, string> = {
  ncep_nbm_conus: "NBM",
  ecmwf_ifs: "ECMWF",
  ecmwf_aifs025_single: "AIFS",
  gfs_seamless: "GFS",
  ncep_aigfs025: "AIGFS",
  gem_seamless: "GEM",
  icon_seamless: "ICON",
  ncep_rrfs_conus: "RRFS",
};

export const BC_NETWORK = "BC snow station";
export type BenchmarkNetwork = "SNOTEL" | typeof BC_NETWORK;

export interface BenchmarkScore {
  model: string;
  daysAhead: number;
  days: number;
  measuredInches: number;
  forecastInches: number;
  /** Forecast water over measured water; null when the score is withheld. */
  ratio: number | null;
  correlation: number | null;
}

export interface BenchmarkStation {
  id: string;
  name: string;
  network: BenchmarkNetwork;
  elevation: number;
  distance: number;
  url: string;
}

export const SITE_STATUSES = ["ok", "no_scored_days", "no_station", "unavailable"] as const;
export type SiteStatus = (typeof SITE_STATUSES)[number];

export interface BenchmarkSite {
  id: string;
  name: string;
  status: SiteStatus;
  station: BenchmarkStation | null;
  from: string;
  to: string;
  scores: BenchmarkScore[];
  /** The licence line a British Columbia station's data must carry, or null. */
  attribution: string | null;
}

export interface BenchmarkScores {
  minDays: number;
  minMeasuredInches: number;
  sites: BenchmarkSite[];
}

export type BenchmarkResult =
  { ok: true; scores: BenchmarkScores } | { ok: false; failure: "unavailable" } | RateLimited;

/** Port: the API's benchmark scores route, which any signed-in user may call. */
export interface BenchmarkScoresSource {
  getBenchmarkScores(): Promise<BenchmarkResult>;
}

export function modelName(model: string): string {
  return MODEL_NAMES[model] ?? model;
}

/** One model's cell for one days-ahead value. */
export interface ScoreCell {
  /** "114%", or "Not enough data" when the score is withheld, or "No data" when there is none. */
  main: string;
  /** "54 days, correlation 0.81", or the days counted; empty with no score. */
  detail: string;
}

export interface ModelRow {
  id: string;
  name: string;
  cells: ScoreCell[];
}

/** What the page writes for one site. */
export type SiteView =
  | {
      kind: "table";
      id: string;
      name: string;
      station: string;
      period: string;
      url: string;
      attribution: string | null;
      rows: ModelRow[];
    }
  | { kind: "message"; id: string; name: string; text: string; alert: boolean };

function dayCount(days: number): string {
  return `${days} ${days === 1 ? "day" : "days"}`;
}

function cellOf(score: BenchmarkScore | undefined): ScoreCell {
  if (!score || score.days === 0) return { main: "No data", detail: "" };
  // Withheld: too few days, or too little measured water, to give a share.
  if (score.ratio === null) return { main: "Not enough data", detail: dayCount(score.days) };
  const parts = [dayCount(score.days)];
  if (score.correlation !== null) parts.push(`correlation ${score.correlation.toFixed(2)}`);
  return { main: `${Math.round(score.ratio * 100)}%`, detail: parts.join(", ") };
}

/** "Glacier Ridge, a BC snow station, 2.6 mi away" or "Red Mountain Pass SNOTEL, 0.5 mi away". */
function stationText(station: BenchmarkStation): string {
  const name =
    station.network === BC_NETWORK
      ? `${station.name}, a BC snow station`
      : `${station.name} SNOTEL`;
  return `${name}, ${station.distance.toFixed(1)} mi away`;
}

/** A site with no counted day says so; it never shows a table of zeros. */
export function siteView(site: BenchmarkSite): SiteView {
  const { id, name } = site;
  const counted = site.scores.some((s) => s.days > 0);
  if (site.status === "unavailable") {
    return {
      kind: "message",
      id,
      name,
      text: `${name}'s scores didn't load. Try again in a few minutes.`,
      alert: true,
    };
  }
  if (site.status === "no_station" || !site.station) {
    return {
      kind: "message",
      id,
      name,
      text: `No snow station is within 25 miles of ${name}, so it can't be scored.`,
      alert: false,
    };
  }
  if (site.status === "no_scored_days" || !counted) {
    return {
      kind: "message",
      id,
      name,
      text: `${name} has no scored days yet: no day in the last 60 has both a measurement at ${site.station.name} and a forecast.`,
      alert: false,
    };
  }
  const models: string[] = [];
  for (const s of site.scores) if (!models.includes(s.model)) models.push(s.model);
  return {
    kind: "table",
    id,
    name,
    station: stationText(site.station),
    period: periodText(site.from, site.to),
    url: site.station.url,
    attribution: site.attribution,
    rows: models.map((model) => ({
      id: model,
      name: modelName(model),
      cells: DAYS_AHEAD.map((ahead) =>
        cellOf(site.scores.find((s) => s.model === model && s.daysAhead === ahead)),
      ),
    })),
  };
}

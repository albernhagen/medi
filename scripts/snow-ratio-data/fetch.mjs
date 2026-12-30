#!/usr/bin/env node
// Fetches about 60 days of past forecasts at 12 mountain points for the snow ratio fit (MEDI-470,
// for MEDI-337): NBM snowfall, water and surface temperature, and GFS surface temperature plus
// temperature and wind at five pressure levels. The workflow `.github/workflows/snow-ratio-data.yml`
// runs it; nobody needs to run it by hand. Every call is counted with Open-Meteo's own weighting and
// the run stops before it passes MAX_WEIGHTED_CALLS. The file is written only after every call
// succeeded, so a failure leaves nothing behind.
//
//   node scripts/snow-ratio-data/fetch.mjs [--out <file>] [--end-date YYYY-MM-DD]
import { mkdir, rename, writeFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath, URL } from "node:url";
import { POINTS } from "./points.mjs";

/** Open-Meteo's archive of past forecasts: each hour comes from a recent run of the model. */
export const BASE_URL = "https://historical-forecast-api.open-meteo.com/v1/forecast";
/** The most weighted Open-Meteo calls one run may make. The free tier allows 10,000 a day. */
export const MAX_WEIGHTED_CALLS = 300;
export const DAYS = 60;
/** Days between today (UTC) and the last day fetched, so the archive has every hour of it. */
export const END_LAG_DAYS = 2;
export const DEFAULT_OUT = "apps/api/internal/weather/testdata/snowratiofit/snowratiofit.json";
export const PRESSURE_LEVELS_HPA = [850, 800, 750, 700, 650];
export const UNITS = {
  temperature: "fahrenheit",
  precipitation: "inch",
  windSpeed: "mph",
  windDirection: "degrees",
};
const REQUEST_TIMEOUT_MS = 60_000;

/** One request per point per entry: one model each keeps the weighted cost low. */
export const REQUESTS = [
  {
    key: "nbm",
    model: "ncep_nbm_conus",
    variables: ["snowfall", "precipitation", "temperature_2m"],
  },
  {
    key: "gfs",
    model: "gfs_global",
    variables: [
      "temperature_2m",
      ...PRESSURE_LEVELS_HPA.flatMap((level) => [
        `temperature_${level}hPa`,
        `wind_speed_${level}hPa`,
        `wind_direction_${level}hPa`,
      ]),
    ],
  },
];

/**
 * The weighted calls Open-Meteo charges for one request, the same formula as the API's budget
 * (`RequestCost` in apps/api/internal/providers/openmeteo/budget.go):
 * max(1, variables × models / 10) × max(1, days / 14).
 */
export function requestCost(variables, models, days) {
  return Math.max(1, (variables * models) / 10) * Math.max(1, days / 14);
}

/** The weighted cost of fetching every request at every point. */
export function plannedCost(points, requests, days) {
  return (
    points.length * requests.reduce((sum, r) => sum + requestCost(r.variables.length, 1, days), 0)
  );
}

/** Counts weighted calls and refuses one that would pass the limit, before it is made. */
export class CallBudget {
  constructor(limit) {
    this.limit = limit;
    this.used = 0;
  }

  spend(cost) {
    if (this.used + cost > this.limit + 1e-9) {
      throw new Error(
        `stopping: this call (${cost.toFixed(2)}) would pass the cap of ${this.limit} weighted calls (${this.used.toFixed(2)} used)`,
      );
    }
    this.used += cost;
  }
}

function isoDate(date) {
  return date.toISOString().slice(0, 10);
}

/** The first and last day fetched: `days` days ending `endDate`, or END_LAG_DAYS before `today`. */
export function dateRange(today, days = DAYS, endDate = undefined) {
  const latest = new Date(
    Date.UTC(today.getUTCFullYear(), today.getUTCMonth(), today.getUTCDate()),
  );
  latest.setUTCDate(latest.getUTCDate() - END_LAG_DAYS);
  let end = latest;
  if (endDate !== undefined) {
    if (!/^\d{4}-\d{2}-\d{2}$/.test(endDate) || Number.isNaN(Date.parse(`${endDate}T00:00:00Z`))) {
      throw new Error(`end date must be YYYY-MM-DD, got ${JSON.stringify(endDate)}`);
    }
    end = new Date(`${endDate}T00:00:00Z`);
    // The archive fills the hours it doesn't have yet with null, so a later day would look complete.
    if (end > latest) {
      throw new Error(`end date ${endDate} is too recent: the last full day is ${isoDate(latest)}`);
    }
  }
  const start = new Date(end);
  start.setUTCDate(start.getUTCDate() - (days - 1));
  return { startDate: isoDate(start), endDate: isoDate(end), days };
}

/** The Open-Meteo URL for one request at one point. */
export function requestUrl(point, request, range, baseUrl = BASE_URL) {
  const url = new URL(baseUrl);
  const params = {
    latitude: String(point.latitude),
    longitude: String(point.longitude),
    elevation: String(point.elevation),
    hourly: request.variables.join(","),
    models: request.model,
    start_date: range.startDate,
    end_date: range.endDate,
    timezone: "GMT",
    timeformat: "iso8601",
    temperature_unit: UNITS.temperature,
    precipitation_unit: UNITS.precipitation,
    wind_speed_unit: UNITS.windSpeed,
  };
  for (const [name, value] of Object.entries(params)) url.searchParams.set(name, value);
  return url.toString();
}

/**
 * The hourly columns of one answer, checked: every variable present, as long as the time column,
 * and not all empty. Open-Meteo names a column `snowfall` for one model, `snowfall_<model>` for more.
 */
export function extractColumns(body, request, expectedHours) {
  const hourly = body?.hourly;
  if (!hourly || !Array.isArray(hourly.time)) throw new Error("answer has no hourly time column");
  if (hourly.time.length !== expectedHours) {
    throw new Error(`answer has ${hourly.time.length} hours, want ${expectedHours}`);
  }
  const columns = {};
  for (const variable of request.variables) {
    const column = hourly[variable] ?? hourly[`${variable}_${request.model}`];
    if (!Array.isArray(column)) throw new Error(`answer has no ${variable} for ${request.model}`);
    if (column.length !== expectedHours) {
      throw new Error(`${variable} has ${column.length} hours, want ${expectedHours}`);
    }
    if (column.every((value) => value === null)) {
      throw new Error(`${variable} for ${request.model} is empty for the whole range`);
    }
    columns[variable] = column;
  }
  return { time: hourly.time, columns };
}

/**
 * Fetches every request at every point and returns the dataset. Throws on the first failure, and
 * before any call when the plan would pass the cap.
 */
export async function fetchDataset({
  points = POINTS,
  requests = REQUESTS,
  range,
  fetchFn,
  now = new Date(),
  limit = MAX_WEIGHTED_CALLS,
  baseUrl = BASE_URL,
  log = () => {},
}) {
  const planned = plannedCost(points, requests, range.days);
  if (planned > limit) {
    throw new Error(
      `the plan needs ${planned.toFixed(2)} weighted calls, over the cap of ${limit}`,
    );
  }
  const budget = new CallBudget(limit);
  const expectedHours = range.days * 24;
  let time;
  const out = [];
  for (const point of points) {
    const entry = {
      id: point.id,
      name: point.name,
      climate: point.climate,
      heldOut: point.heldOut,
      latitude: point.latitude,
      longitude: point.longitude,
      elevation: point.elevation,
    };
    for (const request of requests) {
      const cost = requestCost(request.variables.length, 1, range.days);
      budget.spend(cost);
      const label = `${point.id} ${request.key}`;
      let body;
      try {
        const response = await fetchFn(requestUrl(point, request, range, baseUrl), {
          headers: { "User-Agent": "medi-snow-ratio-data" },
          signal: globalThis.AbortSignal.timeout(REQUEST_TIMEOUT_MS),
        });
        if (!response.ok) {
          const text = (await response.text()).slice(0, 300);
          throw new Error(`HTTP ${response.status}: ${text}`);
        }
        body = await response.json();
      } catch (err) {
        throw new Error(`${label}: ${err instanceof Error ? err.message : String(err)}`, {
          cause: err,
        });
      }
      let extracted;
      try {
        extracted = extractColumns(body, request, expectedHours);
      } catch (err) {
        throw new Error(`${label}: ${err instanceof Error ? err.message : String(err)}`, {
          cause: err,
        });
      }
      if (time === undefined) time = extracted.time;
      else if (extracted.time.some((t, i) => t !== time[i])) {
        throw new Error(`${label}: hours differ from the first answer's`);
      }
      entry[request.key] = { model: request.model, ...extracted.columns };
      log(
        `${label}: ${expectedHours} hours (${budget.used.toFixed(2)} of ${limit} weighted calls)`,
      );
    }
    out.push(entry);
  }
  return {
    about:
      "Past forecasts for the snow ratio fit (MEDI-337), fetched by scripts/snow-ratio-data/fetch.mjs. Points with heldOut true stay out of the fit and only check it.",
    source: baseUrl,
    fetchedAt: now.toISOString(),
    startDate: range.startDate,
    endDate: range.endDate,
    timezone: "GMT",
    units: UNITS,
    weightedCalls: Number(budget.used.toFixed(2)),
    weightedCallCap: limit,
    heldOut: points.filter((p) => p.heldOut).map((p) => p.id),
    time,
    points: out,
  };
}

/** JSON with two-space indents and each array of plain values on one line, so the file stays small. */
export function formatJson(value, indent = "") {
  if (Array.isArray(value) && value.every((v) => v === null || typeof v !== "object")) {
    return JSON.stringify(value);
  }
  const inner = `${indent}  `;
  if (Array.isArray(value)) {
    if (value.length === 0) return "[]";
    return `[\n${value.map((v) => inner + formatJson(v, inner)).join(",\n")}\n${indent}]`;
  }
  if (value !== null && typeof value === "object") {
    const entries = Object.entries(value);
    if (entries.length === 0) return "{}";
    const lines = entries.map(([k, v]) => `${inner}${JSON.stringify(k)}: ${formatJson(v, inner)}`);
    return `{\n${lines.join(",\n")}\n${indent}}`;
  }
  return JSON.stringify(value);
}

export function parseArgs(argv) {
  const args = { out: DEFAULT_OUT, endDate: undefined };
  for (let i = 0; i < argv.length; i++) {
    const flag = argv[i];
    const value = argv[i + 1];
    if (
      (flag === "--out" || flag === "--end-date") &&
      (value === undefined || value.startsWith("--"))
    ) {
      throw new Error(`${flag} needs a value`);
    }
    if (flag === "--out") args.out = value;
    else if (flag === "--end-date") args.endDate = value === "" ? undefined : value;
    else throw new Error(`unknown argument ${flag}`);
    i++;
  }
  return args;
}

/** Fetches the dataset and writes it to `out` through a temporary file, only when every call worked. */
export async function main(argv, { fetchFn = globalThis.fetch, now = new Date(), log } = {}) {
  const args = parseArgs(argv);
  const range = dateRange(now, DAYS, args.endDate);
  const dataset = await fetchDataset({ range, fetchFn, now, log });
  const out = resolve(args.out);
  await mkdir(dirname(out), { recursive: true });
  const tmp = `${out}.tmp`;
  await writeFile(tmp, `${formatJson(dataset)}\n`);
  await rename(tmp, out);
  return { out, dataset };
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main(process.argv.slice(2), { log: (line) => process.stdout.write(`${line}\n`) }).then(
    ({ out, dataset }) => {
      process.stdout.write(
        `wrote ${out}: ${dataset.points.length} points, ${dataset.startDate} to ${dataset.endDate}, ${dataset.weightedCalls} weighted calls\n`,
      );
    },
    (err) => {
      process.stderr.write(
        `snow-ratio-data: ${err instanceof Error ? err.message : String(err)}\n`,
      );
      process.exitCode = 1;
    },
  );
}

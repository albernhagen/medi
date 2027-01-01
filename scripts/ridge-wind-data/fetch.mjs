#!/usr/bin/env node
// Compares each model's wind with what ridge weather stations measured (MEDI-905), so someone can
// decide whether Medi could show a wind per elevation. The workflow
// `.github/workflows/ridge-wind-data.yml` runs it; nobody needs to run it by hand. It writes only the
// stations, which levels each model sent, two measured call costs and error statistics: never a
// station's readings, whose owners' terms are unchecked. Any failed call fails the run, and the file
// is written only after every call worked.
//
//   node scripts/ridge-wind-data/fetch.mjs [--out <file>] [--end-date YYYY-MM-DD]
import { mkdir, readFile, rename, writeFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import {
  CallBudget,
  BASE_URL as HISTORICAL_URL,
  dateRange,
  parseArgs,
  requestCost,
  requestUrl,
} from "../snow-ratio-data/fetch.mjs";
import { SITES } from "./sites.mjs";

const LIVE_URL = "https://api.open-meteo.com/v1/forecast";
const NWS_URL = "https://api.weather.gov";
/** The most weighted Open-Meteo calls one run may make. The free tier allows 10,000 a day. */
export const MAX_WEIGHTED_CALLS = 150;
/** The most National Weather Service requests one run may make. They are free, but not endless. */
export const MAX_NWS_CALLS = 400;
export const DEFAULT_OUT = "docs/spikes/data/ridge-wind.json";
/**
 * The Weather Service keeps 7 days of readings, and the forecast archive is complete up to two days
 * ago (`dateRange`). That leaves five full days, the first of them OLDEST_FULL_DAY days ago.
 */
export const DAYS = 5;
const OLDEST_FULL_DAY = 6;
const COST_DAYS = 14;
const MAX_DISTANCE_MILES = 15;
const MIN_FEET_ABOVE_SITE = 500;
const WINDY_MPH = 25;
const LEVELS_HPA = [850, 800, 750, 700, 650, 600];
/** Medi's eight models, then ECMWF's coarser one: the 9 km `ecmwf_ifs` seems to lack winds at height. */
export const MODELS = [
  "ncep_nbm_conus",
  "ecmwf_ifs",
  "ecmwf_aifs025_single",
  "gfs_seamless",
  "ncep_aigfs025",
  "gem_seamless",
  "icon_seamless",
  "ncep_rrfs_conus",
  "ecmwf_ifs025",
];
const GFS = "gfs_seamless";
const LEVEL_VARIABLES = LEVELS_HPA.flatMap((level) => [
  `wind_speed_${level}hPa`,
  `geopotential_height_${level}hPa`,
]);
const VARIABLES = ["wind_speed_10m", ...LEVEL_VARIABLES];

const REQUEST_TIMEOUT_MS = 60_000;
const HOUR_MS = 3_600_000;
const DAY_MS = 24 * HOUR_MS;
/** The most readings the Weather Service sends in one answer. */
const READINGS_PER_PAGE = 500;
/** The Weather Service's quality marks for a reading it rejected (X) or a person marked bad (B). */
const BAD_READING = new Set(["X", "B"]);
const LINE_WIDTH = 100;

const MPH_PER = { "mp/h": 1, "km_h-1": 1 / 1.609344, "m_s-1": 3600 / 1609.344 };
const FEET_PER = { ft: 1, m: 1 / 0.3048 };

function convert(value, unit, table, kind) {
  const factor = table[String(unit).replace(/^wmoUnit:/, "")];
  if (factor === undefined) throw new Error(`unknown ${kind} unit ${JSON.stringify(unit)}`);
  return value * factor;
}
/** Units as Open-Meteo (`mp/h`) and the Weather Service (`wmoUnit:km_h-1`) write them. */
export const toMph = (value, unit) => convert(value, unit, MPH_PER, "wind speed");
export const toFeet = (value, unit) => convert(value, unit, FEET_PER, "height");

const round = (value, digits) => Number(value.toFixed(digits));

/** Miles between two points on the globe. */
export function distanceMiles(a, b) {
  const rad = (degrees) => (degrees * Math.PI) / 180;
  const h =
    Math.sin(rad(b.latitude - a.latitude) / 2) ** 2 +
    Math.cos(rad(a.latitude)) *
      Math.cos(rad(b.latitude)) *
      Math.sin(rad(b.longitude - a.longitude) / 2) ** 2;
  return 2 * 3958.8 * Math.asin(Math.sqrt(h));
}

/**
 * The wind at `height`, on a straight line between the nearest level below and above it. `levels` are
 * `{ height, speed }` in any order; one with a null is skipped. Null when no level is on one side: a
 * wind outside the levels would be a guess.
 */
export function windAtHeight(levels, height) {
  const known = levels
    .filter((level) => level.height !== null && level.speed !== null)
    .sort((a, b) => a.height - b.height);
  const below = known.findLast((level) => level.height <= height);
  const above = known.find((level) => level.height >= height);
  if (!below || !above) return null;
  if (above.height === below.height) return below.speed;
  const share = (height - below.height) / (above.height - below.height);
  return below.speed + share * (above.speed - below.speed);
}

/** The weighted Open-Meteo calls of a whole run, if every model turns out to have winds at height. */
export function plannedCost(sites, models, days) {
  return (
    sites.length * models.length * requestCost(VARIABLES.length, 1, days) +
    requestCost(LEVEL_VARIABLES.length, 1, COST_DAYS) +
    requestCost(LEVEL_VARIABLES.length, models.length, COST_DAYS)
  );
}

const isoDay = (ms) => new Date(ms).toISOString().slice(0, 10);
const isoSecond = (ms) => `${new Date(ms).toISOString().slice(0, 19)}Z`;
const startOfDay = (day) => Date.parse(`${day}T00:00:00Z`);

/** The days to fetch: the DAYS up to `endDate` that the stations still have and `covered` lacks. */
export function newDates(now, endDate, covered) {
  const range = dateRange(now, DAYS, endDate);
  const oldest = isoDay(now.getTime() - OLDEST_FULL_DAY * DAY_MS);
  if (range.endDate < oldest) {
    throw new Error(
      `end date ${range.endDate} is too old: the stations' first full day is ${oldest}`,
    );
  }
  return Array.from({ length: DAYS }, (_, i) =>
    isoDay(startOfDay(range.startDate) + i * DAY_MS),
  ).filter((day) => day >= oldest && !covered.includes(day));
}

/** Open-Meteo's answer that a model doesn't reach this place: not a failure. */
class NoDataError extends Error {}

/** One GET, as JSON. Throws on a timeout or any error status, naming what was asked. */
async function getJson(fetchFn, url, label) {
  try {
    const response = await fetchFn(url, {
      headers: { "User-Agent": "medi-ridge-wind-data" },
      signal: globalThis.AbortSignal.timeout(REQUEST_TIMEOUT_MS),
    });
    if (!response.ok) {
      const text = (await response.text()).slice(0, 300);
      if (response.status === 400 && /no data is available for this location/i.test(text)) {
        throw new NoDataError(text);
      }
      throw new Error(`HTTP ${response.status}: ${text}`);
    }
    return { body: await response.json(), headers: response.headers };
  } catch (err) {
    if (err instanceof NoDataError) throw err;
    throw new Error(`${label}: ${err instanceof Error ? err.message : String(err)}`, {
      cause: err,
    });
  }
}

/** The Weather Service's stations within MAX_DISTANCE_MILES and high enough above the site. */
async function ridgeStations(getNws, site) {
  const point = await getNws(`${NWS_URL}/points/${site.latitude},${site.longitude}`, site.id);
  const found = new Map();
  let url = point?.properties?.observationStations;
  if (!url) throw new Error(`${site.id}: answer has no station list`);
  while (url) {
    const page = await getNws(url, `${site.id} stations`);
    if (!Array.isArray(page?.features)) throw new Error(`${site.id}: answer has no stations`);
    const before = found.size;
    for (const { properties, geometry } of page.features) {
      found.set(properties.stationIdentifier, { properties, geometry });
    }
    // The last page can still name a next one, which then has nothing new.
    url = found.size > before ? page.pagination?.next : undefined;
  }
  const lowest = toFeet(site.elevation, "m") + MIN_FEET_ABOVE_SITE;
  return [...found]
    .filter(([, { properties }]) => typeof properties.elevation?.value === "number")
    .map(([id, { properties, geometry }]) => {
      const [longitude, latitude] = geometry.coordinates;
      return {
        id,
        name: properties.name ?? null,
        latitude,
        longitude,
        distanceMiles: distanceMiles(site, { latitude, longitude }),
        elevationFeet: toFeet(properties.elevation.value, properties.elevation.unitCode),
      };
    })
    .filter((s) => s.distanceMiles <= MAX_DISTANCE_MILES && s.elevationFeet >= lowest)
    .sort((a, b) => a.distanceMiles - b.distanceMiles);
}

/** A station's wind in mph by hour: the reading nearest to each hour, at most 30 minutes from it. */
async function stationWind(getNws, station, dates) {
  const label = `station ${station.id}`;
  const nearest = new Map();
  const start = startOfDay(dates[0]) - HOUR_MS / 2;
  let end = startOfDay(dates.at(-1)) + DAY_MS - HOUR_MS / 2;
  for (;;) {
    const query = `start=${isoSecond(start)}&end=${isoSecond(end)}&limit=${READINGS_PER_PAGE}`;
    const url = `${NWS_URL}/stations/${encodeURIComponent(station.id)}/observations?${query}`;
    const readings = (await getNws(url, label))?.features;
    if (!Array.isArray(readings)) throw new Error(`${label}: answer has no readings`);
    for (const { properties } of readings) {
      const { value, unitCode, qualityControl } = properties.windSpeed ?? {};
      if (typeof value !== "number" || BAD_READING.has(qualityControl)) continue;
      const time = Date.parse(properties.timestamp);
      const hour = Math.round(time / HOUR_MS) * HOUR_MS;
      const gap = Math.abs(time - hour);
      if (!dates.includes(isoDay(hour)) || nearest.get(hour)?.gap <= gap) continue;
      // To a tenth of a mph, so 25 mph sent as 40.23 km/h still counts as 25.
      nearest.set(hour, { gap, mph: round(toMph(value, unitCode), 1) });
    }
    if (readings.length < READINGS_PER_PAGE) break;
    // A full answer holds the newest readings of the window: ask again for what came before them.
    const newest = Date.parse(readings[0].properties.timestamp);
    const oldest = Date.parse(readings.at(-1).properties.timestamp);
    if (!(oldest < newest && oldest < end)) {
      throw new Error(`${label}: readings are not newest first`);
    }
    end = oldest;
  }
  return new Map([...nearest].map(([hour, { mph }]) => [hour, mph]));
}

/** One model's columns in mph and feet, null for a column with no value at all. */
function readForecast(body, model, firstHour, hours) {
  const time = body?.hourly?.time;
  if (!Array.isArray(time) || time.length !== hours || Date.parse(`${time[0]}Z`) !== firstHour) {
    throw new Error(`answer does not have the ${hours} hours asked for`);
  }
  const column = (variable, toUnit) => {
    // Open-Meteo names a column `wind_speed_10m` for one model, `wind_speed_10m_<model>` for more.
    const name = variable in body.hourly ? variable : `${variable}_${model}`;
    const values = body.hourly[name] ?? [];
    if (values.every((value) => value === null)) return null;
    if (values.length !== hours) throw new Error(`${variable} does not have ${hours} hours`);
    const unit = body.hourly_units?.[name];
    return values.map((value) => (value === null ? null : toUnit(value, unit)));
  };
  return {
    tenMeter: column("wind_speed_10m", toMph),
    levels: LEVELS_HPA.map((hPa) => ({
      hPa,
      speed: column(`wind_speed_${hPa}hPa`, toMph),
      height: column(`geopotential_height_${hPa}hPa`, toFeet),
    })),
  };
}

/** Which values one model sent. A model with no wind at all is missing. */
function modelEntry(model, forecast) {
  const levels = forecast?.levels ?? [];
  const windLevelsHpa = levels.filter((level) => level.speed).map((level) => level.hPa);
  const heightLevelsHpa = levels.filter((level) => level.height).map((level) => level.hPa);
  const tenMeterWind = Boolean(forecast?.tenMeter);
  return {
    model,
    missing: !tenMeterWind && windLevelsHpa.length === 0,
    tenMeterWind,
    windLevelsHpa,
    heightLevelsHpa,
  };
}

/** Errors are forecast minus station, so a positive average error is a forecast that blew too hard. */
export function errorStatistics(pairs) {
  const summary = (chosen) => {
    const average = (error) =>
      chosen.length === 0
        ? null
        : round(chosen.reduce((sum, pair) => sum + error(pair), 0) / chosen.length, 2);
    return {
      hours: chosen.length,
      averageError: average((pair) => pair.forecast - pair.station),
      averageAbsoluteError: average((pair) => Math.abs(pair.forecast - pair.station)),
    };
  };
  return {
    allHours: summary(pairs),
    windyHours: summary(pairs.filter((pair) => pair.station >= WINDY_MPH)),
  };
}

/** One station against one model: the 10 m wind, and the wind at the station's height. */
function compare(wind, station, forecast, firstHour) {
  const at = (column, hour) => column?.[(hour - firstHour) / HOUR_MS] ?? null;
  const statistics = (forecastAt) =>
    errorStatistics(
      [...wind]
        .map(([hour, mph]) => ({ forecast: forecastAt(hour), station: mph }))
        .filter((pair) => pair.forecast !== null),
    );
  return {
    tenMeterWind: statistics((hour) => at(forecast.tenMeter, hour)),
    windAtStationHeight: statistics((hour) =>
      windAtHeight(
        forecast.levels.map((l) => ({ height: at(l.height, hour), speed: at(l.speed, hour) })),
        station.elevationFeet,
      ),
    ),
  };
}

/** Two summaries of different hours as one: averages weighted by the hours behind them. */
function addSummaries(a, b) {
  const hours = a.hours + b.hours;
  const average = (name) =>
    hours === 0 ? null : round((a[name] * a.hours + b[name] * b.hours) / hours, 2);
  return {
    hours,
    averageError: average("averageError"),
    averageAbsoluteError: average("averageAbsoluteError"),
  };
}

/** Every run's statistics as one list, with one row per site, station and model. */
export function combineStatistics(runs) {
  const combined = new Map();
  for (const row of runs.flatMap((run) => run.statistics)) {
    const key = JSON.stringify([row.site, row.station, row.model]);
    const sum = combined.get(key);
    const add = (wind) => ({
      allHours: addSummaries(sum[wind].allHours, row[wind].allHours),
      windyHours: addSummaries(sum[wind].windyHours, row[wind].windyHours),
    });
    combined.set(
      key,
      sum
        ? {
            ...row,
            tenMeterWind: add("tenMeterWind"),
            windAtStationHeight: add("windAtStationHeight"),
          }
        : row,
    );
  }
  return [...combined.values()];
}

/**
 * Fetches `dates` for every site and returns one run's results. Throws on the first failure, and
 * before any call when the plan would pass the cap.
 */
export async function fetchRun({
  dates,
  fetchFn,
  now,
  sites = SITES,
  models = MODELS,
  limit = MAX_WEIGHTED_CALLS,
  nwsLimit = MAX_NWS_CALLS,
  log = () => {},
}) {
  const range = { startDate: dates[0], endDate: dates.at(-1) };
  const firstHour = startOfDay(range.startDate);
  const days = (startOfDay(range.endDate) - firstHour) / DAY_MS + 1;
  const planned = plannedCost(sites, models, days);
  if (planned > limit) {
    throw new Error(
      `the plan needs ${planned.toFixed(2)} weighted calls, over the cap of ${limit}`,
    );
  }

  const budget = new CallBudget(limit);
  const getOpenMeteo = async (url, expected, label) => {
    budget.spend(expected);
    const { body, headers } = await getJson(fetchFn, url, label);
    const measured = Number.parseFloat(headers.get("X-RateLimit-Cost"));
    // Open-Meteo's own count wins when it is higher, so the cap holds even if the formula is wrong.
    if (measured > expected) budget.used += measured - expected;
    return { body, measured };
  };
  let nwsCalls = 0;
  const getNws = async (url, label) => {
    if (!url.startsWith(`${NWS_URL}/`)) throw new Error(`${label}: refusing to call ${url}`);
    if (nwsCalls >= nwsLimit) {
      throw new Error(`stopping: this run already made ${nwsLimit} Weather Service requests`);
    }
    nwsCalls++;
    return (await getJson(fetchFn, url, label)).body;
  };
  const getForecast = async (site, model) => {
    const label = `${site.id} ${model}`;
    const url = requestUrl(site, { model, variables: VARIABLES }, range, HISTORICAL_URL);
    try {
      const { body } = await getOpenMeteo(url, requestCost(VARIABLES.length, 1, days), label);
      return readForecast(body, model, firstHour, days * 24);
    } catch (err) {
      if (err instanceof NoDataError) return null;
      throw err;
    }
  };

  const siteResults = [];
  const statistics = [];
  for (const site of sites) {
    const stations = [];
    const stationsWithoutWind = [];
    for (const station of site.stations ? await ridgeStations(getNws, site) : []) {
      const wind = await stationWind(getNws, station, dates);
      if (wind.size > 0) stations.push({ station, wind });
      else stationsWithoutWind.push(station.id);
    }
    log(`${site.id}: ${stations.length} ridge stations with wind`);

    const entries = [];
    for (const model of models) {
      const forecast = await getForecast(site, model);
      const entry = modelEntry(model, forecast);
      entries.push(entry);
      log(
        `${site.id} ${model}: ${entry.missing ? "no data" : `winds at ${entry.windLevelsHpa.length} levels`}`,
      );
      if (entry.missing) continue;
      for (const { station, wind } of stations) {
        const errors = compare(wind, station, forecast, firstHour);
        statistics.push({ site: site.id, station: station.id, model, ...errors });
      }
    }
    siteResults.push({
      id: site.id,
      name: site.name,
      elevationFeet: round(toFeet(site.elevation, "m"), 0),
      stationsMissing: stations.length === 0,
      stations: stations.map(({ station }) => ({
        ...station,
        distanceMiles: round(station.distanceMiles, 1),
        elevationFeet: round(station.elevationFeet, 0),
      })),
      stationsWithoutWind,
      models: entries,
    });
  }

  const costRange = {
    startDate: isoDay(now.getTime()),
    endDate: isoDay(now.getTime() + (COST_DAYS - 1) * DAY_MS),
  };
  const measureCost = async (costModels, label) => {
    const request = { model: costModels.join(","), variables: LEVEL_VARIABLES };
    const expected = requestCost(LEVEL_VARIABLES.length, costModels.length, COST_DAYS);
    const result = { models: costModels, variables: LEVEL_VARIABLES.length, days: COST_DAYS };
    if (costModels.length === 0) return { ...result, expected: null, measured: null };
    const url = requestUrl(sites[0], request, costRange, LIVE_URL);
    const { measured } = await getOpenMeteo(url, expected, label);
    if (Number.isNaN(measured)) throw new Error(`${label}: answer has no X-RateLimit-Cost`);
    return { ...result, expected: round(expected, 2), measured };
  };
  const hasWindAtHeight = (entry) =>
    entry.windLevelsHpa.some((level) => entry.heightLevelsHpa.includes(level));
  const sentWindAtHeight = new Set(
    siteResults.flatMap((site) => site.models.filter(hasWindAtHeight).map((entry) => entry.model)),
  );
  const costs = {
    gfsOnly: await measureCost([GFS], "cost of GFS only"),
    everyModelWithWindAtHeight: await measureCost(
      models.filter((model) => sentWindAtHeight.has(model)),
      "cost of every model with winds at height",
    ),
  };

  return {
    fetchedAt: now.toISOString(),
    dates,
    weightedCalls: round(budget.used, 2),
    weightedCallCap: limit,
    costs,
    sites: siteResults,
    statistics,
  };
}

/**
 * JSON the way Prettier writes it, so `pnpm lint` passes without Prettier on the runner. A list of
 * plain values goes on one line when it fits, and so does an object that is a property's value.
 * `width` is the room left on the line. Prettier packs a long list of numbers; this file has none.
 */
export function formatJson(value, indent = "", width = LINE_WIDTH, inList = false) {
  if (value === null || typeof value !== "object") return JSON.stringify(value);
  const isList = Array.isArray(value);
  const values = Object.values(value);
  const names = isList ? values.map(() => "") : Object.keys(value).map((k) => `"${k}": `);
  const [open, close] = isList ? "[]" : "{}";
  if (values.length === 0) return open + close;
  if ((isList || !inList) && values.every((v) => v === null || typeof v !== "object")) {
    const line = values.map((v, i) => names[i] + JSON.stringify(v)).join(", ");
    const text = isList ? `[${line}]` : `{ ${line} }`;
    if (text.length <= width) return text;
  }
  const inner = `${indent}  `;
  const lines = values.map((v, i) => {
    const comma = i < values.length - 1 ? 1 : 0;
    const room = LINE_WIDTH - inner.length - names[i].length - comma;
    return inner + names[i] + formatJson(v, inner, room, isList);
  });
  return `${open}\n${lines.join(",\n")}\n${indent}${close}`;
}

/** The runs already in the results file, or none when there is no file yet. */
async function readRuns(path) {
  let text;
  try {
    text = await readFile(path, "utf8");
  } catch (err) {
    if (err.code === "ENOENT") return [];
    throw err;
  }
  const { runs } = JSON.parse(text);
  if (!Array.isArray(runs)) throw new Error(`${path} has no list of runs`);
  return runs;
}

/**
 * Adds the days the file doesn't have yet, through a temporary file and only when every call worked.
 * `dates` is empty when there was nothing to add: then no call is made and nothing is written.
 */
export async function main(argv, { fetchFn = globalThis.fetch, now = new Date(), log } = {}) {
  const args = parseArgs(["--out", DEFAULT_OUT, ...argv]);
  const out = resolve(args.out);
  const earlier = await readRuns(out);
  const covered = earlier.flatMap((run) => run.dates);
  const dates = newDates(now, args.endDate, covered);
  if (dates.length === 0) return { out, dates };
  const runs = [...earlier, await fetchRun({ dates, fetchFn, now, log })];
  const results = {
    about:
      "Each model's wind against ridge weather stations (MEDI-905), written by scripts/ridge-wind-data/fetch.mjs. Errors are forecast minus station, in mph. What each field means: docs/runbooks/ridge-wind-data.md.",
    sources: [HISTORICAL_URL, LIVE_URL, NWS_URL],
    windyMph: WINDY_MPH,
    dates: [...covered, ...dates].sort(),
    statistics: combineStatistics(runs),
    runs,
  };
  await mkdir(dirname(out), { recursive: true });
  const tmp = `${out}.tmp`;
  await writeFile(tmp, `${formatJson(results)}\n`);
  await rename(tmp, out);
  return { out, dates };
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main(process.argv.slice(2), { log: (line) => process.stdout.write(`${line}\n`) }).then(
    ({ out, dates }) => {
      process.stdout.write(
        dates.length === 0
          ? `nothing to add: ${out} already has these days\n`
          : `added ${dates.join(", ")} to ${out}\n`,
      );
    },
    (err) => {
      process.stderr.write(
        `ridge-wind-data: ${err instanceof Error ? err.message : String(err)}\n`,
      );
      process.exitCode = 1;
    },
  );
}

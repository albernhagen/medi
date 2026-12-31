// The browser tests' weather: GET /weather/forecast and /weather/probabilities answers, built from the
// Open-Meteo answer the Go API's own tests use (recorded for Grand Mesa, Colorado, 384 hours). Its
// first day becomes today at the point. The chances, sky, sunrise and sunset are made up from the
// same hours, so every chart lines up. The words and shapes are the API's; the numbers prove nothing.
import { readFileSync } from "node:fs";
import { URL } from "node:url";

const RECORDED = new URL(
  "../../api/internal/weather/testdata/openmeteo_forecast_response.json",
  import.meta.url,
);
const recorded = JSON.parse(readFileSync(RECORDED, "utf8")).hourly;

/** The API's models (apps/api/internal/weather/models.go) with Open-Meteo's suffix for each. */
const MODELS = [
  { suffix: "ncep_nbm_conus", id: "NcepNbmConus", name: "NBM", kind: "blend", usOnly: true },
  { suffix: "ecmwf_ifs", id: "EcmwIfs", name: "ECMWF", kind: "conventional" },
  { suffix: "ecmwf_aifs025_single", id: "EcmwfAifs025Single", name: "AIFS", kind: "ai" },
  { suffix: "gfs_seamless", id: "GfsSeamless", name: "GFS", kind: "conventional" },
  { suffix: "ncep_aigfs025", id: "NcepAigfs025", name: "AIGFS", kind: "ai", inConsensus: false },
  { suffix: "gem_seamless", id: "GemSeamless", name: "GEM", kind: "conventional" },
  { suffix: "icon_seamless", id: "IconSeamless", name: "ICON", kind: "conventional" },
  {
    suffix: "ncep_rrfs_conus",
    id: "NcepRrfsConus",
    name: "RRFS",
    kind: "conventional",
    usOnly: true,
  },
];

const HOURS_A_DAY = 24;
const DAY_MS = 86_400_000;

/** The calendar day it is in `zone` at `now`, such as "2026-12-31". */
export function todayIn(zone, now) {
  // en-CA writes dates as YYYY-MM-DD.
  return new Intl.DateTimeFormat("en-CA", { timeZone: zone }).format(now);
}

/** The day `count` days after `date`. */
export function addDays(date, count) {
  return new Date(Date.parse(`${date}T00:00:00Z`) + count * DAY_MS).toISOString().slice(0, 10);
}

/** The zone's offset at noon UTC on `date`, such as "-07:00". */
function offsetOn(date, zone) {
  const parts = new Intl.DateTimeFormat("en-US", { timeZone: zone, timeZoneName: "longOffset" });
  const name = parts
    .formatToParts(new Date(`${date}T12:00:00Z`))
    .find((part) => part.type === "timeZoneName").value;
  return name.replace("GMT", "") || "+00:00";
}

const present = (values) => values.filter((value) => value !== null);
const sum = (values) => values.reduce((total, value) => total + value, 0);
const orNull = (values, of) => (values.length > 0 ? of(values) : null);

/**
 * About the API's split of an hour's water. The API splits by temperature (ADR-0330); here snow water is
 * the recorded snowfall over 7, at most the hour's water, so it matches the snowfall shown.
 */
function hourlyModel({ id, suffix }) {
  const series = (name) => recorded[`${name}_${suffix}`];
  const precipitation = series("precipitation");
  const snowfall = series("snowfall");
  const snowWater = precipitation.map((water, i) =>
    water === null || snowfall[i] === null ? null : Math.min(water, snowfall[i] / 7),
  );
  const freezingLevel = series("freezing_level_height");
  return {
    model: id,
    temperature: series("temperature_2m"),
    precipitation,
    snowWater,
    rainWater: precipitation.map((water, i) =>
      water === null || snowWater[i] === null ? null : water - snowWater[i],
    ),
    snowfall,
    windSpeed: series("wind_speed_10m"),
    windGust: series("wind_gusts_10m"),
    windDirection: series("wind_direction_10m"),
    snowDepth: series("snow_depth"),
    cloudCover: series("cloud_cover"),
    ...(present(freezingLevel).length > 0 ? { freezingLevel } : {}),
  };
}

/** A model's values for each day; partial when its run ends inside the day. */
function dailyModel(hourly, dates) {
  const days = (series, of) =>
    dates.map((_, d) => of(present(series.slice(d * HOURS_A_DAY, (d + 1) * HOURS_A_DAY))));
  return {
    model: hourly.model,
    partial: days(hourly.snowfall, (day) => day.length > 0 && day.length < HOURS_A_DAY),
    snowfall: days(hourly.snowfall, (day) => orNull(day, sum)),
    high: days(hourly.temperature, (day) => orNull(day, (t) => Math.max(...t))),
    low: days(hourly.temperature, (day) => orNull(day, (t) => Math.min(...t))),
    maxWindGust: days(hourly.windGust, (day) => orNull(day, (g) => Math.max(...g))),
  };
}

/** Made-up sky and feels-like values, which the recording has none of: cloudier while it snows. */
function conditionsFrom({ snowfall, temperature, windSpeed }) {
  const each = (of) =>
    snowfall.map((snow, i) => {
      const hour = i % HOURS_A_DAY;
      return of({ snowing: snow > 0, heavy: snow >= 0.1, day: hour >= 6 && hour < 18 }, i);
    });
  return {
    weatherCode: each((h) => (h.heavy ? 75 : h.snowing ? 71 : h.day ? 2 : 3)),
    apparentTemperature: each((_, i) =>
      temperature[i] === null ? null : temperature[i] - 0.7 * (windSpeed[i] ?? 0),
    ),
    relativeHumidity: each((h) => (h.snowing ? 95 : 60)),
    precipitationProbability: each((h) => (h.snowing ? 80 : 10)),
    cloudCoverLow: each((h) => (h.snowing ? 90 : h.day ? 20 : 50)),
    cloudCoverMid: each((h) => (h.snowing ? 80 : 30)),
    cloudCoverHigh: each((h) => (h.snowing ? 60 : 40)),
    visibility: each((h) => (h.heavy ? 2000 : h.snowing ? 8000 : 52800)),
  };
}

/**
 * A model's hours at another elevation, `kft` thousand feet above the place's own: the API's 3.57°F per
 * 1,000 ft, and made-up snow, a tenth more per 1,000 ft, so a higher one never has less.
 */
function atElevation(hourly, kft) {
  const each = (series, of) => series.map((value) => (value === null ? null : of(value)));
  return {
    ...hourly,
    temperature: each(hourly.temperature, (t) => t - 3.57 * kft),
    snowfall: each(hourly.snowfall, (snow) => Math.max(0, snow * (1 + kft / 10))),
  };
}

/**
 * GET /weather/forecast for a point, starting today. The US-only models leave a Canadian point out.
 * `elevationFeet` asks for another elevation of the place, as in the API.
 */
export function forecastAnswer(point, now, elevationFeet = point.elevation) {
  const models = MODELS.filter((model) => !model.usOnly || point.countryCode === "us");
  const kft = (elevationFeet - point.elevation) / 1000;
  const hourly = models.map((model) => atElevation(hourlyModel(model), kft));
  const today = todayIn(point.timeZone, now);
  const dates = Array.from({ length: recorded.time.length / HOURS_A_DAY }, (_, d) =>
    addDays(today, d),
  );
  const at = (date, time) => `${date}T${time}:00${offsetOn(date, point.timeZone)}`;
  const derived = {
    derived: true,
    derivedFromElevation: point.elevation,
    notes: [
      `Worked out from the forecast at ${point.elevation.toLocaleString("en-US")} ft. Temperature and the rain or snow line follow the height. Water and wind are the same at every elevation, because the models can't tell them apart.`,
    ],
  };
  return {
    point: { ...point, elevation: elevationFeet },
    ...(kft === 0 ? {} : derived),
    models: models.map(({ id, name, kind, inConsensus = true }) => ({
      id,
      name,
      kind,
      inConsensus,
      primary: false,
    })),
    hourly: {
      times: recorded.time.map((time, i) =>
        at(dates[Math.floor(i / HOURS_A_DAY)], time.slice(11, 16)),
      ),
      models: hourly,
    },
    daily: {
      dates,
      models: hourly.map((model) => dailyModel(model, dates)),
      sunrise: dates.map((date) => at(date, "07:20")),
      sunset: dates.map((date) => at(date, "16:55")),
    },
    conditions: conditionsFrom(hourly[0]),
    fetchedAt: new Date(now.getTime() - 60 * 60 * 1000).toISOString(),
    source: {
      name: "Open-Meteo",
      url: "https://open-meteo.com/",
      licence: "CC BY 4.0",
      licenceUrl: "https://creativecommons.org/licenses/by/4.0/",
    },
  };
}

/** The value a share of the way through sorted values. */
function quantile(sorted, share) {
  const at = share * (sorted.length - 1);
  const below = sorted[Math.floor(at)];
  return below + (sorted[Math.ceil(at)] - below) * (at - Math.floor(at));
}

/** The API's snowfall thresholds for a day's chances, in inches. */
const AT_LEAST = [1, 6, 12];

/** The ensembles the API asks, with how many forecasts each one makes. */
const ENSEMBLES = [
  { id: "GfsEnsemble", name: "GFS ensemble", kind: "conventional", members: 31 },
  { id: "EcmwfEnsemble", name: "ECMWF ensemble", kind: "conventional", members: 51 },
];
const COMBINED = { id: "All", name: "All models", members: 82 };

/** GET /weather/probabilities on a forecast's own hours, spread the way its models are. */
export function probabilitiesAnswer({ hourly, daily }) {
  /** One spread across the models for each hour; null where fewer than two have a value. */
  const spreads = (seriesOfEach) =>
    hourly.times.map((_, i) => {
      const values = present(seriesOfEach.map((series) => series[i])).sort((a, b) => a - b);
      if (values.length < 2) return null;
      const [p10, p25, p50, p75, p90] = [0.1, 0.25, 0.5, 0.75, 0.9].map((s) => quantile(values, s));
      return { p10, p25, p50, p75, p90 };
    });
  const runningTotal = (series) => {
    let total = 0;
    return series.map((value) => (value === null ? null : (total += value)));
  };
  const snowTotal = spreads(hourly.models.map((model) => runningTotal(model.snowfall)));
  const precipitationTotal = spreads(
    hourly.models.map((model) => runningTotal(model.precipitation)),
  );
  const gust = spreads(hourly.models.map((model) => model.windGust));
  const temperature = spreads(hourly.models.map((model) => model.temperature));
  const days = daily.dates.map((date, d) => {
    const snowfall = present(daily.models.map((m) => (m.partial[d] ? null : m.snowfall[d])));
    return { date, snowfall: snowfall.sort((a, b) => a - b) };
  });
  const answer = ({ members, ...ensemble }) => {
    const counted = (list) => list.map((spread) => spread && { ...spread, members });
    return {
      ...ensemble,
      members,
      hourly: {
        snowTotal: counted(snowTotal),
        precipitationTotal: counted(precipitationTotal),
        gust: counted(gust),
        temperature: counted(temperature),
      },
      daily: days.map(({ date, snowfall }) => {
        const covered = snowfall.length > 1;
        const share = (inches) =>
          (100 * snowfall.filter((snow) => snow >= inches).length) / snowfall.length;
        const [p10, p50, p90] = [0.1, 0.5, 0.9].map((s) =>
          covered ? quantile(snowfall, s) : null,
        );
        return {
          date,
          snow: AT_LEAST.map((atLeast) => ({
            atLeast,
            chance: covered ? share(atLeast) : null,
            members: covered ? members : 0,
          })),
          snowfall: { p10, p50, p90, members: covered ? members : 0 },
        };
      }),
    };
  };
  return {
    hourly: { times: hourly.times },
    daily: { dates: daily.dates },
    models: ENSEMBLES.map(answer),
    combined: answer(COMBINED),
  };
}

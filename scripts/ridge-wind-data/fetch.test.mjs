// The ridge wind fetch (MEDI-905). Every test passes a fake fetch: no network.
import { existsSync, mkdtempSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { URL } from "node:url";
import * as prettier from "prettier";
import { describe, expect, test } from "vitest";
import {
  DAYS,
  DEFAULT_OUT,
  MAX_WEIGHTED_CALLS,
  MODELS,
  combineStatistics,
  distanceMiles,
  errorStatistics,
  fetchRun,
  formatJson,
  main,
  newDates,
  plannedCost,
  toFeet,
  toMph,
  windAtHeight,
} from "./fetch.mjs";
import { SITES } from "./sites.mjs";

const NOW = new Date("2026-12-30T15:00:00Z");
const DATES = ["2026-12-24", "2026-12-25", "2026-12-26", "2026-12-27", "2026-12-28"];
const [RED_MOUNTAIN, ALTA, , ROGERS] = SITES;
const HOUR = 3_600_000;
const KMH = 1.609344;

/** The fake models' winds: 10 mph at 10 m, 20 mph at 3000 m rising by 10 mph per 1000 m. */
const LEVEL_METERS = { 850: 1500, 800: 2000, 750: 2500, 700: 3000, 650: 3600, 600: 4200 };
const levelMph = (meters) => 20 + (meters - 3000) / 100;

/** A station due north of a site. One degree of latitude is about 69 miles. */
function stationNorthOf(site, id, { miles, meters }) {
  return {
    geometry: { coordinates: [site.longitude, site.latitude + miles / 69.09] },
    properties: {
      stationIdentifier: id,
      name: `${id} ridge`,
      elevation: { unitCode: "wmoUnit:m", value: meters },
    },
  };
}

const reading = (ms, mph, extra = {}) => ({
  properties: {
    timestamp: new Date(ms).toISOString(),
    windSpeed: { unitCode: "wmoUnit:km_h-1", value: mph * KMH, qualityControl: "V", ...extra },
  },
});

/** One reading an hour, 7 minutes before it, newest first: `mph` at even hours, 30 at odd ones. */
function hourlyReadings(url, mph) {
  const { searchParams } = new URL(url);
  const end = Date.parse(searchParams.get("end"));
  const out = [];
  for (let t = Date.parse(searchParams.get("start")) + HOUR / 2 - 7 * 60_000; t <= end; t += HOUR) {
    out.unshift(reading(t, out.length % 2 === 0 ? mph : 30));
  }
  return out;
}

const ok = (body, cost) => ({
  ok: true,
  status: 200,
  headers: new globalThis.Headers(cost === undefined ? {} : { "X-RateLimit-Cost": String(cost) }),
  json: async () => body,
  text: async () => JSON.stringify(body),
});
const failed = (status, text) => ({
  ok: false,
  status,
  headers: new globalThis.Headers(),
  text: async () => text,
});
const NO_DATA = failed(400, '{"error":true,"reason":"No data is available for this location"}');

/** Open-Meteo's answer for the address's days. `empty(model, variable)` picks the all-null columns. */
function forecastFor(url, { empty = () => false, hours } = {}) {
  const { searchParams } = new URL(url);
  const start = Date.parse(`${searchParams.get("start_date")}T00:00:00Z`);
  const end = Date.parse(`${searchParams.get("end_date")}T00:00:00Z`);
  const n = hours ?? (end - start) / HOUR + 24;
  const time = Array.from({ length: n }, (_, i) =>
    new Date(start + i * HOUR).toISOString().slice(0, 16),
  );
  const hourly = { time };
  const hourly_units = {};
  for (const variable of searchParams.get("hourly").split(",")) {
    const meters = LEVEL_METERS[/_(\d+)hPa$/.exec(variable)?.[1]];
    const isHeight = variable.startsWith("geopotential");
    const value = isHeight ? meters : meters ? levelMph(meters) : 10;
    const isEmpty = empty(searchParams.get("models"), variable);
    hourly[variable] = time.map(() => (isEmpty ? null : value));
    hourly_units[variable] = isEmpty ? "undefined" : isHeight ? "m" : "mp/h";
  }
  return { hourly, hourly_units };
}

/** Both services. `answer(url, callNumber)` can replace one answer; each US site has one station. */
function fakeFetch({ answer = () => undefined, empty, hours, cost = 1.2 } = {}) {
  const calls = [];
  const fn = async (url, init) => {
    calls.push(url);
    expect(init.headers["User-Agent"]).toBe("medi-ridge-wind-data");
    const replaced = answer(url, calls.length);
    if (replaced) return replaced;
    const { host, pathname } = new URL(url);
    if (host === "api.open-meteo.com") return ok({ hourly: {} }, cost);
    if (host === "historical-forecast-api.open-meteo.com") {
      return ok(forecastFor(url, { empty, hours }), 1);
    }
    expect(host).toBe("api.weather.gov");
    const point = /^\/points\/([\d.]+),/.exec(pathname);
    if (point) {
      const list = `https://api.weather.gov/gridpoints/XX/${point[1]}/stations`;
      return ok({ properties: { observationStations: list } });
    }
    const grid = /^\/gridpoints\/XX\/([\d.]+)\/stations$/.exec(pathname);
    if (grid) {
      const site = SITES.find((s) => String(s.latitude) === grid[1]);
      return ok({
        features: [
          stationNorthOf(site, `HIGH-${site.id}`, { miles: 5, meters: site.elevation + 400 }),
          stationNorthOf(site, `LOW-${site.id}`, { miles: 1, meters: site.elevation + 150 }),
          stationNorthOf(site, `FAR-${site.id}`, { miles: 16, meters: site.elevation + 400 }),
        ],
      });
    }
    return ok({ features: hourlyReadings(url, 10) });
  };
  return { fn, calls };
}

const isHistorical = (url) => url.startsWith("https://historical-forecast-api.open-meteo.com/");
const OPEN_METEO_HOSTS = new Set(["api.open-meteo.com", "historical-forecast-api.open-meteo.com"]);
const isOpenMeteo = (url) => OPEN_METEO_HOSTS.has(new URL(url).host);
const run = (options) =>
  fetchRun({ dates: DATES, now: NOW, sites: [RED_MOUNTAIN], models: ["gfs_seamless"], ...options });
const tempOut = () => join(mkdtempSync(join(tmpdir(), "ridge-wind-")), "data", "ridge-wind.json");

describe("units", () => {
  test("turns each service's wind and height units into mph and feet", () => {
    expect(toMph(25, "mp/h")).toBe(25);
    expect(toMph(40.2336, "wmoUnit:km_h-1")).toBeCloseTo(25);
    expect(toMph(11.176, "wmoUnit:m_s-1")).toBeCloseTo(25);
    expect(toFeet(1000, "wmoUnit:m")).toBeCloseTo(3280.84, 1);
    expect(toFeet(1000, "m")).toBeCloseTo(3280.84, 1);
    expect(toFeet(1000, "ft")).toBe(1000);
  });

  test("refuses a unit it doesn't know instead of guessing", () => {
    expect(() => toMph(1, "furlongs")).toThrow(/unknown wind speed unit "furlongs"/);
    expect(() => toFeet(1, undefined)).toThrow(/unknown height unit/);
  });

  test("measures distance in miles", () => {
    const at = (latitude, longitude) => ({ latitude, longitude });
    expect(distanceMiles(at(40, -111), at(41, -111))).toBeCloseTo(69.1, 1);
    expect(distanceMiles(at(60, -111), at(60, -110))).toBeCloseTo(34.5, 1);
  });
});

describe("windAtHeight", () => {
  const levels = [
    { height: 12000, speed: 40 },
    { height: 10000, speed: 20 },
    { height: 14000, speed: 30 },
  ];

  test("draws a straight line between the levels either side, in any order", () => {
    expect(windAtHeight(levels, 11000)).toBe(30);
    expect(windAtHeight(levels, 13500)).toBe(32.5);
    expect(windAtHeight(levels, 12000)).toBe(40);
  });

  test("skips a level with a missing value and never guesses outside the levels", () => {
    const gap = [levels[1], { height: 12000, speed: null }, levels[2]];
    expect(windAtHeight(gap, 12000)).toBe(25);
    expect(windAtHeight(levels, 9999)).toBeNull();
    expect(windAtHeight(levels, 14001)).toBeNull();
    expect(windAtHeight([], 12000)).toBeNull();
  });
});

describe("errorStatistics", () => {
  test("averages forecast minus station, for all hours and for hours of 25 mph or more", () => {
    const pairs = [
      { forecast: 10, station: 20 },
      { forecast: 30, station: 24.8 },
      { forecast: 20, station: 25 },
      { forecast: 35, station: 40 },
    ];
    expect(errorStatistics(pairs)).toEqual({
      allHours: { hours: 4, averageError: -3.7, averageAbsoluteError: 6.3 },
      windyHours: { hours: 2, averageError: -5, averageAbsoluteError: 5 },
    });
    expect(errorStatistics([]).allHours).toEqual({
      hours: 0,
      averageError: null,
      averageAbsoluteError: null,
    });
  });
});

describe("newDates", () => {
  test("takes the five full days the stations and the forecast archive both have", () => {
    expect(newDates(NOW, undefined, [])).toEqual(DATES);
  });

  test("leaves out days the file has and days the stations no longer have", () => {
    expect(newDates(NOW, undefined, ["2026-12-25"])).toEqual([DATES[0], ...DATES.slice(2)]);
    expect(newDates(NOW, "2026-12-25", [])).toEqual(DATES.slice(0, 2));
    expect(() => newDates(NOW, "2026-12-23", [])).toThrow(/first full day is 2026-12-24/);
    expect(() => newDates(NOW, "2026-12-29", [])).toThrow(/too recent/);
  });
});

describe("the call cap", () => {
  test("the whole plan stays under 150 weighted calls", () => {
    expect(MAX_WEIGHTED_CALLS).toBe(150);
    // 4 sites × 9 models × 1.3, then 1.2 for GFS only and 10.8 for nine models.
    expect(plannedCost(SITES, MODELS, DAYS)).toBeCloseTo(46.8 + 1.2 + 10.8);
  });

  test("stops before the first call when the plan would pass the cap", async () => {
    const { fn, calls } = fakeFetch();
    await expect(run({ fetchFn: fn, limit: 3.6 })).rejects.toThrow(
      /needs 3.70 weighted calls, over the cap of 3.6/,
    );
    expect(calls).toEqual([]);
  });

  test("stops part way when Open-Meteo charges more than the formula says", async () => {
    const answer = (url) => (isHistorical(url) ? ok(forecastFor(url), 50) : undefined);
    const { fn, calls } = fakeFetch({ answer });
    await expect(run({ fetchFn: fn, models: MODELS })).rejects.toThrow(/would pass the cap of 150/);
    expect(calls.filter(isOpenMeteo)).toHaveLength(3);
  });

  test("stops before one Weather Service request too many", async () => {
    const { fn, calls } = fakeFetch();
    await expect(run({ fetchFn: fn, nwsLimit: 2 })).rejects.toThrow(/already made 2 Weather/);
    expect(calls).toHaveLength(2);
  });
});

describe("fetchRun", () => {
  test("asks one model at a time, at the site, for 10 m wind and wind and height at six levels", async () => {
    const { fn, calls } = fakeFetch();
    await run({ fetchFn: fn, models: MODELS });
    const asked = calls.filter(isHistorical).map((url) => new URL(url).searchParams);
    expect(asked.map((params) => params.get("models"))).toEqual(MODELS);
    expect(asked[0].get("latitude")).toBe("37.898");
    expect(asked[0].get("start_date")).toBe("2026-12-24");
    expect(asked[0].get("end_date")).toBe("2026-12-28");
    const variables = asked[0].get("hourly").split(",");
    expect(variables).toHaveLength(13);
    expect(variables).toEqual(
      expect.arrayContaining(["wind_speed_10m", "wind_speed_600hPa", "geopotential_height_850hPa"]),
    );
  });

  test("keeps only stations close and high enough, with their distance and height", async () => {
    const { fn, calls } = fakeFetch();
    const { sites } = await run({ fetchFn: fn });
    expect(sites[0].stationsMissing).toBe(false);
    expect(sites[0].stations).toEqual([
      expect.objectContaining({
        id: "HIGH-red-mountain-pass",
        distanceMiles: 5,
        elevationFeet: 12329,
      }),
    ]);
    expect(calls.filter((url) => url.includes("/observations"))).toHaveLength(1);
  });

  test("compares both winds with the station, hour by hour", async () => {
    const { fn } = fakeFetch();
    const { statistics } = await run({ fetchFn: fn });
    // The station reads 10 and 30 mph in turn. At its 3758 m the fake model has 27.58 mph.
    expect(statistics).toEqual([
      {
        site: "red-mountain-pass",
        station: "HIGH-red-mountain-pass",
        model: "gfs_seamless",
        tenMeterWind: {
          allHours: { hours: 120, averageError: -10, averageAbsoluteError: 10 },
          windyHours: { hours: 60, averageError: -20, averageAbsoluteError: 20 },
        },
        windAtStationHeight: {
          allHours: { hours: 120, averageError: 7.58, averageAbsoluteError: 10 },
          windyHours: { hours: 60, averageError: -2.42, averageAbsoluteError: 2.42 },
        },
      },
    ]);
  });

  test("uses the reading nearest the hour and drops rejected, empty and far ones", async () => {
    const noon = Date.parse("2026-12-25T12:00:00Z");
    const features = [
      reading(noon + 20 * 60_000, 50),
      reading(noon + 5 * 60_000, 12),
      reading(noon + 60_000, 90, { qualityControl: "X" }),
      reading(noon, 0, { value: null }),
      reading(noon - 10 * 60_000, 50),
    ];
    const answer = (url) => (url.includes("/observations") ? ok({ features }) : undefined);
    const { statistics } = await run({ fetchFn: fakeFetch({ answer }).fn });
    expect(statistics[0].tenMeterWind.allHours).toEqual({
      hours: 1,
      averageError: -2,
      averageAbsoluteError: 2,
    });
  });

  test("leaves out the hours of a day the file already has", async () => {
    const { fn } = fakeFetch();
    const { statistics } = await run({ fetchFn: fn, dates: [DATES[0], DATES[2]] });
    expect(statistics[0].tenMeterWind.allHours.hours).toBe(48);
  });

  test("asks again for older readings when an answer is full", async () => {
    const last = Date.parse("2026-12-28T23:00:00Z");
    const every10Minutes = Array.from({ length: 720 }, (_, i) => reading(last - i * 600_000, 15));
    const answer = (url) => {
      if (!url.includes("/observations")) return undefined;
      const end = Date.parse(new URL(url).searchParams.get("end"));
      const older = every10Minutes.filter((r) => Date.parse(r.properties.timestamp) <= end);
      return ok({ features: older.slice(0, 500) });
    };
    const { fn, calls } = fakeFetch({ answer });
    const { statistics } = await run({ fetchFn: fn });
    expect(calls.filter((url) => url.includes("/observations"))).toHaveLength(2);
    expect(statistics[0].tenMeterWind.allHours.hours).toBe(120);
  });

  test("reads every page of the station list and only from the Weather Service", async () => {
    const next = "https://api.weather.gov/gridpoints/XX/2/stations?cursor=2";
    const list = (url) => url.includes("/gridpoints/");
    const station = (id) => stationNorthOf(RED_MOUNTAIN, id, { miles: 2, meters: 3900 });
    const answer = (url) => {
      if (!list(url)) return undefined;
      const features = [station(url === next ? "B" : "A")];
      return ok({ features, pagination: { next } });
    };
    const { fn, calls } = fakeFetch({ answer });
    const { sites } = await run({ fetchFn: fn });
    expect(sites[0].stations.map((s) => s.id)).toEqual(["A", "B"]);
    expect(calls.filter(list)).toHaveLength(3);

    const elsewhere = { properties: { observationStations: "https://example.com/stations" } };
    const hostile = fakeFetch({ answer: (u) => (u.includes("/points/") ? ok(elsewhere) : null) });
    await expect(run({ fetchFn: hostile.fn })).rejects.toThrow(/refusing to call https:\/\/exam/);
  });

  test("records a model with no data as missing and carries on", async () => {
    const answer = (url) =>
      isHistorical(url) && url.includes("ncep_nbm_conus") ? NO_DATA : undefined;
    const empty = (model, variable) =>
      model === "ncep_rrfs_conus" ||
      (model === "ecmwf_ifs" && variable !== "wind_speed_10m") ||
      (model === "ncep_aigfs025" && /(800|750|650)hPa/.test(variable));
    const { fn, calls } = fakeFetch({ answer, empty });
    const { sites, statistics, costs } = await run({ fetchFn: fn, models: MODELS });
    const sent = Object.fromEntries(sites[0].models.map((entry) => [entry.model, entry]));
    expect(sent.ncep_nbm_conus.missing).toBe(true);
    expect(sent.ncep_rrfs_conus).toEqual({
      model: "ncep_rrfs_conus",
      missing: true,
      tenMeterWind: false,
      windLevelsHpa: [],
      heightLevelsHpa: [],
    });
    expect(sent.ecmwf_ifs).toMatchObject({ missing: false, tenMeterWind: true, windLevelsHpa: [] });
    expect(sent.ncep_aigfs025.windLevelsHpa).toEqual([850, 700, 600]);
    expect(sent.ncep_aigfs025.heightLevelsHpa).toEqual([850, 700, 600]);

    const rows = Object.fromEntries(statistics.map((row) => [row.model, row]));
    expect(Object.keys(rows)).toHaveLength(7);
    expect(rows.ecmwf_ifs.tenMeterWind.allHours.hours).toBe(120);
    expect(rows.ecmwf_ifs.windAtStationHeight.allHours.averageError).toBeNull();
    expect(rows.ncep_aigfs025.windAtStationHeight.allHours.averageError).toBe(7.58);

    const withHeight = MODELS.filter(
      (m) => !["ncep_nbm_conus", "ncep_rrfs_conus", "ecmwf_ifs"].includes(m),
    );
    expect(costs.everyModelWithWindAtHeight.models).toEqual(withHeight);
    expect(new URL(calls.at(-1)).searchParams.get("models")).toBe(withHeight.join(","));
  });

  test("records a site with no ridge station, or none that reports wind, as missing", async () => {
    const answer = (url) => {
      if (url.includes(`/gridpoints/XX/${RED_MOUNTAIN.latitude}/`)) return ok({ features: [] });
      return url.includes("/observations") ? ok({ features: [] }) : undefined;
    };
    const { fn, calls } = fakeFetch({ answer });
    const { sites, statistics } = await run({ fetchFn: fn, sites: [RED_MOUNTAIN, ALTA, ROGERS] });
    expect(sites.map((site) => site.stationsMissing)).toEqual([true, true, true]);
    expect(sites.map((site) => site.stationsWithoutWind)).toEqual([[], ["HIGH-alta"], []]);
    expect(sites[2].models[0].windLevelsHpa).toHaveLength(6);
    expect(statistics).toEqual([]);
    expect(calls.some((url) => url.includes("/points/51"))).toBe(false);
  });

  test("measures what two 14-day live requests cost", async () => {
    const { fn, calls } = fakeFetch({ cost: 2.5 });
    const { costs, weightedCalls } = await run({ fetchFn: fn, models: ["gfs_seamless", "x"] });
    const [gfs, every] = calls.slice(-2).map((url) => new URL(url));
    expect(gfs.host).toBe("api.open-meteo.com");
    expect(gfs.searchParams.get("models")).toBe("gfs_seamless");
    expect(gfs.searchParams.get("start_date")).toBe("2026-12-30");
    expect(gfs.searchParams.get("end_date")).toBe("2027-01-12");
    expect(every.searchParams.get("models")).toBe("gfs_seamless,x");
    expect(costs.gfsOnly).toMatchObject({ days: 14, variables: 12, expected: 1.2, measured: 2.5 });
    expect(costs.everyModelWithWindAtHeight).toMatchObject({ expected: 2.4, measured: 2.5 });
    expect(weightedCalls).toBe(2 * 1.3 + 2 * 2.5);

    const silent = fakeFetch({
      answer: (url) => (url.startsWith("https://api.open-meteo.com/") ? ok({}) : undefined),
    });
    await expect(run({ fetchFn: silent.fn })).rejects.toThrow(/no X-RateLimit-Cost/);
  });

  test.each([
    ["a rate limit", () => failed(429, "Minutely limit exceeded"), /HTTP 429: Minutely/],
    ["another 400", () => failed(400, '{"reason":"Invalid variable"}'), /HTTP 400: .*Invalid/],
    [
      "a timeout",
      () => {
        throw new globalThis.DOMException("The operation was aborted", "TimeoutError");
      },
      /red-mountain-pass gfs_seamless: The operation was aborted/,
    ],
    ["a short answer", (url) => ok(forecastFor(url, { hours: 100 })), /the 120 hours asked for/],
  ])("fails on %s", async (_, answerWith, message) => {
    const answer = (url) => (isHistorical(url) ? answerWith(url) : undefined);
    await expect(run({ fetchFn: fakeFetch({ answer }).fn })).rejects.toThrow(message);
  });
});

describe("main", () => {
  const read = (path) => readFileSync(path, "utf8");

  test("writes the results in Prettier's format, with no station readings", async () => {
    const out = tempOut();
    const { fn } = fakeFetch();
    const { dates } = await main(["--out", out, "--end-date", ""], { fetchFn: fn, now: NOW });
    expect(dates).toEqual(DATES);
    const text = read(out);
    const config = await prettier.resolveConfig(DEFAULT_OUT);
    expect(config.printWidth).toBe(100);
    expect(await prettier.format(text, { ...config, parser: "json" })).toBe(text);
    const results = JSON.parse(text);
    expect(results.statistics).toHaveLength(3 * MODELS.length);
    expect(results.runs[0].sites).toHaveLength(4);
    expect(results.runs[0].costs.gfsOnly.measured).toBe(1.2);
    expect(text).not.toMatch(/windSpeed|timestamp|"time"/);
    expect(existsSync(`${out}.tmp`)).toBe(false);
  });

  test.each([1, 4, 30])("writes nothing when call %i fails", async (bad) => {
    const out = tempOut();
    const { fn, calls } = fakeFetch({
      answer: (_, call) => (call === bad ? failed(502, "bad gateway") : undefined),
    });
    await expect(main(["--out", out], { fetchFn: fn, now: NOW })).rejects.toThrow(/HTTP 502/);
    expect(calls).toHaveLength(bad);
    expect(existsSync(out)).toBe(false);
    expect(existsSync(`${out}.tmp`)).toBe(false);
  });

  test("a later run adds its new days once and keeps the earlier run as it was", async () => {
    const out = tempOut();
    await main(["--out", out], { fetchFn: fakeFetch().fn, now: NOW });
    const first = JSON.parse(read(out));

    const later = new Date("2027-01-01T15:00:00Z");
    const { dates } = await main(["--out", out], { fetchFn: fakeFetch().fn, now: later });
    expect(dates).toEqual(["2026-12-29", "2026-12-30"]);
    const second = JSON.parse(read(out));
    expect(second.dates).toEqual([...DATES, ...dates]);
    expect(second.runs).toHaveLength(2);
    expect(second.runs[0]).toEqual(first.runs[0]);
    expect(second.statistics).toHaveLength(first.statistics.length);
    expect(second.statistics[0].tenMeterWind.allHours).toEqual({
      hours: 168,
      averageError: -10,
      averageAbsoluteError: 10,
    });

    const before = read(out);
    const again = fakeFetch();
    expect((await main(["--out", out], { fetchFn: again.fn, now: later })).dates).toEqual([]);
    expect(again.calls).toEqual([]);
    const failing = fakeFetch({ answer: () => failed(500, "down") });
    await expect(
      main(["--out", out], { fetchFn: failing.fn, now: new Date("2027-01-02T15:00:00Z") }),
    ).rejects.toThrow(/HTTP 500/);
    expect(read(out)).toBe(before);
  });
});

test("combineStatistics weighs each run by its hours and copes with a run that has none", () => {
  const row = (model, hours, averageError) => {
    const summary = { hours, averageError, averageAbsoluteError: averageError && 4 };
    const wind = { allHours: summary, windyHours: summary };
    return { site: "s", station: "a", model, tenMeterWind: wind, windAtStationHeight: wind };
  };
  const combined = combineStatistics([
    { statistics: [row("x", 30, -2), row("y", 0, null)] },
    { statistics: [row("x", 10, 2), row("y", 0, null), row("z", 5, 1)] },
  ]);
  expect(combined.map((r) => [r.model, r.tenMeterWind.allHours.hours])).toEqual([
    ["x", 40],
    ["y", 0],
    ["z", 5],
  ]);
  expect(combined[0].windAtStationHeight.windyHours.averageError).toBe(-1);
  expect(combined[1].tenMeterWind.allHours.averageError).toBeNull();
});

test("formatJson matches Prettier at every line length around the limit", async () => {
  for (let n = 60; n < 100; n++) {
    const list = ["a".repeat(n), "b"];
    const last = { text: "c".repeat(n), n: null };
    const value = { list, last, rows: [{ a: 1, b: 2 }], none: [] };
    const text = `${formatJson(value)}\n`;
    expect(await prettier.format(text, { parser: "json", printWidth: 100 })).toBe(text);
  }
});

test("the workflow pins its actions and can write only in the job that opens the PR", () => {
  const workflow = readFileSync(
    new URL("../../.github/workflows/ridge-wind-data.yml", import.meta.url),
    "utf8",
  );
  const uses = [...workflow.matchAll(/uses: (\S+)/g)].map(([, action]) => action);
  expect(uses).toHaveLength(2);
  for (const action of uses) expect(action).toMatch(/@[0-9a-f]{40}$/);
  const [top, jobs] = workflow.split("\njobs:\n");
  expect(top).toMatch(/\npermissions:\n {2}contents: read\n/);
  expect(top).not.toMatch(/: write/);
  expect(jobs.match(/\n {2}\w+:\n/g) ?? []).toHaveLength(0); // one job, which opens the PR
  expect(jobs).toContain("gh pr create");
  expect(workflow).toContain(`DATA_FILE: ${DEFAULT_OUT}`);
});

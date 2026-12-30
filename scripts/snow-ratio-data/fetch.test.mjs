// The snow ratio data fetch (MEDI-470). Every test passes a fake fetch: no network.
import { existsSync, mkdtempSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { URL } from "node:url";
import { describe, expect, test } from "vitest";
import {
  CallBudget,
  DAYS,
  MAX_WEIGHTED_CALLS,
  PRESSURE_LEVELS_HPA,
  REQUESTS,
  dateRange,
  extractColumns,
  fetchDataset,
  formatJson,
  main,
  parseArgs,
  plannedCost,
  requestCost,
  requestUrl,
} from "./fetch.mjs";
import { POINTS } from "./points.mjs";

const NOW = new Date("2026-12-30T15:00:00Z");

/** A fake Open-Meteo answer with every asked-for variable, for the URL's model and date range. */
function answerFor(url, { suffix = false, hours } = {}) {
  const u = new URL(url);
  const start = new Date(`${u.searchParams.get("start_date")}T00:00:00Z`);
  const end = new Date(`${u.searchParams.get("end_date")}T00:00:00Z`);
  const n = hours ?? ((end - start) / 86_400_000 + 1) * 24;
  const time = Array.from({ length: n }, (_, i) =>
    new Date(start.getTime() + i * 3_600_000).toISOString().slice(0, 16),
  );
  const model = u.searchParams.get("models");
  const hourly = { time };
  for (const v of u.searchParams.get("hourly").split(",")) {
    hourly[suffix ? `${v}_${model}` : v] = time.map((_, i) => (i === 0 ? null : i % 7));
  }
  return { hourly };
}

function okResponse(body) {
  return { ok: true, status: 200, json: async () => body, text: async () => JSON.stringify(body) };
}

function fakeFetch(options = {}) {
  const calls = [];
  const fn = async (url) => {
    calls.push(url);
    if (options.failOnCall === calls.length) {
      return { ok: false, status: 502, json: async () => ({}), text: async () => "bad gateway" };
    }
    return okResponse(answerFor(url, options));
  };
  return { fn, calls };
}

describe("requestCost", () => {
  test("matches the API's measured costs", () => {
    // Eight models of ten variables for 14 days is 8; 11 variables of one model is 1.1 (budget_test.go).
    expect(requestCost(10, 8, 14)).toBeCloseTo(8);
    expect(requestCost(11, 1, 14)).toBeCloseTo(1.1);
    expect(requestCost(3, 1, 7)).toBe(1);
    expect(requestCost(16, 1, 60)).toBeCloseTo(1.6 * (60 / 14));
  });

  test("the whole plan stays under the cap of 300", () => {
    expect(MAX_WEIGHTED_CALLS).toBe(300);
    const cost = plannedCost(POINTS, REQUESTS, DAYS);
    expect(cost).toBeLessThan(MAX_WEIGHTED_CALLS);
    expect(cost).toBeCloseTo(12 * (60 / 14) * (1 + 1.6));
  });
});

describe("CallBudget", () => {
  test("refuses a call that would pass the limit and counts nothing for it", () => {
    const budget = new CallBudget(10);
    budget.spend(6);
    budget.spend(4);
    expect(() => budget.spend(0.5)).toThrow(/would pass the cap of 10/);
    expect(budget.used).toBe(10);
  });
});

describe("points", () => {
  test("seven inland and five maritime, each with a held-out flag", () => {
    expect(POINTS.filter((p) => p.climate === "inland")).toHaveLength(7);
    expect(POINTS.filter((p) => p.climate === "maritime")).toHaveLength(5);
    for (const p of POINTS) expect(typeof p.heldOut).toBe("boolean");
    expect(POINTS.some((p) => p.heldOut && p.climate === "inland")).toBe(true);
    expect(POINTS.some((p) => p.heldOut && p.climate === "maritime")).toBe(true);
    expect(new Set(POINTS.map((p) => p.id)).size).toBe(POINTS.length);
  });

  test("place Snowslide Canyon at SNOTEL station 927 in Arizona", () => {
    expect(POINTS.find((p) => p.id === "snowslide-canyon")).toEqual({
      id: "snowslide-canyon",
      name: "Snowslide Canyon, AZ",
      climate: "inland",
      latitude: 35.342,
      longitude: -111.651,
      elevation: 2963,
      heldOut: false,
    });
  });

  test("include the review's sites and the named inland ones", () => {
    const ids = POINTS.map((p) => p.id);
    for (const id of [
      "schweitzer-basin",
      "mt-hood",
      "snowslide-canyon",
      "red-mountain-pass",
      "berthoud-summit",
    ]) {
      expect(ids).toContain(id);
    }
  });
});

describe("dateRange", () => {
  test("ends two days before today and spans 60 days", () => {
    expect(dateRange(NOW)).toEqual({ startDate: "2026-10-30", endDate: "2026-12-28", days: 60 });
  });

  test("takes a set end date and refuses a bad one or one the archive may not have in full", () => {
    expect(dateRange(NOW, 60, "2026-03-31").startDate).toBe("2026-01-31");
    expect(() => dateRange(NOW, 60, "2026-3-31")).toThrow(/YYYY-MM-DD/);
    expect(dateRange(NOW, 60, "2026-12-28").endDate).toBe("2026-12-28");
    for (const recent of ["2026-12-29", "2026-12-30", "2027-01-05"]) {
      expect(() => dateRange(NOW, 60, recent)).toThrow(
        /too recent: the last full day is 2026-12-28/,
      );
    }
  });
});

describe("requestUrl", () => {
  test("asks NBM for snowfall, water and surface temperature", () => {
    const url = new URL(requestUrl(POINTS[0], REQUESTS[0], dateRange(NOW)));
    expect(url.host).toBe("historical-forecast-api.open-meteo.com");
    expect(url.searchParams.get("models")).toBe("ncep_nbm_conus");
    expect(url.searchParams.get("hourly")).toBe("snowfall,precipitation,temperature_2m");
    expect(url.searchParams.get("start_date")).toBe("2026-10-30");
    expect(url.searchParams.get("end_date")).toBe("2026-12-28");
    expect(url.searchParams.get("elevation")).toBe(String(POINTS[0].elevation));
  });

  test("asks GFS for temperature and wind at 850 to 650 hPa", () => {
    const url = new URL(requestUrl(POINTS[0], REQUESTS[1], dateRange(NOW)));
    const hourly = url.searchParams.get("hourly").split(",");
    expect(url.searchParams.get("models")).toBe("gfs_global");
    expect(PRESSURE_LEVELS_HPA).toEqual([850, 800, 750, 700, 650]);
    expect(hourly).toContain("temperature_2m");
    for (const level of PRESSURE_LEVELS_HPA) {
      expect(hourly).toContain(`temperature_${level}hPa`);
      expect(hourly).toContain(`wind_speed_${level}hPa`);
      expect(hourly).toContain(`wind_direction_${level}hPa`);
    }
  });
});

describe("extractColumns", () => {
  const request = { model: "m", variables: ["a"] };

  test("reads a column with or without the model suffix", () => {
    expect(extractColumns({ hourly: { time: ["t"], a: [1] } }, request, 1).columns.a).toEqual([1]);
    expect(extractColumns({ hourly: { time: ["t"], a_m: [2] } }, request, 1).columns.a).toEqual([
      2,
    ]);
  });

  test("refuses a missing, short or empty column", () => {
    expect(() => extractColumns({ hourly: { time: ["t"] } }, request, 1)).toThrow(/no a/);
    expect(() => extractColumns({ hourly: { time: ["t", "u"], a: [1] } }, request, 2)).toThrow(
      /a has 1 hours/,
    );
    expect(() => extractColumns({ hourly: { time: ["t"], a: [null] } }, request, 1)).toThrow(
      /empty/,
    );
    expect(() => extractColumns({ hourly: { time: [] } }, request, 1)).toThrow(/0 hours/);
  });
});

describe("fetchDataset", () => {
  test("fetches both requests at all 12 points and marks the held-out ones", async () => {
    const { fn, calls } = fakeFetch({ suffix: true });
    const range = dateRange(NOW);
    const data = await fetchDataset({ range, fetchFn: fn, now: NOW });
    expect(calls).toHaveLength(24);
    expect(data.points).toHaveLength(12);
    expect(data.time).toHaveLength(60 * 24);
    expect(data.heldOut).toEqual(POINTS.filter((p) => p.heldOut).map((p) => p.id));
    expect(data.weightedCalls).toBeLessThanOrEqual(300);
    const first = data.points[0];
    expect(first.heldOut).toBe(false);
    expect(first.nbm.snowfall).toHaveLength(1440);
    expect(first.gfs.wind_speed_650hPa).toHaveLength(1440);
  });

  test("stops before the call that would pass the cap", async () => {
    const { fn, calls } = fakeFetch();
    // Over 60 days a point costs 11.14 (NBM 4.29, GFS 6.86), so two points (22.29) pass a cap of 12
    // and the run stops before its first call.
    await expect(
      fetchDataset({ points: POINTS.slice(0, 2), range: dateRange(NOW), fetchFn: fn, limit: 12 }),
    ).rejects.toThrow(/over the cap of 12/);
    expect(calls).toHaveLength(0);
  });

  test("fails on the first failed call and makes no more", async () => {
    const { fn, calls } = fakeFetch({ failOnCall: 3 });
    await expect(fetchDataset({ range: dateRange(NOW), fetchFn: fn })).rejects.toThrow(
      /mt-hood nbm: HTTP 502: bad gateway/,
    );
    expect(calls).toHaveLength(3);
  });

  test("fails when an answer is short", async () => {
    const { fn } = fakeFetch({ hours: 100 });
    await expect(fetchDataset({ range: dateRange(NOW), fetchFn: fn })).rejects.toThrow(
      /100 hours, want 1440/,
    );
  });
});

describe("main", () => {
  test("writes the data file only after every call worked", async () => {
    const dir = mkdtempSync(join(tmpdir(), "snow-ratio-"));
    const out = join(dir, "snowratiofit", "snowratiofit.json");
    const { fn } = fakeFetch();
    await main(["--out", out, "--end-date", "2026-12-01"], { fetchFn: fn, now: NOW });
    const data = JSON.parse(readFileSync(out, "utf8"));
    expect(data.endDate).toBe("2026-12-01");
    expect(data.points.filter((p) => p.heldOut).length).toBeGreaterThan(0);
    expect(existsSync(`${out}.tmp`)).toBe(false);
  });

  test("writes nothing when a call fails part way", async () => {
    const dir = mkdtempSync(join(tmpdir(), "snow-ratio-"));
    const out = join(dir, "snowratiofit.json");
    const { fn } = fakeFetch({ failOnCall: 10 });
    await expect(main(["--out", out], { fetchFn: fn, now: NOW })).rejects.toThrow(/HTTP 502/);
    expect(existsSync(out)).toBe(false);
    expect(existsSync(`${out}.tmp`)).toBe(false);
  });
});

describe("parseArgs and formatJson", () => {
  test("parses flags, treats an empty end date as none and refuses unknown ones", () => {
    expect(parseArgs(["--end-date", ""]).endDate).toBeUndefined();
    expect(parseArgs(["--out", "x.json"]).out).toBe("x.json");
    expect(() => parseArgs(["--out"])).toThrow(/needs a value/);
    expect(() => parseArgs(["--days", "9"])).toThrow(/unknown argument/);
  });

  test("keeps arrays of values on one line and stays valid JSON", () => {
    const value = { a: [1, null, 2], b: [{ c: "x" }], d: {} };
    const text = formatJson(value);
    expect(text).toContain('"a": [1,null,2]');
    expect(JSON.parse(text)).toEqual(value);
  });
});

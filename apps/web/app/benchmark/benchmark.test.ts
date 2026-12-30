import { describe, expect, it } from "vitest";
import { toBenchmarkScores } from "../../lib/medi-api-client";
import { siteView, type BenchmarkSite } from "./benchmark";

const station = {
  id: "2A99P",
  name: "Glacier Ridge",
  network: "BC snow station",
  elevation: 6200,
  distance: 2.6,
  url: "https://open.canada.ca/data/en/dataset/x",
};

const score = (model: string, daysAhead: number, days: number, ratio: number | null) => ({
  model,
  daysAhead,
  days,
  measuredInches: 6.2,
  forecastInches: 7.1,
  ratio,
  correlation: ratio === null ? null : 0.81,
});

const site = (over: Record<string, unknown> = {}) => ({
  id: "rogers-pass",
  name: "Rogers Pass",
  latitude: 51.3009,
  longitude: -117.5195,
  status: "ok",
  station,
  from: "2026-10-31",
  to: "2026-12-29",
  scores: [score("gfs_seamless", 1, 54, 1.14), score("gfs_seamless", 2, 12, null)],
  sources: [],
  ...over,
});

const body = (sites: unknown[]) => ({ minDays: 20, minMeasuredInches: 1, sites });

function parsedSite(over: Record<string, unknown> = {}): BenchmarkSite {
  const parsed = toBenchmarkScores(body([site(over)]));
  if (!parsed) throw new Error("did not parse");
  return parsed.sites[0]!;
}

describe("toBenchmarkScores", () => {
  it("GivenAValidAnswer_ThenEverySiteWithTheBCLicence", () => {
    const parsed = toBenchmarkScores(body([site()]));
    expect(parsed?.sites).toHaveLength(1);
    expect(parsed?.sites[0]?.station?.network).toBe("BC snow station");
    expect(parsed?.sites[0]?.attribution).toContain("Open Government Licence - British Columbia");
  });

  it("GivenNoStation_ThenTheSiteHasNoneAndNoLicence", () => {
    const s = parsedSite({
      status: "no_station",
      station: null,
      from: undefined,
      to: undefined,
      scores: [],
    });
    expect(s.station).toBeNull();
    expect(s.attribution).toBeNull();
  });

  it.each([
    ["a link off the network's site", { station: { ...station, url: "https://evil.example/x" } }],
    ["an http link", { station: { ...station, url: "http://open.canada.ca/x" } }],
    ["an unknown status", { status: "great" }],
    ["a station too far", { station: { ...station, distance: 40 } }],
    ["a period longer than 60 days", { from: "2026-01-01" }],
    ["a negative day count", { scores: [score("gfs_seamless", 1, -1, null)] }],
    ["a correlation above 1", { scores: [{ ...score("gfs_seamless", 1, 30, 1), correlation: 2 }] }],
  ])("GivenASiteWith %s_ThenUndefined", (_name, over) => {
    expect(toBenchmarkScores(body([site(over)]))).toBeUndefined();
  });

  it("GivenTwoSitesWithOneId_ThenUndefined", () => {
    expect(toBenchmarkScores(body([site(), site()]))).toBeUndefined();
  });
});

describe("siteView", () => {
  it("GivenScores_ThenARowPerModelWithACellPerDaysAhead", () => {
    const view = siteView(parsedSite());
    expect(view.kind).toBe("table");
    if (view.kind !== "table") return;
    expect(view.station).toBe("Glacier Ridge, a BC snow station, 2.6 mi away");
    expect(view.period).toBe("Oct 31 to Dec 29");
    expect(view.rows).toEqual([
      {
        id: "gfs_seamless",
        name: "GFS",
        cells: [
          { main: "114%", detail: "54 days, correlation 0.81" },
          { main: "Not enough data", detail: "12 days" },
          { main: "No data", detail: "" },
        ],
      },
    ]);
  });

  it.each([
    ["no_scored_days", {}],
    ["ok", { scores: [score("gfs_seamless", 1, 0, null), score("ecmwf_ifs", 1, 0, null)] }],
  ])("GivenNoCountedDays (%s)_ThenSaysSoInsteadOfZeros", (status, over) => {
    const view = siteView(parsedSite({ status, ...over }));
    expect(view).toMatchObject({ kind: "message", alert: false });
    if (view.kind === "message") expect(view.text).toContain("Rogers Pass has no scored days yet");
  });

  it("GivenNoStation_ThenSaysNoneIsInRange", () => {
    const view = siteView(parsedSite({ status: "no_station", station: null, scores: [] }));
    expect(view).toMatchObject({ kind: "message", alert: false });
    if (view.kind === "message") expect(view.text).toContain("within 25 miles of Rogers Pass");
  });

  it("GivenTheSiteFailed_ThenAnAlert", () => {
    const view = siteView(parsedSite({ status: "unavailable", station: null, scores: [] }));
    expect(view).toMatchObject({ kind: "message", alert: true });
  });
});

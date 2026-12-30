import { describe, expect, it, vi } from "vitest";
import {
  BC_PARTS,
  samplePastSeason,
  sampleSeasonBody,
  sampleSeasonDays,
  SNOTEL_STATION,
} from "../app/forecast/season-sample";
import { createMediApiClient, SignedOutError, toApiSnowSeason } from "./medi-api-client";

const coords = { latitude: 37.8989, longitude: -107.7128 };

function client(respond: () => Promise<Response>) {
  const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(() => respond());
  const log = vi.fn();
  return {
    fetch,
    log,
    api: createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "t", log }),
  };
}
const json = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  Promise.resolve(new Response(JSON.stringify(body), { status, headers }));

describe("getSnowSeason", () => {
  it("GivenASeason_ThenCallsTheRouteOnceAndKeepsWhatThePageShows", async () => {
    const { fetch, api } = client(() => json(sampleSeasonBody()));
    const result = await api.getSnowSeason(coords);
    expect(fetch.mock.calls.map(([url]) => url)).toEqual([
      "http://api:8080/snow/season?latitude=37.8989&longitude=-107.7128",
    ]);
    if (!result.ok) throw new Error("not ok");
    const { season } = result;
    expect(season.station).toEqual({
      id: "713",
      name: "Red Mountain Pass",
      network: "SNOTEL",
      elevation: 11060,
      distance: 0.5,
      url: SNOTEL_STATION.url,
    });
    expect(season.summary).toEqual({
      date: "2026-12-29",
      water: 11.8,
      normal: 9.5,
      percentOfNormal: 124,
      usualPeak: { water: 25, month: 4, day: 25 },
      percentOfPeak: 47,
    });
    expect(season.normal).toEqual({ period: "1991-2020", years: null });
    expect(season.days).toHaveLength(365);
    // A day with no reading stays null.
    expect(season.days[70]).toMatchObject({ date: "2026-12-10", water: null });
    expect(season.pastSeasons).toHaveLength(12);
    // 2023-24 has a February 29.
    expect(season.pastSeasons.find((p) => p.season === 2024)?.water).toHaveLength(366);
  });

  it("GivenNoStation_ThenNoStation", async () => {
    const { api } = client(() => json({ error: "none", code: "no_station" }, 404));
    expect(await api.getSnowSeason(coords)).toEqual({ ok: false, failure: "no_station" });
  });

  it.each([
    ["502", () => json({ code: "source_failed" }, 502)],
    ["404 without the code", () => json({ error: "not found" }, 404)],
    ["timeout", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
    ["odd shape", () => json({ station: null })],
  ])("Given %s_ThenUnavailable", async (_name, respond) => {
    const { api, log } = client(respond);
    expect(await api.getSnowSeason(coords)).toEqual({ ok: false, failure: "unavailable" });
    expect(log).toHaveBeenCalled();
  });

  it("GivenTooManyRequests_ThenRateLimitedWithTheWait", async () => {
    const { api } = client(() => json({ code: "rate_limited" }, 429, { "retry-after": "40" }));
    expect(await api.getSnowSeason(coords)).toEqual({
      ok: false,
      failure: "rate_limited",
      retryAfterSeconds: 40,
    });
  });

  it("GivenARefusedSession_ThenThrowsSignedOut", async () => {
    const { api } = client(() => json({ code: "unauthenticated" }, 401));
    await expect(api.getSnowSeason(coords)).rejects.toBeInstanceOf(SignedOutError);
  });
});

describe("toApiSnowSeason", () => {
  const station = SNOTEL_STATION;
  const alberta = {
    station: {
      ...station,
      id: "05BB803",
      name: "Sunshine Village",
      network: "AB snow station",
      url: "https://rivers.alberta.ca/",
    },
    source: {
      name: "Government of Alberta",
      url: "https://rivers.alberta.ca/",
      attribution: "Provisional.",
    },
  };
  const withUrl = (parts: typeof BC_PARTS, url: string) => ({
    ...parts,
    station: { ...parts.station, url },
    source: { ...parts.source, url },
  });

  it.each([
    ["a SNOTEL station", {}],
    ["a British Columbia station", BC_PARTS],
    ["a British Columbia link on gov.bc.ca", withUrl(BC_PARTS, "https://www2.gov.bc.ca/snow")],
    ["an Alberta station", alberta],
    ["a season with no past ones", { pastSeasons: [] }],
    ["a leap season", { season: 2028, seasonLabel: "2027-28", days: sampleSeasonDays(2028) }],
  ])("Given %s_ThenItReads", (_name, change) => {
    expect(toApiSnowSeason(sampleSeasonBody(change))).toBeDefined();
  });

  it("GivenTooEarlyAndNoUsualPeak_ThenBothAreNull", () => {
    const summary = {
      ...sampleSeasonBody().summary,
      percentOfNormal: null,
      percentReason: "too_early",
      usualPeak: null,
      percentOfPeak: null,
    };
    expect(toApiSnowSeason(sampleSeasonBody({ summary }))?.summary).toMatchObject({
      percentOfNormal: null,
      usualPeak: null,
      percentOfPeak: null,
    });
  });

  const summary = (change: Record<string, unknown>) => ({
    summary: { ...sampleSeasonBody().summary, ...change },
  });
  const day = (i: number, change: Record<string, unknown>) => ({
    days: sampleSeasonDays().map((d, at) => (at === i ? { ...d, ...change } : d)),
  });
  it.each([
    ["an http station link", { station: { ...station, url: "http://wcc.sc.egov.usda.gov/713" } }],
    ["a station link elsewhere", { station: { ...station, url: "https://example.com/713" } }],
    [
      "a look-alike of the province's site",
      withUrl(BC_PARTS, "https://notgov.bc.ca/") as Record<string, unknown>,
    ],
    ["another network's link", { station: { ...station, url: BC_PARTS.station.url } }],
    ["a source link elsewhere", { source: { name: "x", url: "https://x.com", attribution: "" } }],
    ["a network Medi doesn't know", { station: { ...station, network: "Other" } }],
    ["a station past 50 miles", { station: { ...station, distanceMiles: 51 } }],
    ["no station name", { station: { ...station, name: " " } }],
    ["a normal that is no median", { normal: { kind: "mean", period: "1991-2020", years: null } }],
    ["a normal of no years", { normal: { kind: "median", period: "all", years: 0 } }],
    ["water as text", summary({ waterInches: "11.8" })],
    ["no percent and no reason", summary({ percentOfNormal: null })],
    ["a peak on February 30", summary({ usualPeak: { waterInches: 25, month: 2, day: 30 } })],
    ["a label for another season", { seasonLabel: "2025-26" }],
    ["a day missing", { days: sampleSeasonDays().slice(0, -1) }],
    ["a day out of order", day(5, { date: "2026-10-05" })],
    ["a day below 0", day(5, { waterInches: -1 })],
    ["a day with no water field", day(5, { waterInches: undefined })],
    ["a day of 900 inches", day(5, { highestInches: 900 })],
    [
      "the same past season twice",
      { pastSeasons: [2026, 2026].map((s) => samplePastSeason(s, 20)) },
    ],
    ["a past season that is this one", { pastSeasons: [samplePastSeason(2027, 20)] }],
    [
      "a past season cut short",
      { pastSeasons: [samplePastSeason(2026, 20, { waterInches: [1, 2] })] },
    ],
    [
      "more past seasons than the API sends",
      { pastSeasons: Array.from({ length: 21 }, (_, i) => samplePastSeason(2026 - i, 20)) },
    ],
  ])("Given %s_ThenTheWholeAnswerIsUnreadable", (_name, change) => {
    expect(toApiSnowSeason(sampleSeasonBody(change))).toBeUndefined();
  });
});

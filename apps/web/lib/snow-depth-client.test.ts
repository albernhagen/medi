import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, SignedOutError, toApiSnowDepth } from "./medi-api-client";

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

const json = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));

// The shape docs/features/snow-depth.md gives, cut to three days.
const body = (change: Record<string, unknown> = {}) => ({
  station: {
    id: "713",
    triplet: "713:CO:SNTL",
    name: "Red Mountain Pass",
    elevation: 11060,
    latitude: 37.89168,
    longitude: -107.71389,
    distance: 0.5,
    url: "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713",
  },
  days: [
    { date: "2026-12-25", depth: 43 },
    { date: "2026-12-26", depth: 44 },
    { date: "2026-12-27", depth: null },
  ],
  latest: { date: "2026-12-26", depth: 44 },
  units: { depth: "in", elevation: "ft", distance: "mi" },
  source: { name: "USDA NRCS SNOTEL", url: "https://wcc.sc.egov.usda.gov/" },
  fetchedAt: "2026-12-27T15:00:00Z",
  ...change,
});

describe("getSnowDepth", () => {
  it("GivenAStation_ThenCallsTheRouteAndKeepsTheStationAndDays", async () => {
    const { fetch, api } = client(() => json(body()));
    expect(await api.getSnowDepth(coords)).toEqual({
      ok: true,
      depth: {
        station: {
          id: "713",
          name: "Red Mountain Pass",
          elevation: 11060,
          distance: 0.5,
          url: "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713",
        },
        days: [
          { date: "2026-12-25", depth: 43 },
          { date: "2026-12-26", depth: 44 },
          { date: "2026-12-27", depth: null },
        ],
      },
    });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/snow/depth?latitude=37.8989&longitude=-107.7128");
    expect(init?.cache).toBe("no-store");
    expect(init?.signal).toBeInstanceOf(AbortSignal);
  });

  it("GivenNoStation_ThenNoStation", async () => {
    const { api } = client(() => json({ error: "none", code: "no_station" }, 404));
    expect(await api.getSnowDepth(coords)).toEqual({ ok: false, failure: "no_station" });
  });

  it.each([
    ["502", () => json({ code: "source_failed" }, 502)],
    ["404 without the code", () => json({ error: "not found" }, 404)],
    ["timeout", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
    ["odd shape", () => json({ station: null })],
  ])("Given %s_ThenUnavailable", async (_name, respond) => {
    const { api, log } = client(respond);
    expect(await api.getSnowDepth(coords)).toEqual({ ok: false, failure: "unavailable" });
    expect(log).toHaveBeenCalled();
  });

  it("GivenARefusedSession_ThenThrowsSignedOut", async () => {
    const { api } = client(() => json({ code: "unauthenticated" }, 401));
    await expect(api.getSnowDepth(coords)).rejects.toBeInstanceOf(SignedOutError);
  });
});

/** `count` real calendar days in a row from `first`. */
const daysFrom = (first: string, count: number) =>
  Array.from({ length: count }, (_, i) => ({
    date: new Date(Date.parse(`${first}T00:00:00Z`) + i * 86_400_000).toISOString().slice(0, 10),
    depth: 1,
  }));

describe("toApiSnowDepth", () => {
  const station = body().station;
  it.each([
    ["a link off the NRCS site", { station: { ...station, url: "https://example.com/713" } }],
    ["an http link", { station: { ...station, url: "http://wcc.sc.egov.usda.gov/713" } }],
    ["no name", { station: { ...station, name: " " } }],
    ["a negative distance", { station: { ...station, distance: -1 } }],
    ["a negative depth", { days: [{ date: "2026-12-26", depth: -2 }] }],
    ["a depth as text", { days: [{ date: "2026-12-26", depth: "44" }] }],
    ["a day that isn't a date", { days: [{ date: "Dec 26", depth: 44 }] }],
    [
      "days out of order",
      {
        days: [
          { date: "2026-12-26", depth: 44 },
          { date: "2026-12-25", depth: 43 },
        ],
      },
    ],
    [
      "a skipped date",
      {
        days: [
          { date: "2026-12-24", depth: 43 },
          { date: "2026-12-26", depth: 44 },
        ],
      },
    ],
    [
      "a repeated date",
      {
        days: [
          { date: "2026-12-26", depth: 43 },
          { date: "2026-12-26", depth: 44 },
        ],
      },
    ],
    [
      "a date that isn't on the calendar",
      {
        days: [
          { date: "2026-02-28", depth: 43 },
          { date: "2026-02-29", depth: 44 },
        ],
      },
    ],
    ["no days", { days: [] }],
    ["too many days", { days: daysFrom("2026-01-01", 61) }],
  ])("Given %s_ThenUnreadable", (_name, change) => {
    expect(toApiSnowDepth(body(change))).toBeUndefined();
  });

  it("GivenTheMostDaysInARowOverANewYear_ThenKeepsThemAll", () => {
    const days = daysFrom("2026-12-01", 60);
    expect(days[59]!.date).toBe("2027-01-29");
    expect(toApiSnowDepth(body({ days }))?.days).toEqual(days);
  });
});

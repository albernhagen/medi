import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, SignedOutError, toApiForecastAccuracy } from "./medi-api-client";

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

const station = {
  id: "713",
  name: "Red Mountain Pass",
  elevation: 11060,
  distance: 0.5,
  url: "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713",
};

const nbm = {
  model: "NcepNbmConus",
  name: "NBM",
  days: 52,
  meanError: 0.02,
  meanAbsoluteError: 0.11,
};

// The shape docs/features/forecast-accuracy.md proposes for the API.
const body = (change: Record<string, unknown> = {}) => ({
  station: { ...station, triplet: "713:CO:SNTL", latitude: 37.89, longitude: -107.71 },
  from: "2026-10-30",
  to: "2026-12-28",
  models: [nbm, { ...nbm, model: "GfsSeamless", name: "GFS", meanError: -0.05 }],
  units: { water: "in" },
  ...change,
});

describe("getForecastAccuracy", () => {
  it("GivenScores_ThenCallsTheRouteAndKeepsTheStationPeriodAndModels", async () => {
    const { fetch, api } = client(() => json(body()));
    expect(await api.getForecastAccuracy(coords)).toEqual({
      ok: true,
      accuracy: {
        station: { ...station, network: "SNOTEL" },
        from: "2026-10-30",
        to: "2026-12-28",
        models: [nbm, { ...nbm, model: "GfsSeamless", name: "GFS", meanError: -0.05 }],
      },
    });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/weather/accuracy?latitude=37.8989&longitude=-107.7128");
    expect(init?.cache).toBe("no-store");
    expect(init?.signal).toBeInstanceOf(AbortSignal);
  });

  it.each(["no_station", "not_enough_data"] as const)(
    "Given404%s_ThenThatFailure",
    async (code) => {
      const { api } = client(() => json({ error: "none", code }, 404));
      expect(await api.getForecastAccuracy(coords)).toEqual({ ok: false, failure: code });
    },
  );

  it("GivenTheRouterFindsNoRoute_ThenUnavailable", async () => {
    const { api, log } = client(() =>
      Promise.resolve(new Response("404 page not found", { status: 404 })),
    );
    expect(await api.getForecastAccuracy(coords)).toEqual({ ok: false, failure: "unavailable" });
    expect(log).toHaveBeenCalledWith("forecast accuracy returned HTTP 404");
  });

  it.each([
    ["502", () => json({ code: "source_failed" }, 502)],
    ["404 with another code", () => json({ code: "not_covered" }, 404)],
    ["timeout", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
    ["odd shape", () => json({ station: null })],
  ])("Given %s_ThenUnavailable", async (_name, respond) => {
    const { api, log } = client(respond);
    expect(await api.getForecastAccuracy(coords)).toEqual({ ok: false, failure: "unavailable" });
    expect(log).toHaveBeenCalled();
  });

  it("GivenARefusedSession_ThenThrowsSignedOut", async () => {
    const { api } = client(() => json({ code: "unauthenticated" }, 401));
    await expect(api.getForecastAccuracy(coords)).rejects.toBeInstanceOf(SignedOutError);
  });
});

describe("toApiForecastAccuracy", () => {
  it("GivenNoModels_ThenKeepsTheStationSoThePageCanSayNotEnoughData", () => {
    expect(toApiForecastAccuracy(body({ models: [] }))?.models).toEqual([]);
  });

  it("GivenABritishColumbiaStation_ThenItsNetworkAndItsLinkOnOpenCanada", () => {
    const bcUrl = "https://open.canada.ca/data/en/dataset/3a34bdd1-61b2-4687-8b55-c5db5e13ff50";
    const got = toApiForecastAccuracy(
      body({ station: { ...station, id: "2A06P", network: "BC snow station", url: bcUrl } }),
    );
    expect(got?.station.network).toBe("BC snow station");
    expect(got?.station.url).toBe(bcUrl);
  });

  it("GivenAFullSixtyDays_ThenReadable", () => {
    expect(toApiForecastAccuracy(body({ from: "2026-10-30", to: "2026-12-28" }))).toBeDefined();
  });

  it.each([
    ["a link off the NRCS site", { station: { ...station, url: "https://example.com/713" } }],
    ["an http link", { station: { ...station, url: "http://wcc.sc.egov.usda.gov/713" } }],
    ["an unknown network", { station: { ...station, network: "Alberta" } }],
    [
      "a BC station linking to the NRCS site",
      { station: { ...station, network: "BC snow station" } },
    ],
    [
      "a SNOTEL station linking to open.canada.ca",
      { station: { ...station, network: "SNOTEL", url: "https://open.canada.ca/data" } },
    ],
    ["no station name", { station: { ...station, name: " " } }],
    ["a period that ends first", { from: "2026-12-28", to: "2026-10-30" }],
    ["a period over 61 days", { from: "2026-10-01", to: "2026-12-28" }],
    ["a date that isn't on the calendar", { from: "2026-02-30", to: "2026-03-10" }],
    ["a date as words", { from: "Oct 30" }],
    ["more scored days than the period", { models: [{ ...nbm, days: 70 }] }],
    ["fractional days", { models: [{ ...nbm, days: 1.5 }] }],
    ["a negative miss", { models: [{ ...nbm, meanAbsoluteError: -0.1 }] }],
    ["a miss as text", { models: [{ ...nbm, meanAbsoluteError: "0.1" }] }],
    ["a huge lean", { models: [{ ...nbm, meanError: 1_000 }] }],
    ["no model name", { models: [{ ...nbm, name: "" }] }],
    ["a model twice", { models: [nbm, nbm] }],
    [
      "too many models",
      { models: Array.from({ length: 21 }, (_, i) => ({ ...nbm, model: `m${i}` })) },
    ],
  ])("Given %s_ThenUnreadable", (_name, change) => {
    expect(toApiForecastAccuracy(body(change))).toBeUndefined();
  });
});

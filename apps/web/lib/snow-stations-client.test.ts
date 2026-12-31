import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, SignedOutError, toNearbyStations } from "./medi-api-client";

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

// The shape docs/features/snow-stations.md gives.
const station = (change: Record<string, unknown> = {}) => ({
  id: "713",
  network: "SNOTEL",
  name: "Red Mountain Pass",
  elevationFeet: 11060,
  distanceMiles: 0.5,
  latitude: 37.89168,
  longitude: -107.71389,
  url: "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713",
  date: "2026-12-28",
  readingAt: "2026-12-29T08:00:00Z",
  depthInches: 43,
  newSnow24hInches: 1,
  newSnow3dInches: 4,
  newSnow7dInches: 9,
  waterInches: 12.4,
  airTempF: -3,
  ...change,
});
const BC_CREDIT =
  "Contains information licensed under the Open Government Licence - British Columbia.";
const bcStation = station({
  id: "2B08P",
  network: "BC snow station",
  url: "https://open.canada.ca/data/en/dataset/3a34bdd1",
});
const sources = (bcStatus: string) => [
  { network: "SNOTEL", name: "USDA", url: "https://x.test/", attribution: "", status: "ok" },
  { network: "BC snow station", name: "BC", attribution: BC_CREDIT, status: bcStatus },
];

describe("getNearbyStations", () => {
  it("GivenStations_ThenCallsTheRouteAndKeepsEachInOrder", async () => {
    const { fetch, api } = client(() =>
      json({ stations: [station(), station({ id: "2", name: "Other", depthInches: 9 })] }),
    );
    expect(await api.getNearbyStations(coords)).toEqual({
      ok: true,
      stations: [station(), station({ id: "2", name: "Other", depthInches: 9 })],
      unavailable: [],
      sourceFailed: false,
      attributions: [],
    });
    expect(fetch.mock.calls[0]![0]).toBe(
      "http://api:8080/snow/stations?latitude=37.8989&longitude=-107.7128",
    );
  });

  it("GivenNoStationInRange_ThenOkWithNoStation", async () => {
    const { api } = client(() => json({ stations: [], unavailable: [] }));
    expect(await api.getNearbyStations(coords)).toEqual({
      ok: true,
      stations: [],
      unavailable: [],
      sourceFailed: false,
      attributions: [],
    });
  });

  it.each([
    ["502", () => json({ code: "source_failed" }, 502)],
    ["timeout", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
    ["odd shape", () => json({ stations: "none" })],
  ])("Given %s_ThenNotOk", async (_name, respond) => {
    const { api } = client(respond);
    expect(await api.getNearbyStations(coords)).toEqual({ ok: false });
  });

  it("GivenTheRateLimit_ThenSaysHowLongToWait", async () => {
    const { api } = client(() =>
      Promise.resolve(
        new Response(JSON.stringify({ code: "rate_limited" }), {
          status: 429,
          headers: { "retry-after": "40" },
        }),
      ),
    );
    expect(await api.getNearbyStations(coords)).toEqual({
      ok: false,
      failure: "rate_limited",
      retryAfterSeconds: 40,
    });
  });

  it("GivenASignedOutSession_ThenThrowsSignedOut", async () => {
    const { api } = client(() => json({ code: "unauthenticated" }, 401));
    await expect(api.getNearbyStations(coords)).rejects.toBeInstanceOf(SignedOutError);
  });
});

describe("toNearbyStations", () => {
  it("GivenNullReadings_ThenKeepsThemNull", () => {
    const none = {
      readingAt: null,
      depthInches: null,
      newSnow24hInches: null,
      newSnow3dInches: null,
      newSnow7dInches: null,
      waterInches: null,
      airTempF: null,
    };
    expect(toNearbyStations({ stations: [station(none)] })?.stations).toEqual([station(none)]);
  });

  it.each([undefined, "yesterday", 5])("GivenAReadingTimeOf %s_ThenNoneAndTheRestStays", (at) => {
    const [read] = toNearbyStations({ stations: [station({ readingAt: at })] })!.stations;
    expect(read).toEqual(station({ readingAt: null }));
  });

  it("GivenABritishColumbiaStation_ThenItsLicenceStatementComesWithIt_ElseNot", () => {
    const body = { sources: sources("ok") };
    expect(toNearbyStations({ ...body, stations: [bcStation] })?.attributions).toEqual([BC_CREDIT]);
    expect(toNearbyStations({ ...body, stations: [station()] })?.attributions).toEqual([]);
  });

  it("GivenStationsOrASourceThatDidntAnswer_ThenSaysSo", () => {
    expect(
      toNearbyStations({
        stations: [],
        unavailable: [{ id: "538", name: "Idarado" }],
        sources: sources("failed"),
      }),
    ).toMatchObject({ unavailable: ["Idarado"], sourceFailed: true });
  });

  it.each([
    ["no list", {}],
    ["a nameless station", { stations: [station({ name: " " })] }],
    ["a negative depth", { stations: [station({ depthInches: -1 })] }],
    ["a text depth", { stations: [station({ depthInches: "43" })] }],
    ["a huge new snow", { stations: [station({ newSnow24hInches: 1e6 })] }],
    ["an unknown network", { stations: [station({ network: "XYZ" })] }],
    ["a link off the network's site", { stations: [station({ url: "https://evil.test/" })] }],
    ["a script link", { stations: [station({ url: "javascript:alert(1)" })] }],
    ["a place off the world", { stations: [station({ latitude: 91 })] }],
    ["no distance", { stations: [station({ distanceMiles: undefined })] }],
    ["a text temperature", { stations: [station({ airTempF: "14" })] }],
    ["an impossible temperature", { stations: [station({ airTempF: 900 })] }],
    ["an odd station after a good one", { stations: [station(), station({ waterInches: -1 })] }],
    ["a day that doesn't exist", { stations: [station({ date: "2026-02-30" })] }],
    ["too many stations", { stations: Array.from({ length: 7 }, () => station()) }],
    ["a non-object station", { stations: [3] }],
    ["no reading date", { stations: [station({ date: undefined })] }],
    ["a reading date that isn't a day", { stations: [station({ date: "yesterday" })] }],
  ])("Given %s_ThenUnreadable", (_name, body) => {
    expect(toNearbyStations(body)).toBeUndefined();
  });
});

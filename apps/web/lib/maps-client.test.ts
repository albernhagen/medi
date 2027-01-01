import { NextRequest } from "next/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { GET as pointRoute } from "../app/forecast/maps/point/route";
import { GET as tileRoute } from "../app/forecast/maps/snow/[layer]/[z]/[x]/[y]/route";
import { GET as stationsRoute } from "../app/forecast/maps/stations/route";
import { mapStationsBody, snowPointBody } from "../app/forecast/maps-sample";
import { snowPointFromBrowser, stationsFromBrowser } from "./maps-client";
import {
  createMediApiClient,
  MAP_STATIONS_MAX,
  SignedOutError,
  SNOW_TILE_MAX_BYTES,
  toMapStations,
  toSnowPoint,
} from "./medi-api-client";

// The Maps view's way to the API and back (MEDI-811): the API's client, Medi's own three routes and the
// browser's calls to two of them.

type Call = (url: string, init?: RequestInit) => Promise<Response>;
const AT = { latitude: 39.1, longitude: -107.6 };
const PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 1, 2, 3]);
const json = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  Promise.resolve(new Response(JSON.stringify(body), { status, headers }));
const png = (bytes = PNG) => Promise.resolve(new Response(bytes));
const limited = () => json({ code: "rate_limited" }, 429, { "retry-after": "40" });
const LIMITED = { ok: false, failure: "rate_limited", retryAfterSeconds: 40 };
const client = (respond: Call) => {
  const fetch = vi.fn<Call>(respond);
  return { fetch, api: createMediApiClient({ baseUrl: "http://api", fetch, token: "t" }) };
};
const TILE = { layer: "water", z: 7, x: 25, y: 49 } as const;

describe("the API's answers", () => {
  it("GivenASnowPicture_ThenItsBytes_AndOnlyAPngCounts", async () => {
    const { api, fetch } = client(() => png());
    expect(await api.getSnowTile(TILE)).toEqual({ ok: true, png: PNG });
    expect(fetch.mock.calls[0]![0]).toBe("http://api/snow/map/water/7/25/49");
    expect(fetch.mock.calls[0]![1]!.headers).toMatchObject({
      accept: "image/png",
      authorization: "Bearer t",
    });
    const large = new Uint8Array(SNOW_TILE_MAX_BYTES + 1);
    large.set(PNG);
    for (const answer of [
      () => Promise.resolve(new Response("<html>Service unavailable</html>")),
      () => png(large),
      () => json({ code: "source_failed" }, 502),
      () => Promise.reject(new DOMException("t", "TimeoutError")),
    ]) {
      expect(await client(answer).api.getSnowTile(TILE)).toEqual({ ok: false });
    }
    expect(await client(limited).api.getSnowTile(TILE)).toEqual(LIMITED);
  });

  it("GivenNoaasNumbersAtAPoint_ThenTheyAreRead_AndMissingDataStaysNull", async () => {
    const { api, fetch } = client(() => json(snowPointBody({ depthInches: null })));
    expect(await api.getSnowPoint(AT)).toEqual({
      ok: true,
      point: {
        depthInches: null,
        waterInches: 11.73,
        depthValidAt: "2026-12-31T12:00:00.000Z",
        waterValidAt: "2026-12-30T12:00:00.000Z",
        source: { name: "NOAA NOHRSC", url: "https://www.nohrsc.noaa.gov/nsa/" },
      },
    });
    expect(fetch.mock.calls[0]![0]).toBe(
      "http://api/snow/map/point?latitude=39.1&longitude=-107.6",
    );
    expect(await client(limited).api.getSnowPoint(AT)).toEqual(LIMITED);
    expect(await client(() => json({}, 502)).api.getSnowPoint(AT)).toEqual({ ok: false });
    expect(await client(() => json({})).api.getSnowPoint(AT)).toEqual({ ok: false });
  });

  it.each([
    ["a negative depth", { depthInches: -9999 }],
    ["no depth field", { depthInches: undefined }],
    ["text for water", { waterInches: "11" }],
    ["a time that isn't one", { depthValidAt: "soon" }],
    ["a source that isn't https", { source: { name: "NOAA", url: "javascript:alert(1)" } }],
  ])("GivenAnOddPoint_With %s_ThenItIsUnreadable", (_name, change) => {
    expect(toSnowPoint(snowPointBody(change))).toBeUndefined();
  });

  it("GivenStations_ThenEachIsRead_AndAnOddOneIsLeftOutAndSaid", async () => {
    const { api, fetch } = client(() => json(mapStationsBody()));
    const result = await api.getMapStations(AT);
    expect(fetch.mock.calls[0]![0]).toBe(
      "http://api/snow/stations/map?latitude=39.1&longitude=-107.6",
    );
    expect(result).toMatchObject({ ok: true, sourceFailed: false, attributions: [] });
    const { stations } = toMapStations(mapStationsBody())!;
    expect(stations).toHaveLength(3);
    expect(stations[2]).toMatchObject({ depthInches: null, elevationFeet: null });

    const body = mapStationsBody();
    const odd = (change: object) => ({
      ...body,
      stations: [{ ...body.stations[0], ...change }, body.stations[1]],
    });
    for (const change of [
      { url: "https://evil.example/" },
      { depthInches: "44" },
      { latitude: 91 },
      { date: "yesterday" },
      { network: "Other" },
    ]) {
      const read = toMapStations(odd(change))!;
      expect(read.stations.map((s) => s.id)).toEqual(["5678"]);
      expect(read.sourceFailed).toBe(true);
    }
    expect(toMapStations({})).toBeUndefined();
    const many = Array.from({ length: MAP_STATIONS_MAX + 1 }, () => body.stations[0]);
    expect(toMapStations({ ...body, stations: many })).toBeUndefined();
    expect(await client(limited).api.getMapStations(AT)).toEqual(LIMITED);
    expect(await client(() => json({}, 502)).api.getMapStations(AT)).toEqual({ ok: false });
  });

  it("GivenABritishColumbiaStation_ThenItsLicenceComesWithIt_AndNotWithoutIt", () => {
    const body = mapStationsBody();
    const sources = [{ network: "BC snow station", attribution: "Licensed.", status: "ok" }];
    const bc = {
      ...body.stations[0],
      network: "BC snow station",
      url: "https://open.canada.ca/data/en/dataset/abc",
    };
    expect(toMapStations({ stations: [bc], sources })!.attributions).toEqual(["Licensed."]);
    expect(toMapStations({ ...body, sources })!.attributions).toEqual([]);
  });

  it("GivenASessionTheApiRefuses_ThenItThrows", async () => {
    const { api } = client(() => json({ code: "unauthenticated" }, 401));
    await expect(api.getSnowPoint(AT)).rejects.toBeInstanceOf(SignedOutError);
    await expect(api.getSnowTile(TILE)).rejects.toBeInstanceOf(SignedOutError);
  });
});

describe("Medi's own routes", () => {
  const fetch = vi.fn<Call>();
  beforeEach(() => {
    fetch.mockReset();
    vi.stubEnv("MEDI_API_URL", "http://api");
    vi.stubGlobal("fetch", fetch);
    vi.spyOn(console, "error").mockImplementation(() => {});
  });
  afterEach(() => {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });
  const request = (path: string, signedIn = true) =>
    new NextRequest(`http://medi/forecast/maps${path}`, {
      headers: signedIn ? { cookie: "medi_session=token-1" } : {},
    });
  const tile = (named: object = {}, signedIn = true) =>
    tileRoute(request("/snow", signedIn), {
      params: Promise.resolve({ layer: "depth", z: "7", x: "25", y: "49", ...named }),
    });

  it("GivenATile_ThenThePictureKeptByTheBrowserAloneForAnHour", async () => {
    fetch.mockImplementation(() => png());
    const response = await tile();
    expect(response.status).toBe(200);
    expect(Object.fromEntries(response.headers)).toMatchObject({
      "content-type": "image/png",
      "cache-control": "private, max-age=3600",
      "x-content-type-options": "nosniff",
    });
    expect(new Uint8Array(await response.arrayBuffer())).toEqual(PNG);
    expect(fetch.mock.calls[0]![0]).toBe("http://api/snow/map/depth/7/25/49");
  });

  it("GivenABadTileOrNoSession_ThenTheApiIsNotAsked", async () => {
    expect((await tile({ z: "9" })).status).toBe(400);
    expect((await tile({ layer: "..%2Fme" })).status).toBe(400);
    expect((await tile({}, false)).status).toBe(401);
    expect(fetch).not.toHaveBeenCalled();
  });

  it("GivenAPictureThatFails_ThenTheMapHearsIt_AndNothingIsKept", async () => {
    for (const [answer, status] of [
      [() => json({ code: "source_failed" }, 502), 502],
      [limited, 429],
      [() => json({ code: "unauthenticated" }, 401), 401],
    ] as const) {
      fetch.mockImplementation(answer);
      const response = await tile();
      expect(response.status).toBe(status);
      expect(response.headers.get("cache-control")).toBe("private, no-store");
      if (status === 429) expect(response.headers.get("retry-after")).toBe("40");
    }
  });

  it.each([
    ["point", pointRoute, "/snow/map/point", snowPointBody],
    ["stations", stationsRoute, "/snow/stations/map", mapStationsBody],
  ] as const)(
    "GivenThe%sRoute_ThenItChecksThePointAndAnswersJson",
    async (name, get, api, body) => {
      fetch.mockImplementation(() => json(body()));
      const good = await get(request(`/${name}?latitude=39.1&longitude=-107.6`));
      expect(good.headers.get("cache-control")).toBe("private, no-store");
      expect(await good.json()).toMatchObject({ ok: true });
      expect(fetch.mock.calls.map(([url]) => new URL(url).pathname)).toEqual([api]);
      fetch.mockClear();
      for (const query of ["", "latitude=91&longitude=0", "latitude=39.1&longitude=1e2"]) {
        expect((await get(request(`/${name}?${query}`))).status).toBe(400);
      }
      expect((await get(request(`/${name}?latitude=39&longitude=-107`, false))).status).toBe(401);
      expect(fetch).not.toHaveBeenCalled();
      fetch.mockImplementation(() => json({ code: "unauthenticated" }, 401));
      expect((await get(request(`/${name}?latitude=39&longitude=-107`))).status).toBe(401);
    },
  );
});

describe("the browser's calls", () => {
  const signal = new AbortController().signal;
  it("GivenAnAnswer_ThenItIsPassedOn_AndAFailureOrAnOddBodyIsNot", async () => {
    const fetch = vi.fn<Call>(() => json({ ok: true, point: { depthInches: 1 } }));
    expect(await snowPointFromBrowser(fetch, AT, signal)).toMatchObject({ ok: true });
    expect(fetch.mock.calls[0]![0]).toBe("/forecast/maps/point?latitude=39.1&longitude=-107.6");
    // Another route's body isn't this one's.
    expect(await stationsFromBrowser(fetch, AT, signal)).toEqual({ ok: false });
    expect(await snowPointFromBrowser(() => json(LIMITED), AT, signal)).toEqual(LIMITED);
    for (const answer of [
      () => json({}, 500),
      () => json(null),
      () => Promise.resolve(new Response("<html>")),
      () => Promise.reject(new TypeError("offline")),
    ]) {
      expect(await snowPointFromBrowser(answer, AT, signal)).toEqual({ ok: false });
    }
  });

  it("GivenASessionThatEnded_ThenItSaysSo", async () => {
    expect(await snowPointFromBrowser(() => json({}, 401), AT, signal)).toBe("signed_out");
    const moved = Object.defineProperty(new Response("<html>"), "redirected", { value: true });
    expect(await stationsFromBrowser(async () => moved, AT, signal)).toBe("signed_out");
  });
});

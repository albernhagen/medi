import { NextRequest } from "next/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { GET as pointRoute } from "./point/route";
import { GET as stationsRoute } from "./stations/route";
import { GET as tileRoute } from "./tiles/[layer]/[z]/[x]/[y]/route";

// The Maps view's three web routes (MEDI-811), over a stand-in for the API.
const PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 9]);
let asked: { url: string; authorization: string | undefined }[] = [];

function api(answer: () => Response) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: { headers?: Record<string, string> }) => {
      asked.push({ url, authorization: init?.headers?.authorization });
      return answer();
    }),
  );
}
beforeEach(() => {
  asked = [];
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.spyOn(console, "error").mockImplementation(() => {});
});
afterEach(() => {
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const request = (path: string, signedIn = true) =>
  new NextRequest(`http://medi.test${path}`, {
    headers: signedIn ? { cookie: "medi_session=token-1" } : {},
  });
const tile = (change: object = {}, signedIn = true) =>
  tileRoute(request("/forecast/maps/tiles/depth/7/25/49", signedIn), {
    params: Promise.resolve({ layer: "depth", z: "7", x: "25", y: "49", ...change }),
  });
const AT = "?latitude=37.9&longitude=-107.7";

describe("the Maps view's web routes", () => {
  it.each([
    ["point", () => pointRoute(request(`/forecast/maps/point${AT}`, false))],
    ["stations", () => stationsRoute(request(`/forecast/maps/stations${AT}`, false))],
    ["tiles", () => tile({}, false)],
  ])("GivenNoSession_WhenAskedFor %s_Then401AndNoCall", async (_name, ask) => {
    api(() => new Response(PNG));
    expect((await ask()).status).toBe(401);
    expect(asked).toEqual([]);
  });

  it.each([
    ["point", () => pointRoute(request("/forecast/maps/point?latitude=91&longitude=0"))],
    ["stations", () => stationsRoute(request("/forecast/maps/stations"))],
    ["a layer", () => tile({ layer: "../areas" })],
    ["a zoom", () => tile({ z: "9" })],
    ["a column", () => tile({ x: "128" })],
  ])("GivenABad %s_Then400AndNoCall", async (_name, ask) => {
    api(() => new Response(PNG));
    expect((await ask()).status).toBe(400);
    expect(asked).toEqual([]);
  });

  it("GivenATile_ThenThePictureWhichOnlyThisBrowserKeepsForAnHour", async () => {
    api(() => new Response(PNG));
    const response = await tile();
    expect(response.status).toBe(200);
    expect(Object.fromEntries(response.headers)).toEqual({
      "content-type": "image/png",
      "cache-control": "private, max-age=3600",
      "x-content-type-options": "nosniff",
    });
    expect([...new Uint8Array(await response.arrayBuffer())]).toEqual([...PNG]);
    expect(asked).toEqual([
      { url: "http://api:8080/snow/map/depth/7/25/49", authorization: "Bearer token-1" },
    ]);
  });

  it.each([
    ["the limit", '{"code":"rate_limited"}', 429, 429, "40"],
    ["a failure at NOAA", '{"code":"source_failed"}', 502, 502, null],
    ["a page that isn't a picture", "<html>", 200, 502, null],
    ["an ended session", '{"code":"unauthenticated"}', 401, 401, null],
  ])("GivenATileWith %s_ThenThatStatusAndNothingIsKept", async (_n, body, from, to, wait) => {
    api(() => new Response(body, { status: from, headers: { "retry-after": "40" } }));
    const response = await tile();
    expect(response.status).toBe(to);
    expect(response.headers.get("cache-control")).toBe("private, no-store");
    expect(response.headers.get("retry-after")).toBe(wait);
  });

  it("GivenAPointAndStations_ThenTheCheckedAnswersAsJson", async () => {
    const snow = { depthInches: 3, waterInches: 1 };
    const at = "2026-12-31T12:00:00Z";
    api(() => Response.json({ ...snow, depthValidAt: at, waterValidAt: at, extra: "left out" }));
    const point = await pointRoute(request(`/forecast/maps/point${AT}`));
    expect(await point.json()).toEqual({
      ok: true,
      snow: { ...snow, depthValidAt: at, waterValidAt: at },
    });
    api(() => Response.json({ stations: [], sources: [] }));
    const stations = await stationsRoute(request(`/forecast/maps/stations${AT}`));
    expect(await stations.json()).toMatchObject({ ok: true, stations: [] });
    expect(asked.map(({ url }) => new URL(url).pathname)).toEqual([
      "/snow/map/point",
      "/snow/stations/map",
    ]);
  });
});

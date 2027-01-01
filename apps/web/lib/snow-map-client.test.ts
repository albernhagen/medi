import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, SignedOutError } from "./medi-api-client";

// The API's three routes for the Maps view (MEDI-811), whose answers are untrusted.
const AT = { latitude: 37.8989, longitude: -107.7128 };
const PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 1, 2, 3]);
const TILE = { layer: "depth", z: 7, x: 25, y: 49 } as const;

function client(body: BodyInit, status = 200, headers: Record<string, string> = {}) {
  const fetch = vi.fn<(url: string) => Promise<Response>>(
    async () => new Response(body, { status, headers }),
  );
  return { fetch, api: createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "t" }) };
}
const limited = ['{"code":"rate_limited"}', 429, { "retry-after": "40" }] as const;
const LIMITED = { ok: false, failure: "rate_limited", retryAfterSeconds: 40 };

describe("getSnowTile", () => {
  it("GivenAPicture_ThenItsBytesFromTheOnePath", async () => {
    const { api, fetch } = client(PNG);
    const result = await api.getSnowTile(TILE);
    expect(result.ok && [...new Uint8Array(result.picture)]).toEqual([...PNG]);
    expect(fetch.mock.calls[0]![0]).toBe("http://api:8080/snow/map/depth/7/25/49");
  });

  it("GivenAnythingElse_ThenNoPicture", async () => {
    expect(await client("<html>broken</html>").api.getSnowTile(TILE)).toEqual({ ok: false });
    expect(await client("").api.getSnowTile(TILE)).toEqual({ ok: false });
    expect(await client('{"code":"source_failed"}', 502).api.getSnowTile(TILE)).toEqual({
      ok: false,
    });
    expect(await client(...limited).api.getSnowTile(TILE)).toEqual(LIMITED);
    await expect(
      client('{"code":"unauthenticated"}', 401).api.getSnowTile(TILE),
    ).rejects.toBeInstanceOf(SignedOutError);
  });
});

describe("getSnowPoint", () => {
  const body = {
    depthInches: 34.25,
    waterInches: null,
    depthValidAt: "2026-12-31T12:00:00Z",
    waterValidAt: "2026-12-31T06:00:00Z",
  };

  it("GivenANull_ThenItStaysMissing", async () => {
    const { api, fetch } = client(JSON.stringify(body));
    expect(await api.getSnowPoint(AT)).toEqual({ ok: true, snow: body });
    expect(fetch.mock.calls[0]![0]).toBe(
      "http://api:8080/snow/map/point?latitude=37.8989&longitude=-107.7128",
    );
  });

  it.each([
    ["a missing field", { depthInches: undefined }],
    ["a negative depth", { depthInches: -99999 }],
    ["text", { waterInches: "3" }],
    ["no time", { depthValidAt: null }],
  ])("Given %s_ThenTheAnswerIsUnreadable", async (_name, change) => {
    const { api } = client(JSON.stringify({ ...body, ...change }));
    expect(await api.getSnowPoint(AT)).toEqual({ ok: false });
  });

  it("GivenTheLimit_ThenTheWait", async () => {
    expect(await client(...limited).api.getSnowPoint(AT)).toEqual(LIMITED);
  });
});

describe("getMapStations", () => {
  const station = {
    id: "713",
    network: "SNOTEL",
    name: "Red Mountain Pass",
    latitude: 37.89168,
    longitude: -107.71389,
    elevationFeet: null,
    distanceMiles: 0.5,
    depthInches: null,
    newSnow24hInches: 4,
    waterInches: 12.4,
    date: "2026-12-26",
    url: "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713",
  };
  const sources = [
    { network: "SNOTEL", attribution: "", status: "ok" },
    { network: "BC snow station", attribution: "The licence.", status: "failed" },
  ];

  it("GivenStations_ThenEachWithItsMissingValues_AndALicenceOnlyWithItsOwnStations", async () => {
    const { api } = client(JSON.stringify({ stations: [station], sources }));
    expect(await api.getMapStations(AT)).toEqual({
      ok: true,
      stations: [station],
      sourceFailed: true,
      attributions: [],
    });
  });

  it.each([
    ["a link to another site", { url: "https://evil.test/713" }],
    ["a script link", { url: "javascript:alert(1)" }],
    ["a negative depth", { depthInches: -1 }],
    ["no place", { latitude: 120 }],
    ["an unknown network", { network: "MADE UP" }],
  ])("GivenOneWith %s_ThenTheWholeAnswerIsUnreadable", async (_name, change) => {
    const { api } = client(JSON.stringify({ stations: [station, { ...station, ...change }] }));
    expect(await api.getMapStations(AT)).toEqual({ ok: false });
  });

  it("GivenTheLimitOrAFailure_ThenSaysWhich", async () => {
    expect(await client(...limited).api.getMapStations(AT)).toEqual(LIMITED);
    expect(await client("{}", 502).api.getMapStations(AT)).toEqual({ ok: false });
  });
});

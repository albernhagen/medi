import { describe, expect, it, vi } from "vitest";
import { ZONES_MAX, createMediApiClient, toMapZones, toPlaceFacts } from "./medi-api-client";

type Fetch = (url: string, init?: RequestInit) => Promise<Response>;

const api = (respond: Fetch) => {
  const fetch = vi.fn<Fetch>(respond);
  return {
    fetch,
    client: createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "token-1" }),
  };
};
const reply = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  Promise.resolve(new Response(JSON.stringify(body), { status, headers }));

const ring = [
  [-108, 39],
  [-107, 39],
  [-107, 40],
  [-108, 39],
];
const feature = (danger: unknown, id = "2690") => ({
  type: "Feature",
  id,
  geometry: { type: "MultiPolygon", coordinates: [[ring]] },
  properties: {
    center: "Colorado Avalanche Information Center",
    centerId: "CAIC",
    zone: "Grand Mesa",
    source: "avalanche-org",
    danger,
    link: "https://avalanche.state.co.us/",
    validUntil: null,
  },
});
/** GET /avalanche/zones as the API sends it (docs/features/avalanche-zones.md). */
const zonesBody = {
  type: "FeatureCollection",
  features: [feature(3), feature(null, "2691")],
  stale: false,
  fetchedAt: "2026-12-30T16:00:00Z",
  sources: [
    {
      id: "avalanche-org",
      name: "avalanche.org",
      url: "https://avalanche.org/",
      status: "ok",
      fetchedAt: "2026-12-30T16:00:00Z",
    },
    {
      id: "avalanche-canada",
      name: "Avalanche Canada",
      url: "https://avalanche.ca/",
      status: "failed",
      fetchedAt: null,
    },
  ],
};

describe("getAvalancheZones", () => {
  it("GivenARatingForALaterDay_WhenRead_ThenItsDateAndABadDateIsUnreadable", async () => {
    const dated = (ratingDate: unknown) => {
      const zone = feature(2);
      const properties = { ...zone.properties, ratingDate };
      return { ...zonesBody, features: [{ ...zone, properties }] };
    };
    const read = (body: unknown) => api(() => reply(body)).client.getAvalancheZones();
    expect(await read(dated("2027-01-01"))).toMatchObject({
      ok: true,
      zones: [{ ratingDate: "2027-01-01" }],
    });
    expect(await read(dated("tomorrow"))).toEqual({ ok: false });
  });

  it("GivenTheZones_WhenRead_ThenEachZoneWithItsDangerAndTheSources", async () => {
    const { client, fetch } = api(() => reply(zonesBody));
    const result = await client.getAvalancheZones();
    expect(fetch.mock.calls[0]![0]).toBe("http://api:8080/avalanche/zones");
    expect(result).toMatchObject({
      ok: true,
      zones: [
        { id: "2690", zone: "Grand Mesa", danger: 3 },
        { id: "2691", danger: null },
      ],
      sources: [
        { name: "avalanche.org", status: "ok" },
        { name: "Avalanche Canada", status: "failed" },
      ],
    });
  });

  it("GivenBothSourcesFailed_WhenRead_ThenNotOk", async () => {
    const { client } = api(() => reply({ code: "source_unavailable" }, 503));
    expect(await client.getAvalancheZones()).toEqual({ ok: false });
  });

  it("GivenTheRateLimit_WhenRead_ThenRateLimitedWithTheWait", async () => {
    const { client } = api(() => reply({ code: "rate_limited" }, 429, { "Retry-After": "40" }));
    expect(await client.getAvalancheZones()).toEqual({
      ok: false,
      failure: "rate_limited",
      retryAfterSeconds: 40,
    });
  });

  it("GivenAZoneWithALevelOutOfScale_WhenParsed_ThenTheWholeAnswerIsUnreadable", () => {
    expect(toMapZones({ ...zonesBody, features: [feature(0)] })).toBeUndefined();
    expect(toMapZones({ ...zonesBody, features: [feature(6)] })).toBeUndefined();
  });

  it("GivenAPointOutOfRange_WhenParsed_ThenUnreadable", () => {
    const bad = feature(2);
    bad.geometry.coordinates = [[[[-200, 39], ...ring]]];
    expect(toMapZones({ ...zonesBody, features: [bad] })).toBeUndefined();
  });

  it("GivenMoreZonesThanTheCap_WhenParsed_ThenUnreadable", () => {
    const features = Array.from({ length: ZONES_MAX + 1 }, (_, i) => feature(1, String(i)));
    expect(toMapZones({ ...zonesBody, features })).toBeUndefined();
  });

  it("GivenASourceLinkThatIsNotHttps_WhenParsed_ThenUnreadable", () => {
    const sources = [{ ...zonesBody.sources[0], url: "javascript:alert(1)" }];
    expect(toMapZones({ ...zonesBody, sources })).toBeUndefined();
  });
});

describe("lookupPlace", () => {
  /** GET /location/forecast-point as the API sends it. */
  const point = {
    coordinates: { latitude: 39.11539, longitude: -107.6584 },
    elevation: { feet: 10318.2, meters: 3145 },
    elevationSource: "usgs",
    location: {
      name: "Mesa Lakes",
      county: "Mesa County",
      state: "Colorado",
      country: "United States",
      country_code: "us",
    },
    timeZone: "America/Denver",
  };

  it("GivenAPoint_WhenLookedUp_ThenOneCallWithItAndThePlaceNameAndElevation", async () => {
    const { client, fetch } = api(() => reply(point));
    const result = await client.lookupPlace({ latitude: 39.11539, longitude: -107.6584 });
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(fetch.mock.calls[0]![0]).toBe(
      "http://api:8080/location/forecast-point?latitude=39.11539&longitude=-107.6584",
    );
    expect(result).toEqual({ ok: true, place: { name: "Mesa Lakes", elevationFeet: 10318.2 } });
  });

  it("GivenAPointOutsideCoverage_WhenLookedUp_ThenNotCovered", async () => {
    const { client } = api(() => reply({ code: "not_covered" }, 404));
    expect(await client.lookupPlace({ latitude: 51.5, longitude: 0 })).toEqual({
      ok: false,
      failure: "not_covered",
    });
  });

  it("GivenTheLookupFailed_WhenLookedUp_ThenUnavailable", async () => {
    const { client } = api(() => reply({ error: "failed" }, 500));
    expect(await client.lookupPlace({ latitude: 39, longitude: -107 })).toEqual({
      ok: false,
      failure: "unavailable",
    });
  });

  it("GivenNoNameOrElevation_WhenParsed_ThenAnEmptyNameAndNoElevation", () => {
    expect(toPlaceFacts({})).toEqual({ name: "", elevationFeet: null });
    expect(toPlaceFacts("nonsense")).toBeUndefined();
  });
});

import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, toNearbyPlaces } from "./medi-api-client";

const coords = { latitude: 37.8986, longitude: -107.7123 };

function client(respond: () => Promise<Response>) {
  const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(() => respond());
  return {
    fetch,
    api: createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "t", log: vi.fn() }),
  };
}

const json = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  Promise.resolve(new Response(JSON.stringify(body), { status, headers }));

// The shape docs/features/nearby-stations-and-places.md gives.
const place = (change: Record<string, unknown> = {}) => ({
  name: "Red Mountain No 3",
  kind: "peak",
  latitude: 37.9124,
  longitude: -107.7187,
  elevationFeet: 12890,
  distanceMiles: 1,
  bearingDegrees: 340,
  ...change,
});

describe("getNearbyPlaces", () => {
  it("GivenPlaces_ThenCallsTheRouteOnceAndKeepsThem", async () => {
    const { fetch, api } = client(() => json({ places: [place()] }));
    expect(await api.getNearbyPlaces(coords)).toEqual({ ok: true, places: [place()] });
    expect(fetch.mock.calls.map(([url]) => url)).toEqual([
      "http://api:8080/places/around?latitude=37.8986&longitude=-107.7123",
    ]);
  });

  it.each([
    ["503", () => json({ code: "search_unavailable" }, 503), { ok: false }],
    ["timeout", () => Promise.reject(new DOMException("late", "TimeoutError")), { ok: false }],
    ["odd shape", () => json({ places: "none" }), { ok: false }],
    [
      "429",
      () => json({ code: "rate_limited" }, 429, { "retry-after": "40" }),
      { ok: false, failure: "rate_limited", retryAfterSeconds: 40 },
    ],
  ])("Given %s_ThenNotOk", async (_name, respond, want) => {
    expect(await client(respond).api.getNearbyPlaces(coords)).toEqual(want);
  });
});

describe("toNearbyPlaces", () => {
  it("GivenAnUnknownElevation_ThenNull", () => {
    const places = [place({ elevationFeet: null })];
    expect(toNearbyPlaces({ places })).toEqual(places);
  });

  it.each([
    ["no name", place({ name: " " })],
    ["a kind the route never sends", place({ kind: "town" })],
    ["a missing elevation field", place({ elevationFeet: undefined })],
    ["a place off the world", place({ longitude: 200 })],
    ["a negative distance", place({ distanceMiles: -1 })],
    ["a text bearing", place({ bearingDegrees: "north" })],
    ["a non-object", 3],
  ])("Given %s_ThenUnreadable", (_name, odd) => {
    expect(toNearbyPlaces({ places: [place(), odd] })).toBeUndefined();
  });

  it("GivenMoreThanFive_ThenUnreadable", () => {
    expect(toNearbyPlaces({ places: Array.from({ length: 6 }, () => place()) })).toBeUndefined();
  });
});

import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, toSharedPlaces } from "./medi-api-client";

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

// The shape docs/features/place-registry.md gives.
const place = (change: Record<string, unknown> = {}) => ({
  id: "Hq2LmX8sVb1YcT9zP3kR",
  name: "Red Mountain Pass",
  kind: "pass",
  latitude: 37.8986,
  longitude: -107.7123,
  elevationFeet: 11018,
  distanceMiles: 0.31,
  ...change,
});

describe("getSharedPlaces (GET /places/nearby)", () => {
  it("GivenPlaces_ThenCallsTheRouteOnceAndKeepsThem", async () => {
    const { fetch, api } = client(() => json({ places: [place()] }));
    expect(await api.getSharedPlaces(coords)).toEqual({ ok: true, places: [place()] });
    expect(fetch.mock.calls.map(([url]) => url)).toEqual([
      "http://api:8080/places/nearby?latitude=37.8986&longitude=-107.7123",
    ]);
  });

  it.each([
    ["503", () => json({ code: "places_unavailable" }, 503), { ok: false }],
    ["timeout", () => Promise.reject(new DOMException("late", "TimeoutError")), { ok: false }],
    ["odd shape", () => json({ places: "none" }), { ok: false }],
    [
      "429",
      () => json({ code: "rate_limited" }, 429, { "retry-after": "40" }),
      { ok: false, failure: "rate_limited", retryAfterSeconds: 40 },
    ],
  ])("Given %s_ThenNotOk", async (_name, respond, want) => {
    expect(await client(respond).api.getSharedPlaces(coords)).toEqual(want);
  });
});

describe("toSharedPlaces", () => {
  it("GivenAKindMediDoesntKnow_ThenOther", () => {
    expect(toSharedPlaces({ places: [place({ kind: "volcano" })] })).toEqual([
      place({ kind: "other" }),
    ]);
  });

  it.each([
    ["no name", place({ name: " " })],
    ["an id that isn't plain", place({ id: "../areas" })],
    ["no elevation", place({ elevationFeet: null })],
    ["a place off the world", place({ latitude: 91 })],
    ["a negative distance", place({ distanceMiles: -1 })],
    ["a non-object", 3],
  ])("Given %s_ThenUnreadable", (_name, odd) => {
    expect(toSharedPlaces({ places: [place(), odd] })).toBeUndefined();
  });

  it("GivenMoreThanFive_ThenUnreadable", () => {
    expect(toSharedPlaces({ places: Array.from({ length: 6 }, () => place()) })).toBeUndefined();
  });
});

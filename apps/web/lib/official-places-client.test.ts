import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, OFFICIAL_PLACES_MAX, toOfficialPlaces } from "./medi-api-client";

function client(respond: () => Promise<Response>) {
  const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(() => respond());
  return {
    fetch,
    api: createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "t", log: vi.fn() }),
  };
}

const json = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  Promise.resolve(new Response(JSON.stringify(body), { status, headers }));

// The shape docs/features/official-places.md gives.
const place = (change: Record<string, unknown> = {}) => ({
  id: "red-mountain-pass-co",
  name: "Red Mountain Pass",
  alsoCalled: ["Skyway"],
  kind: "pass",
  latitude: 37.898,
  longitude: -107.713,
  elevationFeet: 11017,
  region: "San Juans",
  state: "Colorado",
  country: "US",
  ...change,
});
/** What the page needs of it: all but the country. */
const kept = Object.fromEntries(Object.entries(place()).filter(([key]) => key !== "country"));

describe("getOfficialPlaces (GET /places/official)", () => {
  it("GivenPlaces_ThenCallsTheRouteOnceWithNoPointAndKeepsWhatThePageShows", async () => {
    const { fetch, api } = client(() => json({ places: [place()] }));
    expect(await api.getOfficialPlaces()).toEqual({ ok: true, places: [kept] });
    expect(fetch.mock.calls.map(([url]) => url)).toEqual(["http://api:8080/places/official"]);
  });

  it.each([
    ["503", () => json({}, 503), { ok: false }],
    ["timeout", () => Promise.reject(new DOMException("late", "TimeoutError")), { ok: false }],
    ["odd shape", () => json({ places: "none" }), { ok: false }],
    ["no places at all", () => json({ places: [] }), { ok: false }],
    [
      "429",
      () => json({ code: "rate_limited" }, 429, { "retry-after": "40" }),
      { ok: false, failure: "rate_limited", retryAfterSeconds: 40 },
    ],
  ])("Given %s_ThenNotOk", async (_name, respond, want) => {
    expect(await client(respond).api.getOfficialPlaces()).toEqual(want);
  });
});

describe("toOfficialPlaces", () => {
  it("GivenAKindMediDoesntKnowAndNoOtherNames_ThenStillAPlace", () => {
    const odd = place({ kind: "volcano", alsoCalled: null });
    expect(toOfficialPlaces({ places: [odd] })).toEqual([
      { ...kept, kind: "other", alsoCalled: [] },
    ]);
  });

  it.each([
    ["no name", place({ name: " " })],
    ["an id that isn't plain", place({ id: "../areas" })],
    ["no elevation", place({ elevationFeet: null })],
    ["a place off the world", place({ latitude: 91 })],
    ["no state", place({ state: undefined })],
    ["no range", place({ region: "" })],
    ["an odd other name", place({ alsoCalled: ["Skyway", 3] })],
    ["a non-object", 3],
  ])("Given %s_ThenUnreadable", (_name, odd) => {
    expect(toOfficialPlaces({ places: [place(), odd] })).toBeUndefined();
  });

  it("GivenManyMoreThanTheApiHas_ThenUnreadable", () => {
    const many = (length: number) => ({ places: Array.from({ length }, () => place()) });
    expect(toOfficialPlaces(many(OFFICIAL_PLACES_MAX))).toHaveLength(OFFICIAL_PLACES_MAX);
    expect(toOfficialPlaces(many(OFFICIAL_PLACES_MAX + 1))).toBeUndefined();
  });
});

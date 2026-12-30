import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, SignedOutError, toNearestStation } from "./medi-api-client";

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

// The shape docs/features/snow-stations.md gives, cut to the fields the line reads.
const station = (change: Record<string, unknown> = {}) => ({
  id: "713",
  name: "Red Mountain Pass",
  elevationFeet: 11060,
  distanceMiles: 0.5,
  date: "2026-12-28",
  depthInches: 43,
  newSnow24hInches: 1,
  ...change,
});

describe("getStationReading", () => {
  it("GivenStations_ThenCallsTheRouteAndKeepsTheNearest", async () => {
    const { fetch, api } = client(() =>
      json({ stations: [station(), station({ id: "2", name: "Other", depthInches: 9 })] }),
    );
    expect(await api.getStationReading(coords)).toEqual({
      ok: true,
      station: {
        name: "Red Mountain Pass",
        date: "2026-12-28",
        depthInches: 43,
        newSnow24hInches: 1,
      },
    });
    expect(fetch.mock.calls[0]![0]).toBe(
      "http://api:8080/snow/stations?latitude=37.8989&longitude=-107.7128",
    );
  });

  it("GivenNoStationInRange_ThenOkWithNoStation", async () => {
    const { api } = client(() => json({ stations: [], unavailable: [] }));
    expect(await api.getStationReading(coords)).toEqual({ ok: true, station: null });
  });

  it.each([
    ["502", () => json({ code: "source_failed" }, 502)],
    ["timeout", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
    ["odd shape", () => json({ stations: "none" })],
  ])("Given %s_ThenNotOk", async (_name, respond) => {
    const { api } = client(respond);
    expect(await api.getStationReading(coords)).toEqual({ ok: false });
  });

  it("GivenASignedOutSession_ThenThrowsSignedOut", async () => {
    const { api } = client(() => json({ code: "unauthenticated" }, 401));
    await expect(api.getStationReading(coords)).rejects.toBeInstanceOf(SignedOutError);
  });
});

describe("toNearestStation", () => {
  it("GivenNullReadings_ThenKeepsThemNull", () => {
    expect(
      toNearestStation({ stations: [station({ depthInches: null, newSnow24hInches: null })] }),
    ).toEqual({
      name: "Red Mountain Pass",
      date: "2026-12-28",
      depthInches: null,
      newSnow24hInches: null,
    });
  });

  it.each([
    ["no list", {}],
    ["a nameless station", { stations: [station({ name: " " })] }],
    ["a negative depth", { stations: [station({ depthInches: -1 })] }],
    ["a text depth", { stations: [station({ depthInches: "43" })] }],
    ["a huge new snow", { stations: [station({ newSnow24hInches: 1e6 })] }],
    ["a non-object station", { stations: [3] }],
    ["no reading date", { stations: [station({ date: undefined })] }],
    ["a reading date that isn't a day", { stations: [station({ date: "yesterday" })] }],
  ])("Given %s_ThenUnreadable", (_name, body) => {
    expect(toNearestStation(body)).toBeUndefined();
  });
});

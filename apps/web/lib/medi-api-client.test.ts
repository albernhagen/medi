import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, toForecastPoint } from "./medi-api-client";

const apiBody = {
  coordinates: { latitude: 39.11539, longitude: -107.6584 },
  elevation: { feet: 10412.5, meters: 3173.73 },
  location: {
    name: "Marble",
    county: "Gunnison County",
    state: "Colorado",
    country: "United States",
    country_code: "us",
  },
  timeZone: "America/Denver",
};

const coords = { latitude: 39.11539, longitude: -107.6584 };

function fakeFetch(respond: () => Promise<Response>) {
  return vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(() => respond());
}

function json(body: unknown, status = 200) {
  return Promise.resolve(
    new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } }),
  );
}

describe("createMediApiClient", () => {
  it("GivenTheApiAnswers_WhenGettingAForecastPoint_ThenCallsTheEndpointAndMapsTheBody", async () => {
    const fetch = fakeFetch(() => json(apiBody));
    const client = createMediApiClient({ baseUrl: "http://api:8080", fetch });

    const result = await client.getForecastPoint(coords);

    expect(result).toEqual({
      ok: true,
      point: {
        coordinates: apiBody.coordinates,
        elevation: apiBody.elevation,
        location: {
          name: "Marble",
          county: "Gunnison County",
          state: "Colorado",
          country: "United States",
          countryCode: "us",
        },
        timeZone: "America/Denver",
      },
    });
    expect(fetch).toHaveBeenCalledTimes(1);
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe(
      "http://api:8080/location/forecast-point?latitude=39.11539&longitude=-107.6584",
    );
    expect(init?.cache).toBe("no-store");
    expect(init?.signal).toBeInstanceOf(AbortSignal);
  });

  it("GivenABaseUrlWithAPath_WhenCalled_ThenUsesTheApiRootPath", async () => {
    const fetch = fakeFetch(() => json(apiBody));
    await createMediApiClient({ baseUrl: "http://api:8080/ignored/", fetch }).getForecastPoint(
      coords,
    );
    expect(fetch.mock.calls[0]![0]).toMatch(/^http:\/\/api:8080\/location\/forecast-point\?/);
  });

  it("GivenTheApiReturns400_WhenCalled_ThenReportsRejected", async () => {
    const client = createMediApiClient({
      baseUrl: "http://api:8080",
      fetch: fakeFetch(() => json({ error: "bad latitude" }, 400)),
    });
    expect(await client.getForecastPoint(coords)).toEqual({ ok: false, failure: "rejected" });
  });

  it("GivenTheApiReturns404WithNotCoveredCode_WhenCalled_ThenReportsNotCovered", async () => {
    const log = vi.fn();
    const client = createMediApiClient({
      baseUrl: "http://api:8080",
      fetch: fakeFetch(() => json({ error: "outside", code: "not_covered" }, 404)),
      log,
    });
    expect(await client.getForecastPoint(coords)).toEqual({ ok: false, failure: "not_covered" });
    expect(log).not.toHaveBeenCalled();
  });

  it.each([
    ["a 404 with no code", () => json({ error: "x" }, 404)],
    ["a 404 that is not JSON", () => Promise.resolve(new Response("nope", { status: 404 }))],
    ["a 500 that carries the not_covered code", () => json({ code: "not_covered" }, 500)],
  ])("GivenTheApiReturns %s_WhenCalled_ThenReportsUnavailable", async (_name, respond) => {
    const client = createMediApiClient({ baseUrl: "http://api:8080", fetch: fakeFetch(respond) });
    expect(await client.getForecastPoint(coords)).toEqual({ ok: false, failure: "unavailable" });
  });

  it.each([
    ["HTTP 500", () => json({ error: "failed" }, 500)],
    ["a network error", () => Promise.reject(new TypeError("fetch failed"))],
    ["a timeout", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
    ["a body that is not JSON", () => Promise.resolve(new Response("<html>", { status: 200 }))],
    ["an unexpected shape", () => json({ coordinates: {} })],
  ])("GivenTheApiFailsWith %s_WhenCalled_ThenReportsUnavailableAndLogs", async (_name, respond) => {
    const log = vi.fn();
    const client = createMediApiClient({
      baseUrl: "http://api:8080",
      fetch: fakeFetch(respond),
      log,
    });

    expect(await client.getForecastPoint(coords)).toEqual({ ok: false, failure: "unavailable" });
    expect(log).toHaveBeenCalledTimes(1);
  });

  it.each([undefined, "", "  ", "not a url"])(
    "GivenNoUsableBaseUrl_%j_WhenCalled_ThenReportsUnavailableWithoutFetching",
    async (baseUrl) => {
      const fetch = fakeFetch(() => json(apiBody));
      const result = await createMediApiClient({ baseUrl, fetch }).getForecastPoint(coords);
      expect(result).toEqual({ ok: false, failure: "unavailable" });
      expect(fetch).not.toHaveBeenCalled();
    },
  );
});

describe("toForecastPoint", () => {
  it("GivenMissingOrWrongTypedLocationText_WhenMapped_ThenUsesEmptyStrings", () => {
    const point = toForecastPoint({ ...apiBody, location: { name: 42 } });
    expect(point?.location).toEqual({
      name: "",
      county: "",
      state: "",
      country: "",
      countryCode: "",
    });
  });

  it.each([
    ["null", null],
    ["an array", []],
    ["a string elevation", { ...apiBody, elevation: { feet: "10", meters: 3 } }],
    ["a non-finite coordinate", { ...apiBody, coordinates: { latitude: null, longitude: 1 } }],
    ["no time zone", { ...apiBody, timeZone: undefined }],
    ["no location", { ...apiBody, location: null }],
  ])("GivenABodyWith %s_WhenMapped_ThenReturnsUndefined", (_name, body) => {
    expect(toForecastPoint(body)).toBeUndefined();
  });
});

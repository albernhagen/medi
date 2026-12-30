import { describe, expect, it, vi } from "vitest";
import { createMediApiClient } from "./medi-api-client";
import { parseRetryAfter, tooManyRequestsText, tryAgainText } from "./rate-limit";

describe("parseRetryAfter", () => {
  it.each([
    ["40", 40],
    [" 7 ", 7],
    ["0", 0],
    ["3600", 3600],
  ])("GivenRetryAfter %s_WhenRead_ThenIsThoseSeconds", (value, seconds) => {
    expect(parseRetryAfter(value)).toBe(seconds);
  });

  it.each([null, "", "-1", "1.5", "soon", "3601", "Wed, 30 Dec 2026 15:00:00 GMT"])(
    "GivenRetryAfter %s_WhenRead_ThenIsUnknown",
    (value) => {
      expect(parseRetryAfter(value)).toBeNull();
    },
  );
});

describe("tryAgainText", () => {
  it.each([
    [null, "Try again in a minute"],
    [0, "Try again in 1 second"],
    [1, "Try again in 1 second"],
    [40, "Try again in 40 seconds"],
    [60, "Try again in a minute"],
    [61, "Try again in 2 minutes"],
  ])("GivenAWaitOf %s_WhenSaid_ThenReads %s", (seconds, text) => {
    expect(tryAgainText(seconds)).toBe(text);
  });

  it("GivenAWait_WhenTheSentenceIsBuilt_ThenSaysTooManyRequestsAndWhen", () => {
    expect(tooManyRequestsText(40)).toBe(
      "Medi has had too many requests from your account in the last minute. Try again in 40 seconds.",
    );
  });
});

describe("the API client's 429 rate_limited (MEDI-487)", () => {
  const client = (response: () => Response) =>
    createMediApiClient({
      baseUrl: "http://api:8080",
      fetch: vi.fn(() => Promise.resolve(response())),
      token: "token-1",
    });
  const limited =
    (headers: Record<string, string> = { "Retry-After": "40" }) =>
    () =>
      new Response(JSON.stringify({ error: "too many requests", code: "rate_limited" }), {
        status: 429,
        headers,
      });
  const point = { latitude: 39.1, longitude: -107.6 };
  const expected = { ok: false, failure: "rate_limited", retryAfterSeconds: 40 };

  it("GivenTheLimit_WhenTheForecastAvalancheOrAreasAreAskedFor_ThenEachSaysRateLimitedWithTheWait", async () => {
    expect(await client(limited()).getWeatherForecast(point)).toEqual(expected);
    expect(await client(limited()).getAvalancheForecast(point)).toEqual(expected);
    expect(await client(limited()).listAreas()).toEqual(expected);
  });

  it("GivenTheLimit_WhenEveryOtherForecastPartOrAnAreaRowIsAskedFor_ThenEachSaysRateLimited", async () => {
    const api = () => client(limited());
    expect(await api().getForecastDiscussion(point)).toEqual(expected);
    expect(await api().getWeatherProbabilities(point)).toEqual(expected);
    expect(await api().getTownForecast(point)).toEqual(expected);
    expect(await api().getPublicReports(point)).toEqual(expected);
    expect(await api().getCaicDiscussion(point)).toEqual(expected);
    expect(await api().getSnowDepth(point)).toEqual(expected);
    expect(await api().getForecastAccuracy(point)).toEqual(expected);
    expect(await api().getAreaGlance("a1")).toEqual(expected);
    expect(await api().getAreaSummary("a1")).toEqual(expected);
  });

  it("GivenTheLimitWithNoRetryAfter_WhenListing_ThenTheWaitIsUnknown", async () => {
    expect(await client(limited({})).listAreas()).toEqual({
      ok: false,
      failure: "rate_limited",
      retryAfterSeconds: null,
    });
  });

  it("GivenA429WithoutTheApisCode_WhenListing_ThenItIsAnOrdinaryFailure", async () => {
    const other = () => new Response("busy", { status: 429 });
    expect(await client(other).listAreas()).toEqual({ ok: false });
    expect(await client(other).getWeatherForecast(point)).toEqual({
      ok: false,
      failure: "unavailable",
    });
  });
});

import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, SignedOutError, toApiGlance } from "./medi-api-client";

type Fetch = (url: string, init?: RequestInit) => Promise<Response>;

const api = (respond: Fetch) => {
  const fetch = vi.fn<Fetch>(respond);
  return {
    fetch,
    client: createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "token-1" }),
  };
};
const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));

/** The API's answer as GET /areas/{id}/glance sends it. */
const answer = {
  areaId: "a1",
  weather: {
    status: "ok",
    date: "2026-12-26",
    timeZone: "America/Denver",
    snow: { low: 0.5, middle: 1.4, high: 3 },
    noSnow: false,
    modelsDisagree: true,
    gustMph: 34.2,
  },
  avalanche: {
    status: "rated",
    level: 3,
    rating: "considerable",
    day: "tomorrow",
    date: "2026-12-27",
    dayName: "Sunday",
    center: "Avalanche Canada",
    expiresAt: "2026-12-27T00:00:00Z",
    warning: true,
  },
  source: { name: "Open-Meteo" },
};

describe("getAreaGlance (GET /areas/{id}/glance)", () => {
  it("GivenTheApiAnswers_WhenAsked_ThenTheGlanceFromTheAreasRoute", async () => {
    const { client, fetch } = api(() => reply(answer));
    expect(await client.getAreaGlance("a1")).toEqual({
      ok: true,
      glance: {
        weather: {
          status: "ok",
          snow: { low: 0.5, middle: 1.4, high: 3 },
          noSnow: false,
          modelsDisagree: true,
          gustMph: 34.2,
        },
        avalanche: {
          status: "rated",
          level: 3,
          day: "tomorrow",
          dayName: "Sunday",
          center: "Avalanche Canada",
          warning: true,
        },
      },
    });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/areas/a1/glance");
    expect((init?.headers as Record<string, string>).authorization).toBe("Bearer token-1");
  });

  it("GivenAnIdThatIsntPlain_WhenAsked_ThenNoCall", async () => {
    const { client, fetch } = api(() => reply(answer));
    expect(await client.getAreaGlance("../me")).toEqual({ ok: false });
    expect(fetch).not.toHaveBeenCalled();
  });

  it.each([
    ["404", () => reply({ code: "not_found" }, 404)],
    ["503", () => reply({ code: "areas_unavailable" }, 503)],
    ["a timeout", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
    ["an odd shape", () => reply({ weather: { status: "sunny" }, avalanche: answer.avalanche })],
  ])("GivenTheApiAnswers %s_WhenAsked_ThenItDidntLoad", async (_name, respond) => {
    expect(await api(respond).client.getAreaGlance("a1")).toEqual({ ok: false });
  });

  it("GivenTheSessionEnded_WhenAsked_ThenThrowsSignedOutError", async () => {
    const { client } = api(() => reply({ code: "unauthenticated" }, 401));
    await expect(client.getAreaGlance("a1")).rejects.toBeInstanceOf(SignedOutError);
  });
});

describe("toApiGlance", () => {
  const withWeather = (weather: Record<string, unknown>) =>
    toApiGlance({ ...answer, weather: { ...answer.weather, ...weather } });

  it("GivenNoSnowOrGust_ThenNull", () => {
    expect(withWeather({ snow: null, gustMph: null })?.weather).toMatchObject({
      snow: null,
      gustMph: null,
    });
  });

  it.each([
    ["a negative amount", { snow: { low: -1, middle: 1, high: 2 } }],
    ["a low above the high", { snow: { low: 3, middle: 2, high: 1 } }],
    ["a gust that isn't a number", { gustMph: "34" }],
    ["snow that isn't an object", { snow: 3 }],
  ])("Given %s_ThenUndefined", (_name, weather) => {
    expect(withWeather(weather)).toBeUndefined();
  });

  it("GivenALevelOffTheScaleOrAnUnknownStatus_ThenNoLevelOrUndefined", () => {
    const glance = toApiGlance({ ...answer, avalanche: { ...answer.avalanche, level: 9 } });
    expect(glance?.avalanche.level).toBeNull();
    expect(
      toApiGlance({ ...answer, avalanche: { ...answer.avalanche, status: "spicy" } }),
    ).toBeUndefined();
  });

  it("GivenADateButNoDayName_ThenTheDateNamesTheDay", () => {
    const glance = toApiGlance({ ...answer, avalanche: { ...answer.avalanche, dayName: "" } });
    expect(glance?.avalanche.dayName).toBe("2026-12-27");
  });
});

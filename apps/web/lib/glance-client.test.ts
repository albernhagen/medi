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
  elevationFeet: 10318,
  weather: {
    status: "ok",
    date: "2026-12-26",
    timeZone: "America/Denver",
    snow: { low: 0.5, middle: 1.4, high: 3 },
    noSnow: false,
    modelsDisagree: true,
    gustMph: 34.2,
    next24h: { low: 1, high: 3, models: 7 },
    next3d: { low: 4, high: 9, models: 7 },
    next7d: { low: 6, high: 14, models: 5 },
    peakGust: { mph: 41, directionDeg: 270 },
    highF: 24,
    lowF: -3,
    freezingToday: { lowFt: 8200, highFt: 10400, models: 6 },
    freezingTomorrow: null,
  },
  avalanche: {
    status: "rated",
    level: 3,
    rating: "considerable",
    day: "tomorrow",
    date: "2026-12-27",
    dayName: "Sunday",
    center: "Avalanche Canada",
    centerShortName: "avalanche-canada",
    expiresAt: "2026-12-27T00:00:00Z",
    warning: true,
    today: { above: 3, near: 2, below: null },
    tomorrow: { above: 4, near: 3, below: 2 },
    problems: ["Persistent Slab", "Wind Slab"],
    issuedDate: "2026-12-25",
  },
  station: {
    name: "Mesa Lakes",
    distanceMiles: 0.8,
    date: "2026-12-26",
    newSnow24hInches: 4,
    depthInches: 48,
  },
  source: { name: "Open-Meteo" },
};

const snowpack = {
  percentOfNormal: 124,
  percentReason: null,
  waterInches: 11.8,
  normalInches: 9.5,
  percentOfPeak: 47,
  date: "2026-12-29",
  stationName: "Red Mountain Pass",
  distanceMiles: 0.5,
  source: { name: "USDA NRCS SNOTEL", url: "https://wcc.sc.egov.usda.gov/", attribution: "" },
};

describe("the glance's snowpack (MEDI-475)", () => {
  it("GivenTheApiSendsASnowpack_WhenRead_ThenEveryField", () => {
    expect(toApiGlance({ ...answer, snowpack })?.snowpack).toEqual(snowpack);
    const early = { ...snowpack, percentOfNormal: null, percentReason: "too_early" };
    expect(toApiGlance({ ...answer, snowpack: early })?.snowpack).toEqual(early);
  });

  it("GivenAnEarlyStormFarOverNormal_WhenRead_ThenThePercentsHaveNoCeiling", () => {
    // 12 in of water on a 1.1 in normal is 1091%; the API bounds neither percent.
    const storm = {
      ...snowpack,
      waterInches: 12,
      normalInches: 1.1,
      percentOfNormal: 1091,
      percentOfPeak: 1200,
    };
    expect(toApiGlance({ ...answer, snowpack: storm })?.snowpack).toEqual(storm);
  });

  it("GivenNullOrAMalformedSnowpack_WhenRead_ThenNoSnowpackAndTheRestOfTheGlanceStill", () => {
    expect(toApiGlance({ ...answer, snowpack: null })?.snowpack).toBeNull();
    for (const bad of [
      "124%",
      { ...snowpack, percentOfNormal: 12.5 },
      { ...snowpack, percentOfNormal: -1 },
      { ...snowpack, waterInches: "11.8" },
      { ...snowpack, stationName: "" },
      { ...snowpack, source: { ...snowpack.source, url: "javascript:alert(1)" } },
    ]) {
      const glance = toApiGlance({ ...answer, snowpack: bad });
      expect(glance?.snowpack).toBeNull();
      expect(glance?.weather.status).toBe("ok");
      expect(glance?.avalanche.status).toBe("rated");
    }
  });
});

describe("getAreaGlance (GET /areas/{id}/glance)", () => {
  it("GivenTheApiAnswers_WhenAsked_ThenTheGlanceFromTheAreasRoute", async () => {
    const { client, fetch } = api(() => reply(answer));
    expect(await client.getAreaGlance("a1")).toEqual({
      ok: true,
      glance: {
        elevationFeet: 10318,
        elevations: [],
        weather: {
          status: "ok",
          snow: { low: 0.5, middle: 1.4, high: 3 },
          noSnow: false,
          modelsDisagree: true,
          gustMph: 34.2,
          next24h: { low: 1, high: 3, models: 7 },
          next3d: { low: 4, high: 9, models: 7 },
          next7d: { low: 6, high: 14, models: 5 },
          freezingToday: { lowFt: 8200, highFt: 10400, models: 6 },
          freezingTomorrow: null,
        },
        avalanche: {
          status: "rated",
          level: 3,
          day: "tomorrow",
          dayName: "Sunday",
          center: "Avalanche Canada",
          warning: true,
          bulletin: null,
          centerShortName: "avalanche-canada",
          today: { above: 3, near: 2, below: null },
          tomorrow: { above: 4, near: 3, below: 2 },
          problems: ["Persistent Slab", "Wind Slab"],
          issuedDate: "2026-12-25",
        },
        station: {
          name: "Mesa Lakes",
          distanceMiles: 0.8,
          date: "2026-12-26",
          newSnow24hInches: 4,
          depthInches: 48,
        },
        // An API before MEDI-475 sends no snowpack: none, and the row still loads.
        snowpack: null,
      },
    });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/areas/a1/glance");
    expect((init?.headers as Record<string, string>).authorization).toBe("Bearer token-1");
  });

  it.each([
    ["watch", "watch"],
    ["special", "special"],
    ["advisory", null],
  ])("GivenTheBulletin_%s_WhenAsked_ThenItReads_%s", async (bulletin, want) => {
    const avalanche = { ...answer.avalanche, warning: false, bulletin };
    const { client } = api(() => reply({ ...answer, avalanche }));
    const result = await client.getAreaGlance("a1");
    expect(result.ok && result.glance.avalanche.bulletin).toBe(want);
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

  it("GivenTheTablesNumbersAreNullOrLeftOut_ThenNullAndTheRowStillHasItsGlance", () => {
    const glance = toApiGlance({
      weather: { status: "ok", snow: null, gustMph: null, next24h: null, peakGust: null },
      avalanche: { status: "no_zone", today: null },
    });
    expect(glance).toMatchObject({
      elevationFeet: null,
      station: null,
      weather: {
        next24h: null,
        next3d: null,
        next7d: null,
        freezingToday: null,
        freezingTomorrow: null,
      },
      avalanche: { centerShortName: "", today: null, tomorrow: null, problems: [], issuedDate: "" },
    });
  });

  it.each([
    [
      "a range with no models",
      { weather: { ...answer.weather, next3d: { low: 1, high: 2, models: 0 } } },
    ],
    [
      "a range low above high",
      { weather: { ...answer.weather, next7d: { low: 5, high: 2, models: 3 } } },
    ],
    [
      "a freezing level low above high",
      { weather: { ...answer.weather, freezingToday: { lowFt: 9000, highFt: 8000, models: 3 } } },
    ],
    [
      "a band off the scale",
      { avalanche: { ...answer.avalanche, today: { above: 7, near: 1, below: 1 } } },
    ],
    ["problems that aren't text", { avalanche: { ...answer.avalanche, problems: [3] } }],
    ["a station with a negative depth", { station: { ...answer.station, depthInches: -1 } }],
    ["an elevation that isn't a number", { elevationFeet: "high" }],
  ])("Given %s_ThenUndefined", (_name, over) => {
    expect(toApiGlance({ ...answer, ...over })).toBeUndefined();
  });

  it("GivenABadGustOrTemperatureNoPageShows_ThenTheRowStillHasItsWeather", () => {
    // The route still sends these; the table stopped showing them, so they can't fail a row.
    const odd = { ...answer.weather, peakGust: { mph: 30, directionDeg: 400 }, highF: "warm" };
    expect(toApiGlance({ ...answer, weather: odd })?.weather.status).toBe("ok");
  });

  it("GivenADateButNoDayName_ThenTheDateNamesTheDay", () => {
    const glance = toApiGlance({ ...answer, avalanche: { ...answer.avalanche, dayName: "" } });
    expect(glance?.avalanche.dayName).toBe("2026-12-27");
  });
});

describe("the glance's elevations (MEDI-350)", () => {
  const pass = {
    label: "Pass",
    feet: 11018,
    next24h: { low: 1, high: 3, models: 7 },
    next3d: null,
    next7d: null,
  };

  it("GivenElevationsInTheAnswer_WhenRead_ThenKeepsEach", () => {
    expect(toApiGlance({ ...answer, elevations: [pass] })?.elevations).toEqual([pass]);
  });

  it("GivenAnOlderApi_WhenRead_ThenNoElevations", () => {
    expect("elevations" in answer).toBe(false);
    expect(toApiGlance(answer)?.elevations).toEqual([]);
  });

  it("GivenAnOddElevation_WhenRead_ThenTheGlanceIsUnreadable", () => {
    for (const odd of [
      [{ ...pass, next24h: "lots" }],
      [{ ...pass, feet: "high" }],
      [pass, pass, pass, pass],
    ]) {
      expect(toApiGlance({ ...answer, elevations: odd })).toBeUndefined();
    }
  });
});

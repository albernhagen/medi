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

/** A snow window as the API sends it. */
const sent = (average: number, likelyLow: number, likelyHigh: number) => ({
  low: 0,
  high: 20,
  models: 7,
  average,
  likelyLow,
  likelyHigh,
  modelsSplit: false,
});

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
    next24h: sent(1.9, 1.4, 2.3),
    next3d: { ...sent(6.4, 5.2, 7.6), modelsSplit: true },
    next7d: null,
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

describe("the avalanches reported nearby (MEDI-694)", () => {
  const source = { name: "Invented Network", url: "https://example.invalid/min" };
  const recent = { count: 6, largestSize: 2.5, sources: [source] };

  it.each([
    ["Some", recent],
    ["SomeWithoutASize", { ...recent, largestSize: null }],
    ["None", { ...recent, count: 0, largestSize: null }],
  ])("Given%s_WhenRead_ThenTheCountTheSizeAndTheSources", (_, recentAvalanches) => {
    const glance = toApiGlance({ ...answer, recentAvalanches });
    expect(glance?.recentAvalanches).toEqual(recentAvalanches);
  });

  it.each([
    ["Null", null],
    ["ABadCount", { ...recent, count: 2.5 }],
    ["ASizeOffTheScale", { ...recent, largestSize: 6 }],
    ["NoSource", { ...recent, sources: [] }],
    ["ASourceWithABadLink", { ...recent, sources: [{ ...source, url: "javascript:alert(1)" }] }],
  ])("Given%s_WhenRead_ThenNoCountAndTheRowStillLoads", (_, recentAvalanches) => {
    const glance = toApiGlance({ ...answer, recentAvalanches });
    expect(glance?.recentAvalanches).toBeNull();
    expect(glance?.avalanche.level).toBe(3);
  });
});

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

  it.each([
    ["ok", "ASnowpack", snowpack, "ok"],
    ["no_station", "None", null, "no_station"],
    ["failed", "None", null, "failed"],
    // What can't be read didn't load.
    ["ok", "AMalformedOne", { ...snowpack, stationName: "" }, "failed"],
    [undefined, "AMalformedOne", "124%", "failed"],
    ["soon", "None", null, "failed"],
    // An API before MEDI-816 doesn't say why there is none.
    [undefined, "None", null, null],
    [undefined, "ASnowpack", snowpack, "ok"],
  ])("GivenTheStatus_%s_With%s_WhenRead_ThenTheStatus", (snowpackStatus, _, sentPack, want) => {
    const glance = toApiGlance({ ...answer, snowpack: sentPack, snowpackStatus });
    expect(glance?.snowpackStatus).toBe(want);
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
          next24h: { average: 1.9, likely: { low: 1.4, high: 2.3 }, modelsSplit: false },
          next3d: { average: 6.4, likely: { low: 5.2, high: 7.6 }, modelsSplit: true },
          next7d: null,
          next14d: null,
          days: [],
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
          endedToday: null,
          issuedDate: "2026-12-25",
          expiresAt: "2026-12-27T00:00:00Z",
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
        snowpackStatus: null,
        // The API leaves these out when they don't apply (MEDI-636).
        goodSnow: null,
        thawNote: null,
        rowDanger: null,
        recentAvalanches: null,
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
      weather: { status: "ok", snow: null, gustMph: null, next24h: null },
      avalanche: { status: "no_zone", today: null },
    });
    expect(glance).toMatchObject({
      elevationFeet: null,
      station: null,
      weather: {
        next24h: null,
        next3d: null,
        next7d: null,
      },
      avalanche: { centerShortName: "", today: null, tomorrow: null, problems: [], issuedDate: "" },
    });
  });

  it.each([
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

  it("GivenNoExpiryTimeOrABadOne_ThenNull_AndTheRowStays", () => {
    for (const expiresAt of [undefined, null, "soon", 3]) {
      const glance = toApiGlance({ ...answer, avalanche: { ...answer.avalanche, expiresAt } });
      expect(glance?.avalanche).toMatchObject({ status: "rated", expiresAt: null });
    }
  });

  it("GivenTodaysDangerFromAForecastThatEnded_ThenWhenItEnded_AndAnOddOneIsNotLoaded", () => {
    const read = (endedToday: unknown) =>
      toApiGlance({ ...answer, avalanche: { ...answer.avalanche, endedToday } });
    const ended = { endedAt: "2026-12-31T16:30:00-07:00", until: "2027-01-01T00:00:00-07:00" };
    expect(read(ended)?.avalanche.endedToday).toEqual(ended);
    expect(read(undefined)?.avalanche.endedToday).toBeNull();
    for (const odd of [{ ...ended, endedAt: "4:30 PM" }, { ...ended, until: null }, "ended"]) {
      expect(read(odd)).toBeUndefined();
    }
  });

  it("GivenADateButNoDayName_ThenTheDateNamesTheDay", () => {
    const glance = toApiGlance({ ...answer, avalanche: { ...answer.avalanche, dayName: "" } });
    expect(glance?.avalanche.dayName).toBe("2026-12-27");
  });
});

describe("the fields the table can do without (MEDI-637)", () => {
  it("GivenTheRowsNewFields_WhenRead_ThenEach", () => {
    const glance = toApiGlance({
      ...answer,
      goodSnow: {
        reason: "9″ of dry snow by Friday, light wind",
        averageInches: 9.2,
        lastDay: "Friday",
      },
      thawNote: { date: "2026-12-31", precipitation: true, text: "Rain possible Thu afternoon" },
      rowDanger: 3,
    });
    expect(glance).toMatchObject({
      goodSnow: { averageInches: 9.2, lastDay: "Friday" },
      thawNote: { text: "Rain possible Thu afternoon" },
      rowDanger: 3,
    });
  });

  it("GivenAMalformedNewField_WhenRead_ThenOnlyThatPartGoes", () => {
    for (const odd of [
      { goodSnow: true, thawNote: "rain", rowDanger: "3" },
      {
        goodSnow: { averageInches: "9", lastDay: "Friday" },
        thawNote: { text: null },
        rowDanger: 6,
      },
      { goodSnow: { averageInches: 9, lastDay: "friday" }, thawNote: { text: "" }, rowDanger: 2.5 },
      {
        goodSnow: { averageInches: -1, lastDay: "Friday" },
        thawNote: { text: "x".repeat(300) },
        rowDanger: 0,
      },
    ]) {
      const glance = toApiGlance({ ...answer, ...odd });
      expect(glance).toMatchObject({ goodSnow: null, thawNote: null, rowDanger: null });
      expect(glance?.weather.next24h?.average).toBe(1.9);
      expect(glance?.avalanche.status).toBe("rated");
    }
  });

  it("GivenAWindowWithNoUsableAverage_WhenRead_ThenThatWindowIsNullAndTheRestStays", () => {
    for (const next3d of [
      "lots",
      { low: 4, high: 9, models: 7 },
      { ...sent(6, 5, 7), average: "6" },
      { ...sent(6, 5, 7), average: -1 },
    ]) {
      const glance = toApiGlance({ ...answer, weather: { ...answer.weather, next3d } });
      expect(glance?.weather.next3d).toBeNull();
      expect(glance?.weather.next24h?.average).toBe(1.9);
    }
  });

  it("GivenAnOddLikelyRangeOrSplit_WhenRead_ThenTheAverageStaysWithoutThem", () => {
    for (const odd of [
      { likelyLow: 8, likelyHigh: 5 },
      { likelyLow: undefined },
      { likelyHigh: "7" },
    ]) {
      const next3d = { ...sent(6, 5, 7), ...odd, modelsSplit: "yes" };
      const glance = toApiGlance({ ...answer, weather: { ...answer.weather, next3d } });
      expect(glance?.weather.next3d).toEqual({ average: 6, likely: null, modelsSplit: false });
    }
  });
});

describe("the glance's 14-day snow (MEDI-766)", () => {
  const two = { ...sent(14.5, 9, 21), models: 3 };
  const read = { average: 14.5, likely: { low: 9, high: 21 }, modelsSplit: false, models: 3 };
  const withPeriod = (next14d: unknown) =>
    toApiGlance({
      ...answer,
      weather: { ...answer.weather, next14d },
      elevations: [{ label: "Pass", feet: 11018, next24h: sent(2, 1, 3), next14d }],
    });

  it("GivenThePeriod_WhenRead_ThenItsNumbersAndHowManyModelsAtEachElevation", () => {
    const glance = withPeriod(two);
    expect(glance?.weather.next14d).toEqual(read);
    expect(glance?.elevations?.[0]?.next14d).toEqual(read);
    // The other periods don't say how many models they rest on.
    expect(glance?.weather.next24h).not.toHaveProperty("models");
  });

  it("GivenItIsLeftOutOrMalformed_WhenRead_ThenNullAndTheRestOfTheRowStays", () => {
    for (const odd of [
      undefined,
      null,
      "lots",
      [],
      { ...two, average: -1 },
      { ...two, average: "14.5" },
      { ...two, models: undefined },
      { ...two, models: "3" },
      { ...two, models: 2.5 },
      { ...two, models: 1 },
    ]) {
      const glance = withPeriod(odd);
      expect(glance?.weather.next14d).toBeNull();
      expect(glance?.elevations?.[0]?.next14d).toBeNull();
      expect(glance?.weather.next24h?.average).toBe(1.9);
      expect(glance?.elevations?.[0]?.next24h?.average).toBe(2);
      expect(glance?.avalanche.status).toBe("rated");
    }
  });
});

describe("the glance's three days (MEDI-640, MEDI-641)", () => {
  const range = (average: number, likelyLow: number, likelyHigh: number) => ({
    average,
    likelyLow,
    likelyHigh,
  });
  const day = {
    date: "2026-12-26",
    high: range(-1.5, -4, 2),
    low: range(-11.2, -14, -8),
    sky: { word: "Partly cloudy", agree: 5, models: 7 },
    gust: { ...range(34, 28, 41), peaksAt: "2026-12-26T14:00:00-07:00", windFromDeg: 270 },
    wind: range(12, 9, 15),
    freezing: range(7400, 6800, 8000),
  };
  const read = (days: unknown) =>
    toApiGlance({ ...answer, weather: { ...answer.weather, days } })?.weather.days;
  const EMPTY = {
    date: "",
    highF: null,
    lowF: null,
    sky: null,
    gust: null,
    windMph: null,
    freezingFt: null,
  };

  it("GivenADay_WhenRead_ThenEveryValueAndTheGustsHourOnTheAreasClock", () => {
    expect(read([day])).toEqual([
      {
        date: "2026-12-26",
        highF: { average: -1.5, likely: { low: -4, high: 2 } },
        lowF: { average: -11.2, likely: { low: -14, high: -8 } },
        sky: "Partly cloudy",
        gust: { average: 34, likely: { low: 28, high: 41 }, peakHour: 14, windFromDeg: 270 },
        windMph: { average: 12, likely: { low: 9, high: 15 } },
        freezingFt: { average: 7400, likely: { low: 6800, high: 8000 } },
      },
    ]);
  });

  it("GivenAnOlderApiOrNoList_WhenRead_ThenNoDaysAndNeverMoreThanThree", () => {
    for (const days of [undefined, null, "Friday", { 0: day }]) expect(read(days)).toEqual([]);
    expect(read([day, day, day, day])).toHaveLength(3);
  });

  it("GivenAValueLeftOut_WhenRead_ThenItIsNullAndTheDaysKeepTheirPlaces", () => {
    const [first, second] = read([{ date: "2026-12-26" }, day])!;
    expect(first).toEqual({ ...EMPTY, date: "2026-12-26" });
    expect(second?.highF?.average).toBe(-1.5);
  });

  it("GivenAMalformedValue_WhenRead_ThenOnlyThatValueGoes", () => {
    expect(read(["today", null])).toEqual([EMPTY, EMPTY]);
    for (const [odd, want] of [
      [{ date: "tomorrow" }, { date: "" }],
      [{ date: "2026-13-45" }, { date: "" }],
      [{ sky: { word: "<b>Hail</b>" } }, { sky: null }],
      [{ high: { ...day.high, average: "21" } }, { highF: null }],
      [{ high: range(20, 25, 15) }, { highF: { average: 20, likely: null } }],
      [{ wind: range(-3, 1, 2) }, { windMph: null }],
      [{ gust: { ...day.gust, average: -1 } }, { gust: null }],
    ] as const) {
      expect(read([{ ...day, ...odd }])).toEqual([{ ...read([day])![0], ...want }]);
    }
    const gust = read([{ ...day, gust: { ...day.gust, peaksAt: "2 PM", windFromDeg: 900 } }]);
    expect(gust?.[0]?.gust).toMatchObject({ average: 34, peakHour: null, windFromDeg: null });
  });
});

describe("the glance's elevations (MEDI-350)", () => {
  const pass = {
    label: "Pass",
    feet: 11018,
    next24h: sent(2, 1, 3),
    next3d: null,
    next7d: null,
  };

  it("GivenElevationsInTheAnswer_WhenRead_ThenKeepsEachWithAnOddWindowNull", () => {
    const odd = { ...pass, next3d: "lots" };
    const read = {
      ...pass,
      next24h: { average: 2, likely: { low: 1, high: 3 }, modelsSplit: false },
      next14d: null,
    };
    expect(toApiGlance({ ...answer, elevations: [pass, odd] })?.elevations).toEqual([read, read]);
  });

  it("GivenADefault_WhenRead_ThenOnlyAPlainTrueMarksIt", () => {
    const elevations = [
      { ...pass, default: false },
      { ...pass, default: true },
      { ...pass, default: "yes" },
    ];
    const read = toApiGlance({ ...answer, elevations })?.elevations;
    expect(read?.map((e) => e.default === true)).toEqual([false, true, false]);
  });

  it("GivenAnOlderApi_WhenRead_ThenNoElevations", () => {
    expect("elevations" in answer).toBe(false);
    expect(toApiGlance(answer)?.elevations).toEqual([]);
  });

  it("GivenAnOddElevation_WhenRead_ThenTheGlanceIsUnreadable", () => {
    for (const odd of [[{ ...pass, feet: "high" }], [pass, pass, pass, pass]]) {
      expect(toApiGlance({ ...answer, elevations: odd })).toBeUndefined();
    }
  });
});

import { describe, expect, it, vi } from "vitest";
import {
  sampleForecast,
  sampleProbabilities,
  sampleTownForecastBody,
} from "../app/forecast/sample";
import {
  createMediApiClient,
  toApiDiscussion,
  toApiForecast,
  toApiProbabilities,
  toApiTownForecast,
} from "./medi-api-client";

const coords = { latitude: 39.11539, longitude: -107.6584 };

/** The sample as the API sends it: every field the API has, a few the page doesn't use. */
function apiBody() {
  const f = sampleForecast();
  return {
    ...f,
    units: { temperature: "°F" },
    hourly: {
      times: f.hourly.times,
      models: f.hourly.models.map((m) => ({ ...m, showers: m.temperature.map(() => 0) })),
    },
    conditions: { ...f.conditions, isDay: f.hourly.times.map(() => true) },
  };
}

function client(respond: () => Promise<Response>) {
  const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(() => respond());
  const log = vi.fn<(message: string) => void>();
  return { fetch, log, api: createMediApiClient({ baseUrl: "http://api:8080", fetch, log }) };
}

const json = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));

describe("getWeatherForecast", () => {
  it("GivenTheApiAnswers_WhenGettingTheForecast_ThenCallsTheEndpointAndKeepsTheUsedFields", async () => {
    const { fetch, api } = client(() => json(apiBody()));
    const result = await api.getWeatherForecast(coords);
    expect(result).toEqual({ ok: true, forecast: sampleForecast() });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/weather/forecast?latitude=39.11539&longitude=-107.6584");
    expect(init?.cache).toBe("no-store");
    expect(init?.signal).toBeInstanceOf(AbortSignal);
  });

  it("GivenSnowDepthInTheAnswer_WhenParsed_ThenKeepsTheFeetAndNullsAsSent", async () => {
    const { api } = client(() => json(apiBody()));
    const result = await api.getWeatherForecast(coords);
    if (!result.ok) throw new Error("expected a forecast");
    const depth = (id: string) => result.forecast.hourly.models.find((m) => m.model === id)!;
    expect(depth("GemSeamless").snowDepth[0]).toBe(0.689);
    expect(depth("NcepNbmConus").snowDepth.every((v) => v === null)).toBe(true);
  });

  it("GivenEachFailure_WhenTheApiAnswers_ThenNamesItsOwnReason", async () => {
    const cases: [Response, string][] = [
      [new Response(JSON.stringify({ code: "not_covered" }), { status: 404 }), "not_covered"],
      [new Response(JSON.stringify({ code: "daily_limit" }), { status: 503 }), "daily_limit"],
      [new Response(JSON.stringify({ error: "x" }), { status: 502 }), "unavailable"],
      [new Response(JSON.stringify({ error: "x" }), { status: 400 }), "unavailable"],
      [new Response("not found", { status: 404 }), "unavailable"],
      [new Response(JSON.stringify({ code: "daily_limit" }), { status: 500 }), "unavailable"],
      [new Response("<html>", { status: 200 }), "unavailable"],
    ];
    for (const [response, failure] of cases) {
      const { api } = client(() => Promise.resolve(response));
      expect(await api.getWeatherForecast(coords)).toEqual({ ok: false, failure });
    }
  });

  it("GivenNoBaseUrlOrANetworkError_WhenCalled_ThenIsUnavailableAndLogs", async () => {
    const fetch = vi.fn(() => Promise.reject(new TypeError("boom")));
    const log = vi.fn();
    const none = createMediApiClient({ baseUrl: " ", fetch, log });
    expect(await none.getWeatherForecast(coords)).toEqual({ ok: false, failure: "unavailable" });
    const bad = createMediApiClient({ baseUrl: "not a url", fetch, log });
    expect(await bad.getWeatherForecast(coords)).toEqual({ ok: false, failure: "unavailable" });
    const down = createMediApiClient({ baseUrl: "http://api:8080", fetch, log });
    expect(await down.getWeatherForecast(coords)).toEqual({ ok: false, failure: "unavailable" });
    expect(log).toHaveBeenCalledWith("weather forecast request failed: TypeError");
  });
});

// The tests break the body on purpose, so its fields are loosely typed here.
// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Loose = Record<string, any>;

describe("toApiForecast", () => {
  const body = () => structuredClone(apiBody()) as Loose;

  it("GivenAWrongTypeAnywhere_WhenChecked_ThenTheWholeAnswerIsRejected", () => {
    const broken: ((b: Loose) => void)[] = [
      (b) => (b.point.latitude = "39"),
      (b) => (b.point.timeZone = 7),
      (b) => (b.models[0].name = null),
      (b) => (b.hourly.times[0] = 3),
      (b) => (b.hourly.times[0] = "yesterday"),
      (b) => (b.hourly.models[0].snowfall[3] = "1"),
      (b) => (b.hourly.models[0].temperature = b.hourly.models[0].temperature.slice(1)),
      (b) => delete b.hourly.models[0].windGust,
      (b) => delete b.hourly.models[0].snowDepth,
      (b) => (b.hourly.models[2].snowDepth[0] = "0.7"),
      (b) => (b.hourly.models[2].snowDepth = b.hourly.models[2].snowDepth.slice(1)),
      (b) => (b.daily.models[0].partial[0] = "yes"),
      (b) => (b.daily.dates[0] = "2026-2-19"),
      (b) => (b.daily.models[0].snowfall = []),
      (b) => (b.source.url = "javascript:alert(1)"),
      (b) => (b.source.licenceUrl = "http://creativecommons.org/"),
      (b) => (b.models = {}),
      (b) => (b.hourly.snowRatio = [12]),
      (b) => (b.hourly.snowRatio = b.hourly.times.map(() => "12")),
      (b) => (b.hourly.snowRatioSource = "nbm"),
      (b) => (b.hourly.snowRatioSource = ["nbm"]),
      (b) => (b.hourly.models[0].freezingLevel = [9000]),
      (b) => (b.hourly.models[0].freezingLevel = b.hourly.times.map(() => "9000")),
      (b) => (b.daily.models[0].high = [30]),
      (b) => (b.daily.models[0].maxWindGust = b.daily.dates.map(() => "40")),
      (b) => (b.daily.sunrise = ["2026-02-19T06:58:00-07:00"]),
      (b) => (b.daily.sunset = b.daily.dates.map(() => "evening")),
      (b) => (b.conditions = "snowy"),
      (b) => (b.conditions.weatherCode = [73]),
    ];
    for (const breakIt of broken) {
      const b = body();
      breakIt(b);
      expect(toApiForecast(b)).toBeUndefined();
    }
    expect(toApiForecast(null)).toBeUndefined();
    expect(toApiForecast([])).toBeUndefined();
  });

  it("GivenTheSnowRatioAndItsSource_WhenChecked_ThenKeepsThemAndAnUnknownSourceIsNull", () => {
    const b = body();
    b.hourly.snowRatio = b.hourly.times.map(() => 14.2);
    b.hourly.snowRatioSource = b.hourly.times.map((_: string, i: number) =>
      i === 0 ? "nbm" : i === 1 ? "made-up" : "temperature",
    );
    const parsed = toApiForecast(b)!;
    expect(parsed.hourly.snowRatio?.[0]).toBe(14.2);
    expect(parsed.hourly.snowRatioSource?.slice(0, 3)).toEqual(["nbm", null, "temperature"]);
    // An API from before MEDI-327 sends neither: the answer still reads.
    const old = toApiForecast(body())!;
    expect(old.hourly.snowRatio).toBeUndefined();
    expect(old.hourly.snowRatioSource).toBeUndefined();
  });

  it("GivenAFreezingLevel_WhenChecked_ThenKeepsItAndAModelWithoutOneStillReads", () => {
    const b = body();
    b.hourly.models[0].freezingLevel = b.hourly.times.map((_: string, i: number) =>
      i === 0 ? null : 8200,
    );
    const parsed = toApiForecast(b)!;
    expect(parsed.hourly.models[0]!.freezingLevel?.slice(0, 2)).toEqual([null, 8200]);
    expect(parsed.hourly.models[1]!.freezingLevel).toBeUndefined();
  });

  it("GivenAModelsCloudCover_WhenItIsMissingOrBad_ThenThatModelHasNoneAndTheRestStillReads", () => {
    const b = body();
    const hours = b.hourly.times.length;
    b.hourly.models[0].cloudCover = b.hourly.times.map((_: string, i: number) =>
      i === 0 ? null : 80,
    );
    delete b.hourly.models[1].cloudCover;
    b.hourly.models[2].cloudCover = [80];
    b.hourly.models[3].cloudCover = b.hourly.times.map(() => "80");
    b.hourly.models[4].cloudCover = null;
    const parsed = toApiForecast(b)!;
    expect(parsed.hourly.models).toHaveLength(5);
    expect(parsed.hourly.models[0]!.cloudCover?.slice(0, 2)).toEqual([null, 80]);
    for (const model of parsed.hourly.models.slice(1)) {
      expect(model).not.toHaveProperty("cloudCover");
      expect(model.temperature).toHaveLength(hours);
    }
  });

  it("GivenTheDayStripFields_WhenChecked_ThenKeepsThemAndAnOlderAnswerWithoutThemStillReads", () => {
    const b = body();
    b.daily.sunrise[1] = null;
    b.conditions.weatherCode[0] = null;
    const parsed = toApiForecast(b)!;
    expect(parsed.daily.sunrise?.slice(0, 2)).toEqual(["2026-02-19T07:02:00-07:00", null]);
    expect(parsed.daily.sunset?.[0]).toBe("2026-02-19T17:48:00-07:00");
    expect(parsed.daily.models[0]!.high).toHaveLength(b.daily.dates.length);
    expect(parsed.daily.models[0]!.maxWindGust).toHaveLength(b.daily.dates.length);
    expect(parsed.conditions?.weatherCode[0]).toBeNull();
    // The weather code, feels-like and the sky chart's series are kept; isDay is not.
    expect(Object.keys(parsed.conditions!)).toEqual([
      "weatherCode",
      "apparentTemperature",
      "relativeHumidity",
      "precipitationProbability",
      "cloudCoverLow",
      "cloudCoverMid",
      "cloudCoverHigh",
      "visibility",
    ]);
    const feels = body();
    feels.conditions = { weatherCode: feels.conditions.weatherCode };
    feels.conditions.apparentTemperature = feels.hourly.times.map(() => 8.4);
    feels.conditions.apparentTemperature[1] = null;
    const kept = toApiForecast(feels)!.conditions!;
    expect(Object.keys(kept)).toEqual(["weatherCode", "apparentTemperature"]);
    expect(kept.apparentTemperature?.slice(0, 3)).toEqual([8.4, null, 8.4]);
    const wrong = body();
    // Each optional series is optional on its own: a bad one is left out and the rest still reads.
    wrong.conditions.apparentTemperature = [8];
    wrong.conditions.cloudCoverLow = wrong.hourly.times.map(() => "50");
    wrong.conditions.visibility = null;
    const withoutBadOnes = toApiForecast(wrong);
    expect(withoutBadOnes).toBeDefined();
    expect(Object.keys(withoutBadOnes?.conditions ?? {})).toEqual([
      "weatherCode",
      "relativeHumidity",
      "precipitationProbability",
      "cloudCoverMid",
      "cloudCoverHigh",
    ]);

    // An API from before MEDI-275 sends none of them: the answer still reads, without them.
    const old = body();
    delete old.daily.sunrise;
    delete old.daily.sunset;
    delete old.conditions;
    for (const m of old.daily.models) {
      delete m.high;
      delete m.low;
      delete m.maxWindGust;
    }
    const read = toApiForecast(old)!;
    expect(read.daily.sunrise).toBeUndefined();
    expect(read.conditions).toBeUndefined();
    expect(read.daily.models[0]!.high).toBeUndefined();
    // The API sends null conditions when it didn't fetch them.
    old.conditions = null;
    expect(toApiForecast(old)!.conditions).toBeUndefined();
  });

  it("GivenEachElevationSource_WhenChecked_ThenKeepsItAndCallsAMissingOneUsgs", () => {
    const b = body();
    b.point.elevationSource = "open-meteo";
    expect(toApiForecast(b)!.point.elevationSource).toBe("open-meteo");
    b.point.elevationSource = "usgs";
    expect(toApiForecast(b)!.point.elevationSource).toBe("usgs");
    // An API from before MEDI-132 sends no source: its elevation always came from USGS.
    delete b.point.elevationSource;
    expect(toApiForecast(b)!.point.elevationSource).toBe("usgs");
    b.point.elevationSource = "guess";
    expect(toApiForecast(b)).toBeUndefined();
  });

  it("GivenNullValuesAndNoFetchTime_WhenChecked_ThenKeepsThemAsGaps", () => {
    const b = body();
    b.hourly.models[0].snowfall[0] = null;
    delete b.fetchedAt;
    const parsed = toApiForecast(b)!;
    expect(parsed.hourly.models[0]!.snowfall[0]).toBeNull();
    expect(parsed.fetchedAt).toBeNull();
  });
});

/** GET /weather/discussion's answer, as the API sends it. */
const discussionBody = () => ({
  officeId: "GJT",
  officeName: "Grand Junction",
  productName: "Area Forecast Discussion",
  issuedAt: "2026-02-19T20:25:00Z",
  text: "000\nFXUS65 KGJT 192357\nAFDGJT\n\n.KEY MESSAGES...\nSnow tonight. \n",
  url: "https://forecast.weather.gov/product.php?site=GJT&issuedby=GJT&product=AFD",
});

describe("getForecastDiscussion", () => {
  it("GivenTheApiAnswers_WhenGettingTheDiscussion_ThenCallsItsOwnEndpointAndKeepsTheTextAsSent", async () => {
    const { fetch, api } = client(() => json(discussionBody()));
    expect(await api.getForecastDiscussion(coords)).toEqual({
      ok: true,
      discussion: discussionBody(),
    });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/weather/discussion?latitude=39.11539&longitude=-107.6584");
    expect(init?.cache).toBe("no-store");
    expect(init?.signal).toBeInstanceOf(AbortSignal);
  });

  it("GivenEachFailure_WhenTheApiAnswers_ThenIsNotCoveredOrUnavailable", async () => {
    const cases: [Response, string][] = [
      [new Response(JSON.stringify({ code: "not_covered" }), { status: 404 }), "not_covered"],
      [new Response(JSON.stringify({ code: "source_failed" }), { status: 502 }), "unavailable"],
      [new Response(JSON.stringify({ error: "x" }), { status: 400 }), "unavailable"],
      [new Response("not found", { status: 404 }), "unavailable"],
      [new Response("<html>", { status: 200 }), "unavailable"],
    ];
    for (const [response, failure] of cases) {
      const { api, log } = client(() => Promise.resolve(response));
      expect(await api.getForecastDiscussion(coords)).toEqual({ ok: false, failure });
      if (failure === "unavailable") expect(log).toHaveBeenCalled();
    }
  });

  it("GivenANetworkErrorOrTimeout_WhenCalled_ThenIsUnavailableAndLogs", async () => {
    const { api, log } = client(() =>
      Promise.reject(new DOMException("timed out", "TimeoutError")),
    );
    expect(await api.getForecastDiscussion(coords)).toEqual({ ok: false, failure: "unavailable" });
    expect(log).toHaveBeenCalledWith("forecast discussion request failed: TimeoutError");
  });
});

describe("toApiDiscussion", () => {
  it("GivenAWrongFieldAnywhere_WhenChecked_ThenTheWholeAnswerIsRejected", () => {
    const broken: ((b: Loose) => void)[] = [
      (b) => (b.officeId = "gjt"),
      (b) => (b.officeId = "GJT/../x"),
      (b) => (b.issuedAt = "yesterday"),
      (b) => (b.text = 7),
      (b) => (b.text = "  "),
      (b) => (b.text = "x".repeat(200_001)),
      (b) => (b.url = "javascript:alert(1)"),
      (b) => (b.url = "http://forecast.weather.gov/product.php"),
      (b) => (b.url = "https://example.com/product.php"),
    ];
    for (const breakIt of broken) {
      const b: Loose = discussionBody();
      breakIt(b);
      expect(toApiDiscussion(b)).toBeUndefined();
    }
    expect(toApiDiscussion(null)).toBeUndefined();
  });

  it("GivenNoUsableOfficeName_WhenChecked_ThenItIsEmptyAndTheDiscussionStays (MEDI-882)", () => {
    for (const officeName of [undefined, null, 7, "  ", "x".repeat(201)]) {
      expect(toApiDiscussion({ ...discussionBody(), officeName })).toEqual({
        ...discussionBody(),
        officeName: "",
      });
    }
  });

  it("GivenNoProductName_WhenChecked_ThenNamesItAnAreaForecastDiscussion", () => {
    const body: Loose = discussionBody();
    delete body.productName;
    expect(toApiDiscussion(body)?.productName).toBe("Area Forecast Discussion");
  });
});

/** GET /weather/probabilities' answer, as the API sends it, with fields the page doesn't use. */
function probabilitiesBody(): Loose {
  const p = sampleProbabilities();
  const withGust = (m: (typeof p)["combined"]) => ({
    ...m,
    daily: m.daily.map((d) => ({
      ...d,
      // The API sends a day no member covers as nulls with 0 members.
      snowfall: d.snowfall ?? { p10: null, p50: null, p90: null, members: 0 },
      gust: [{ atLeast: 30, chance: 50, members: 82 }],
    })),
  });
  return structuredClone({
    point: sampleForecast().point,
    units: {
      snowfall: "in",
      precipitation: "in",
      windSpeed: "mph",
      temperature: "°F",
      chance: "%",
    },
    percentiles: [10, 25, 50, 75, 90],
    hourly: { times: p.times },
    daily: { dates: p.dates },
    models: p.models.map(withGust),
    combined: withGust(p.combined),
    fetchedAt: "2026-02-19T23:30:00Z",
    source: sampleForecast().source,
  });
}

describe("getWeatherProbabilities", () => {
  it("GivenTheApiAnswers_WhenGettingProbabilities_ThenCallsItsOwnEndpointAndKeepsTheUsedFields", async () => {
    const { fetch, api } = client(() => json(probabilitiesBody()));
    expect(await api.getWeatherProbabilities(coords)).toEqual({
      ok: true,
      probabilities: { ...sampleProbabilities(), fetchedAt: "2026-02-19T23:30:00Z" },
    });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/weather/probabilities?latitude=39.11539&longitude=-107.6584");
    expect(init?.cache).toBe("no-store");
    expect(init?.signal).toBeInstanceOf(AbortSignal);
  });

  it("GivenEachFailure_WhenTheApiAnswers_ThenNamesItsOwnReason", async () => {
    const cases: [Response, string][] = [
      [new Response(JSON.stringify({ code: "not_covered" }), { status: 404 }), "not_covered"],
      [new Response(JSON.stringify({ code: "daily_limit" }), { status: 503 }), "daily_limit"],
      [new Response(JSON.stringify({ error: "x" }), { status: 502 }), "unavailable"],
      [new Response("<html>", { status: 200 }), "unavailable"],
      [new Response(JSON.stringify({}), { status: 200 }), "unavailable"],
    ];
    for (const [response, failure] of cases) {
      const { api } = client(() => Promise.resolve(response));
      expect(await api.getWeatherProbabilities(coords)).toEqual({ ok: false, failure });
    }
  });

  it("GivenATimeout_WhenCalled_ThenIsUnavailableAndLogs", async () => {
    const { api, log } = client(() =>
      Promise.reject(new DOMException("timed out", "TimeoutError")),
    );
    expect(await api.getWeatherProbabilities(coords)).toEqual({
      ok: false,
      failure: "unavailable",
    });
    expect(log).toHaveBeenCalledWith("weather probabilities request failed: TimeoutError");
  });
});

describe("toApiProbabilities", () => {
  it("GivenAWrongFieldAnywhere_WhenChecked_ThenTheWholeAnswerIsRejected", () => {
    const at = (b: Loose) => b.combined.hourly.snowTotal.findIndex((s: unknown) => s !== null);
    const broken: ((b: Loose) => void)[] = [
      (b) => (b.hourly.times[0] = "yesterday"),
      (b) => (b.hourly.times = Array.from({ length: 24 * 16 + 1 }, () => b.hourly.times[0])),
      (b) => (b.daily.dates[0] = "2026-2-19"),
      (b) => (b.combined.hourly.snowTotal[at(b)].p50 = "2"),
      (b) => (b.combined.hourly.snowTotal[at(b)].p10 = 99),
      (b) => (b.combined.hourly.snowTotal[at(b)].members = -1),
      (b) => (b.combined.hourly.gust = b.combined.hourly.gust.slice(1)),
      (b) => delete b.combined.hourly.gust,
      (b) => (b.combined.daily[0].date = "2026-02-20"),
      (b) => (b.combined.daily[0].snow[0].chance = 101),
      (b) => (b.combined.daily[0].snow[0].chance = "35"),
      (b) => (b.combined.daily = b.combined.daily.slice(1)),
      (b) => (b.combined.daily[0].snowfall.p50 = "3"),
      (b) => (b.combined.daily[0].snowfall.p10 = 99),
      (b) => (b.combined.daily[0].snowfall.p10 = -1),
      (b) => (b.combined.daily[0].snowfall.members = 1.5),
      (b) => (b.combined.daily[0].snowfall.p90 = null),
      (b) => (b.combined.daily[0].snowfall = 3),
      (b) => (b.combined.daily.at(-1).snowfall.p50 = 2),
      (b) => (b.models[0].name = null),
      (b) => (b.models = {}),
      (b) => delete b.combined,
    ];
    for (const breakIt of broken) {
      const b = probabilitiesBody();
      breakIt(b);
      expect(toApiProbabilities(b)).toBeUndefined();
    }
    expect(toApiProbabilities(null)).toBeUndefined();
  });

  it("GivenALowEndJustBelowZero_WhenChecked_ThenReadsItAsZeroAndKeepsTheChances", () => {
    const b = probabilitiesBody();
    const at = b.combined.hourly.snowTotal.findIndex((s: unknown) => s !== null);
    b.combined.hourly.snowTotal[at] = {
      p10: -0.02,
      p25: 0,
      p50: 0,
      p75: 0.1,
      p90: 0.4,
      members: 82,
    };
    b.models[0].hourly.precipitationTotal[at] = {
      p10: -0.05,
      p25: -0.001,
      p50: 0,
      p75: 0.1,
      p90: 0.4,
      members: 31,
    };
    b.combined.daily[0].snowfall = { p10: -0.02, p50: 0, p90: 0.4, members: 82 };
    const parsed = toApiProbabilities(b)!;
    expect(parsed).toBeDefined();
    expect(parsed.combined.hourly.snowTotal[at]).toEqual({
      p10: 0,
      p25: 0,
      p50: 0,
      p75: 0.1,
      p90: 0.4,
      members: 82,
    });
    expect(parsed.models[0]!.hourly.precipitationTotal[at]).toMatchObject({ p10: 0, p25: 0 });
    expect(parsed.combined.daily[0]!.snowfall).toEqual({ p10: 0, p50: 0, p90: 0.4, members: 82 });
    expect(parsed.combined.daily[0]!.snow).toEqual(b.combined.daily[0].snow);
  });

  it("GivenADayRangeFurtherBelowZeroOrOutOfOrder_WhenChecked_ThenStillRejectsTheAnswer", () => {
    for (const snowfall of [
      { p10: -0.06, p50: 0, p90: 1, members: 82 },
      { p10: -0.01, p50: -0.02, p90: 1, members: 82 },
    ]) {
      const b = probabilitiesBody();
      b.combined.daily[0].snowfall = snowfall;
      expect(toApiProbabilities(b)).toBeUndefined();
    }
  });

  it("GivenAnHourWithNoMembers_WhenChecked_ThenKeepsItAsAGap", () => {
    const b = probabilitiesBody();
    b.combined.hourly.gust[0] = null;
    b.combined.daily[0].snow[0].chance = null;
    const parsed = toApiProbabilities(b)!;
    expect(parsed.combined.hourly.gust[0]).toBeNull();
    expect(parsed.combined.daily[0]!.snow[0]!.chance).toBeNull();
  });
});

describe("toApiProbabilities kinds", () => {
  it("GivenEachModelsKind_WhenChecked_ThenKeepsConventionalAndAiAndDropsAnUnknownOne", () => {
    const b = probabilitiesBody();
    b.models[1].kind = "ai";
    b.models.push({ ...structuredClone(b.models[0]), id: "Next", kind: "blend" });
    const parsed = toApiProbabilities(b)!;
    expect(parsed.models.map((m) => m.kind)).toEqual(["conventional", "ai", undefined]);
    expect(parsed.combined.kind).toBeUndefined();
  });

  it("GivenEachDaysSnowfall_WhenChecked_ThenKeepsTheRangeAndAnUncoveredDayIsNull", () => {
    const parsed = toApiProbabilities(probabilitiesBody())!;
    const days = parsed.combined.daily;
    expect(days[0]!.snowfall).toEqual({ p10: 0.5, p50: 3, p90: 8, members: 82 });
    expect(days.at(-1)!.snowfall).toBeNull();
  });

  it("GivenAnOldAnswerWithoutDaySnowfall_WhenChecked_ThenReadsItWithNoRanges", () => {
    const b = probabilitiesBody();
    for (const m of [...b.models, b.combined]) for (const d of m.daily) delete d.snowfall;
    const parsed = toApiProbabilities(b)!;
    expect(parsed.combined.daily.every((d) => d.snowfall === null)).toBe(true);
  });

  it("GivenAdjustedChances_WhenChecked_ThenKeepsTheStationFactorsAndChances", () => {
    const b = probabilitiesBody();
    b.adjustment = { status: "adjusted", stationName: "Red Mountain Pass" };
    b.models[0].adjustmentFactor = 1.3;
    b.combined.daily[0].adjustedSnow = [{ atLeast: 6, chance: 55, members: 82 }];
    b.combined.hourly.adjustedSnowTotal = structuredClone(b.models[0].hourly.snowTotal);
    const parsed = toApiProbabilities(b)!;
    expect(parsed.adjustment).toEqual({ stationName: "Red Mountain Pass" });
    expect(parsed.models[0]!.adjustmentFactor).toBe(1.3);
    expect(parsed.combined.daily[0]!.adjustedSnow).toEqual([
      { atLeast: 6, chance: 55, members: 82 },
    ]);
    expect(parsed.combined.hourly.adjustedSnowTotal).toEqual(b.models[0].hourly.snowTotal);
    // An ensemble with no factor is sent without adjusted bands.
    expect(parsed.models[1]!.hourly).not.toHaveProperty("adjustedSnowTotal");
  });

  it("GivenBadAdjustedBands_WhenChecked_ThenDropsThemAndKeepsTheRawBands", () => {
    for (const bad of [
      "bands",
      [],
      probabilitiesBody().combined.hourly.snowTotal.map(() => ({ p10: 2, p25: 1 })),
    ]) {
      const b = probabilitiesBody();
      b.combined.hourly.adjustedSnowTotal = bad;
      const parsed = toApiProbabilities(b)!;
      expect(parsed.combined.hourly).not.toHaveProperty("adjustedSnowTotal");
      expect(parsed.combined.hourly.snowTotal).toEqual(b.combined.hourly.snowTotal);
    }
  });

  it("GivenNoOrBadTemperatureBands_WhenChecked_ThenDropsThemAndKeepsTheOthers", () => {
    for (const bad of [undefined, [], [{ p10: 2, p25: 1 }]]) {
      const b = probabilitiesBody();
      b.combined.hourly.temperature = bad;
      const parsed = toApiProbabilities(b)!;
      expect(parsed.combined.hourly).not.toHaveProperty("temperature");
      expect(parsed.combined.hourly.gust).toEqual(b.combined.hourly.gust);
      expect(parsed.models[0]!.hourly.temperature).toEqual(b.models[0].hourly.temperature);
    }
    const cold = probabilitiesBody();
    cold.combined.hourly.temperature[0] = {
      p10: -9,
      p25: -5,
      p50: -2,
      p75: 0,
      p90: 3,
      members: 82,
    };
    expect(toApiProbabilities(cold)!.combined.hourly.temperature![0]).toEqual(
      cold.combined.hourly.temperature[0],
    );
  });

  it("GivenBadAdjustedFields_WhenChecked_ThenDropsThemAndKeepsTheRawChances", () => {
    const b = probabilitiesBody();
    b.adjustment = { status: "no_fit", stationName: "Red Mountain Pass" };
    b.models[0].adjustmentFactor = 11;
    b.combined.daily[0].adjustedSnow = [{ atLeast: 6, chance: 101, members: 82 }];
    const parsed = toApiProbabilities(b)!;
    expect(parsed.adjustment).toBeUndefined();
    expect(parsed.models[0]!.adjustmentFactor).toBeUndefined();
    expect(parsed.combined.daily[0]!.adjustedSnow).toBeUndefined();
    expect(parsed.combined.daily[0]!.snow).toHaveLength(3);
  });

  it("GivenAnOldAnswerWithWindSpeed_WhenChecked_ThenIgnoresIt", () => {
    const b = probabilitiesBody();
    b.combined.hourly.wind = [];
    expect(toApiProbabilities(b)).toBeDefined();
  });
});

describe("getTownForecast", () => {
  const canada = { latitude: 51.3, longitude: -117.52 };

  it("GivenTheApiAnswers_WhenGettingTheTownForecast_ThenCallsTheRouteAndKeepsTheShownFields", async () => {
    const body = sampleTownForecastBody();
    const { fetch, api } = client(() => json(body));
    expect(await api.getTownForecast(canada)).toEqual({
      ok: true,
      townForecast: {
        town: {
          status: "ok",
          town: {
            name: "Revelstoke",
            region: "West Columbia",
            distanceKm: 51.5,
            issuedAt: "2026-02-19T22:00:00Z",
            url: "https://weather.gc.ca/en/location/index.html?coords=51.000,-118.200",
            periods: body.townForecast.town.periods,
          },
        },
        alerts: {
          status: "ok",
          items: [
            {
              type: "warning",
              name: "snowfall warning",
              text: body.alerts.items[0]!.text,
              areas: ["Glacier National Park - Rogers Pass"],
              publishedAt: "2026-02-19T21:30:00Z",
              expiresAt: "2026-02-20T21:30:00Z",
            },
          ],
        },
        mountainWeatherForecast: {
          name: "Avalanche Canada Mountain Weather Forecast",
          url: "https://www.avalanche.ca/weather/forecast",
        },
      },
    });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/weather/town-forecast?latitude=51.3&longitude=-117.52");
    expect(init?.cache).toBe("no-store");
    expect(init?.signal).toBeInstanceOf(AbortSignal);
  });

  it("GivenEachFailure_WhenTheApiAnswers_ThenNamesItsOwnReason", async () => {
    const cases: [Response, string][] = [
      [new Response(JSON.stringify({ code: "not_covered" }), { status: 404 }), "not_covered"],
      [new Response(JSON.stringify({ code: "source_failed" }), { status: 502 }), "unavailable"],
      [new Response(JSON.stringify({ error: "x" }), { status: 400 }), "unavailable"],
      [new Response("<html>", { status: 200 }), "unavailable"],
      [new Response(JSON.stringify([]), { status: 200 }), "unavailable"],
    ];
    for (const [response, failure] of cases) {
      const { api } = client(() => Promise.resolve(response));
      expect(await api.getTownForecast(canada)).toEqual({ ok: false, failure });
    }
  });

  it("GivenATimeout_WhenCalled_ThenIsUnavailableAndLogs", async () => {
    const { api, log } = client(() =>
      Promise.reject(new DOMException("timed out", "TimeoutError")),
    );
    expect(await api.getTownForecast(canada)).toEqual({ ok: false, failure: "unavailable" });
    expect(log).toHaveBeenCalledWith("town forecast request failed: TimeoutError");
  });
});

describe("toApiTownForecast", () => {
  const body = () => structuredClone(sampleTownForecastBody()) as Loose;

  it("GivenAWrongTownField_WhenChecked_ThenOnlyTheTownPartFailsAndTheAlertsStay", () => {
    const broken: ((b: Loose) => void)[] = [
      (b) => (b.townForecast.town.url = "https://evil.example/weather.gc.ca"),
      (b) => (b.townForecast.town.url = "javascript:alert(1)"),
      (b) => (b.townForecast.town.issuedAt = "soon"),
      (b) => (b.townForecast.town.distanceKm = -1),
      (b) => (b.townForecast.town.name = ""),
      (b) => (b.townForecast.town.periods = []),
      (b) => (b.townForecast.town.periods[0].text = 3),
      (b) => (b.townForecast.town.periods[0].text = "x".repeat(50_001)),
      (b) => (b.townForecast.status = "maybe"),
      (b) => delete b.townForecast.town,
    ];
    for (const breakIt of broken) {
      const b = body();
      breakIt(b);
      const parsed = toApiTownForecast(b)!;
      expect(parsed.town).toEqual({ status: "failed" });
      expect(parsed.alerts.status).toBe("ok");
    }
  });

  it("GivenAWrongAlertField_WhenChecked_ThenTheAlertsAreUnknownNeverNone", () => {
    const broken: ((b: Loose) => void)[] = [
      (b) => (b.alerts.items[0].name = ""),
      (b) => (b.alerts.items[0].text = null),
      (b) => (b.alerts.items[0].expiresAt = "later"),
      (b) => (b.alerts.items[0].areas = "everywhere"),
      (b) => (b.alerts.items = Array.from({ length: 51 }, () => b.alerts.items[0])),
      (b) => (b.alerts = { status: "failed", error: "unknown" }),
      (b) => delete b.alerts.items,
      (b) => delete b.alerts,
    ];
    for (const breakIt of broken) {
      const b = body();
      breakIt(b);
      const parsed = toApiTownForecast(b)!;
      expect(parsed.alerts).toEqual({ status: "failed" });
      expect(parsed.town.status).toBe("ok");
    }
  });

  it("GivenNoTownAndAnAlertWithNoExpiry_WhenChecked_ThenKeepsBoth", () => {
    const b = body();
    b.townForecast = { status: "none" };
    b.alerts.items[0].expiresAt = null;
    const parsed = toApiTownForecast(b)!;
    expect(parsed.town).toEqual({ status: "none" });
    expect(parsed.alerts).toMatchObject({ status: "ok", items: [{ expiresAt: null }] });
  });

  it("GivenAMountainWeatherLinkOffAvalancheCanada_WhenChecked_ThenItIsDropped", () => {
    const b = body();
    b.mountainWeatherForecast.url = "https://avalanche.ca.example.com/weather";
    expect(toApiTownForecast(b)!.mountainWeatherForecast).toBeNull();
    expect(toApiTownForecast(null)).toBeUndefined();
  });
});

describe("toApiForecast adjusted water (MEDI-357)", () => {
  /** The API body with GFS adjusted by a station fit, and ECMWF listed without a factor. */
  function adjustedBody(): Loose {
    const b = structuredClone(apiBody()) as Loose;
    const length = b.hourly.times.length;
    b.adjustment = {
      status: "adjusted",
      reason:
        "The station fit has no factor for the models listed, so they have no adjusted values.",
      stationName: "Red Mountain Pass",
      from: "2026-10-31",
      to: "2026-12-29",
      modelsWithoutFactor: ["EcmwIfs"],
    };
    const gfs = b.hourly.models.find((m: Loose) => m.model === "GfsSeamless");
    gfs.adjustmentFactor = 0.82;
    gfs.adjustedPrecipitation = Array.from({ length }, (_, i) => (i === 0 ? null : 0.041));
    gfs.adjustedSnowfall = Array.from({ length }, (_, i) => (i === 0 ? null : 0.5));
    return b;
  }

  it("GivenAStationFit_WhenParsed_ThenKeepsTheFitAndTheAdjustedHoursBesideTheRaw", () => {
    const forecast = toApiForecast(adjustedBody());
    expect(forecast?.adjustment).toEqual({
      status: "adjusted",
      reason:
        "The station fit has no factor for the models listed, so they have no adjusted values.",
      stationName: "Red Mountain Pass",
      from: "2026-10-31",
      to: "2026-12-29",
      modelsWithoutFactor: ["EcmwIfs"],
    });
    const gfs = forecast?.hourly.models.find((m) => m.model === "GfsSeamless");
    const raw = sampleForecast().hourly.models.find((m) => m.model === "GfsSeamless");
    expect(gfs?.adjustmentFactor).toBe(0.82);
    expect(gfs?.adjustedPrecipitation?.[0]).toBeNull();
    expect(gfs?.adjustedPrecipitation?.[1]).toBe(0.041);
    expect(gfs?.adjustedSnowfall?.[1]).toBe(0.5);
    expect(gfs?.precipitation).toEqual(raw?.precipitation);
    expect(gfs?.snowfall).toEqual(raw?.snowfall);
    const other = forecast?.hourly.models.find((m) => m.model !== "GfsSeamless");
    expect(other?.adjustmentFactor).toBeUndefined();
  });

  it("GivenNoFit_WhenParsed_ThenKeepsTheReasonAndNoAdjustedValues", () => {
    const b = adjustedBody();
    b.adjustment = {
      status: "no_fit",
      reason: "No station fit is stored for this point yet, so there are no adjusted values.",
      modelsWithoutFactor: [],
    };
    const forecast = toApiForecast(b);
    expect(forecast?.adjustment).toEqual({
      status: "no_fit",
      reason: "No station fit is stored for this point yet, so there are no adjusted values.",
      modelsWithoutFactor: [],
    });
    // Values the status doesn't allow are not kept.
    expect(forecast?.hourly.models.some((m) => m.adjustmentFactor !== undefined)).toBe(false);
  });

  it("GivenAnOlderApi_WhenParsed_ThenHasNoAdjustment", () => {
    expect(toApiForecast(apiBody())?.adjustment).toBeUndefined();
  });

  it("GivenABadAdjustment_WhenParsed_ThenOnlyTheAdjustmentIsDropped", () => {
    const broken: ((b: Loose) => void)[] = [
      (b) => (b.adjustment = "adjusted"),
      (b) => (b.adjustment.status = "maybe"),
      (b) => (b.adjustment.modelsWithoutFactor = "EcmwIfs"),
    ];
    for (const breakIt of broken) {
      const b = adjustedBody();
      breakIt(b);
      const forecast = toApiForecast(b);
      expect(forecast).toBeDefined();
      expect(forecast?.adjustment).toBeUndefined();
      expect(forecast?.hourly.models.some((m) => m.adjustmentFactor !== undefined)).toBe(false);
    }
  });

  it("GivenABadAdjustedSeries_WhenParsed_ThenThatModelKeepsOnlyItsRawValues", () => {
    const broken: ((gfs: Loose) => void)[] = [
      (gfs) => (gfs.adjustmentFactor = "0.82"),
      (gfs) => (gfs.adjustmentFactor = 0),
      (gfs) => (gfs.adjustmentFactor = 10.5),
      (gfs) => (gfs.adjustedPrecipitation = [0.1]),
      (gfs) => (gfs.adjustedSnowfall[1] = "0.5"),
      (gfs) => delete gfs.adjustedSnowfall,
    ];
    for (const breakIt of broken) {
      const b = adjustedBody();
      breakIt(b.hourly.models.find((m: Loose) => m.model === "GfsSeamless"));
      const forecast = toApiForecast(b);
      const gfs = forecast?.hourly.models.find((m) => m.model === "GfsSeamless");
      expect(gfs).toBeDefined();
      expect(gfs?.adjustmentFactor).toBeUndefined();
      expect(gfs?.adjustedPrecipitation).toBeUndefined();
      expect(gfs?.adjustedSnowfall).toBeUndefined();
      expect(forecast?.adjustment?.status).toBe("adjusted");
    }
  });
});

describe("another elevation (MEDI-350)", () => {
  it("GivenAnElevation_WhenGettingTheForecastAndChances_ThenSendsElevationFeet", async () => {
    const { fetch, api } = client(() => json(apiBody()));
    await api.getWeatherForecast(coords, 12500);
    expect(fetch.mock.calls[0]![0]).toBe(
      "http://api:8080/weather/forecast?latitude=39.11539&longitude=-107.6584&elevationFeet=12500",
    );
    await api.getWeatherProbabilities(coords, 12500);
    expect(fetch.mock.calls[1]![0]).toBe(
      "http://api:8080/weather/probabilities?latitude=39.11539&longitude=-107.6584&elevationFeet=12500",
    );
  });

  it("GivenADerivedAnswer_WhenParsed_ThenKeepsTheOwnElevationAndTheNotes", () => {
    const note =
      "Worked out from the forecast at 11,018 ft. Temperature and the rain or snow line follow the height. Water and wind are the same at every elevation, because the models can't tell them apart.";
    const parsed = toApiForecast({
      ...apiBody(),
      derived: true,
      derivedFromElevation: 11018,
      notes: [note],
    });
    expect(parsed?.derived).toEqual({ fromFeet: 11018, notes: [note] });
  });

  it("GivenThePlacesOwnOrAnOddDerivedPart_WhenParsed_ThenNoDerivedPart", () => {
    expect(toApiForecast({ ...apiBody(), derived: false })?.derived).toBeUndefined();
    expect(toApiForecast({ ...apiBody(), derived: true })?.derived).toBeUndefined();
  });
});

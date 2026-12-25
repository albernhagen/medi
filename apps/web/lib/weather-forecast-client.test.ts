import { describe, expect, it, vi } from "vitest";
import {
  sampleForecast,
  sampleProbabilities,
  sampleTownForecastBody,
} from "../app/forecast/sample";
import {
  createMediApiClient,
  SignedOutError,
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
      models: f.hourly.models.map((m) => ({ ...m, cloudCover: m.temperature.map(() => 50) })),
    },
  };
}

function client(respond: () => Promise<Response>) {
  const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(() => respond());
  const log = vi.fn<(message: string) => void>();
  return {
    fetch,
    log,
    api: createMediApiClient({ baseUrl: "http://api:8080", token: "id-token", fetch, log }),
  };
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

  it("GivenASession_WhenCallingAnyEndpoint_ThenSendsTheTokenAsBearer", async () => {
    const { fetch, api } = client(() => json({}));
    await api.getWeatherForecast(coords);
    await api.getWeatherProbabilities(coords);
    await api.getForecastDiscussion(coords);
    await api.getTownForecast(coords);
    await api.getAvalancheForecast(coords);
    expect(fetch).toHaveBeenCalledTimes(5);
    for (const [, init] of fetch.mock.calls) {
      expect(init?.headers).toEqual({
        accept: "application/json",
        authorization: "Bearer id-token",
      });
    }
    const signedOut = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(() => json({}));
    await createMediApiClient({
      baseUrl: "http://api:8080",
      token: undefined,
      fetch: signedOut,
    }).getWeatherForecast(coords);
    expect(signedOut.mock.calls[0]![1]?.headers).toEqual({ accept: "application/json" });
  });

  it("GivenTheApiAnswers401_WhenCallingAnyEndpoint_ThenThrowsSignedOut", async () => {
    const { api } = client(() => json({ code: "unauthenticated" }, 401));
    await expect(api.getWeatherForecast(coords)).rejects.toBeInstanceOf(SignedOutError);
    await expect(api.getWeatherProbabilities(coords)).rejects.toBeInstanceOf(SignedOutError);
    await expect(api.getForecastDiscussion(coords)).rejects.toBeInstanceOf(SignedOutError);
    await expect(api.getTownForecast(coords)).rejects.toBeInstanceOf(SignedOutError);
    await expect(api.getAvalancheForecast(coords)).rejects.toBeInstanceOf(SignedOutError);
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
    const none = createMediApiClient({ baseUrl: " ", token: "id-token", fetch, log });
    expect(await none.getWeatherForecast(coords)).toEqual({ ok: false, failure: "unavailable" });
    const bad = createMediApiClient({ baseUrl: "not a url", token: "id-token", fetch, log });
    expect(await bad.getWeatherForecast(coords)).toEqual({ ok: false, failure: "unavailable" });
    const down = createMediApiClient({ baseUrl: "http://api:8080", token: "id-token", fetch, log });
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
      (b) => (b.daily.models[0].partial[0] = "yes"),
      (b) => (b.daily.dates[0] = "2026-2-19"),
      (b) => (b.daily.models[0].snowfall = []),
      (b) => (b.source.url = "javascript:alert(1)"),
      (b) => (b.source.licenceUrl = "http://creativecommons.org/"),
      (b) => (b.models = {}),
    ];
    for (const breakIt of broken) {
      const b = body();
      breakIt(b);
      expect(toApiForecast(b)).toBeUndefined();
    }
    expect(toApiForecast(null)).toBeUndefined();
    expect(toApiForecast([])).toBeUndefined();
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
    daily: m.daily.map((d) => ({ ...d, gust: [{ atLeast: 30, chance: 50, members: 82 }] })),
  });
  return structuredClone({
    point: sampleForecast().point,
    units: { snowfall: "in", precipitation: "in", windSpeed: "mph", chance: "%" },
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
      probabilities: sampleProbabilities(),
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
      (b) => (b.combined.hourly.wind = b.combined.hourly.wind.slice(1)),
      (b) => delete b.combined.hourly.gust,
      (b) => (b.combined.daily[0].date = "2026-02-20"),
      (b) => (b.combined.daily[0].snow[0].chance = 101),
      (b) => (b.combined.daily[0].snow[0].chance = "35"),
      (b) => (b.combined.daily = b.combined.daily.slice(1)),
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

  it("GivenAnHourWithNoMembers_WhenChecked_ThenKeepsItAsAGap", () => {
    const b = probabilitiesBody();
    b.combined.hourly.wind[0] = null;
    b.combined.daily[0].snow[0].chance = null;
    const parsed = toApiProbabilities(b)!;
    expect(parsed.combined.hourly.wind[0]).toBeNull();
    expect(parsed.combined.daily[0]!.snow[0]!.chance).toBeNull();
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

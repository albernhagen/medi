import { describe, expect, it, vi } from "vitest";
import { sampleAvalancheBody } from "../app/forecast/sample";
import { createMediApiClient, toApiAvalancheForecast } from "./medi-api-client";

const coords = { latitude: 39.11539, longitude: -107.6584 };

function client(respond: () => Promise<Response>) {
  const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(() => respond());
  const log = vi.fn<(message: string) => void>();
  return { fetch, log, api: createMediApiClient({ baseUrl: "http://api:8080", fetch, log }) };
}

const json = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));

describe("getAvalancheForecast", () => {
  it("GivenTheApiAnswers_WhenGettingTheForecast_ThenCallsTheRouteAndKeepsTheCentersValues", async () => {
    const { fetch, api } = client(() => json(sampleAvalancheBody()));
    const result = await api.getAvalancheForecast(coords);
    expect(result.ok).toBe(true);
    if (!result.ok) return;
    expect(result.forecast).toMatchObject({
      center: { id: "CAIC", name: "Colorado Avalanche Information Center" },
      issuedAt: "2026-02-19T23:30:00+00:00",
      expiresAt: "2026-02-20T23:30:00+00:00",
      expired: false,
      kind: "forecast",
      danger: [
        { day: "today", upper: { level: 4 }, middle: { level: 4 }, lower: { level: 3 } },
        { day: "tomorrow", upper: { level: 3 }, middle: { level: 3 }, lower: { level: 3 } },
      ],
    });
    expect(result.forecast.problems[0]!.locations).toContain("north upper");
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/avalanche/forecast?latitude=39.11539&longitude=-107.6584");
    expect(init?.cache).toBe("no-store");
    expect(init?.signal).toBeInstanceOf(AbortSignal);
  });

  it.each([
    [404, "no_zone", "no_zone"],
    [404, "off_season", "off_season"],
    [404, "no_forecast", "no_forecast"],
    [404, "other", "unavailable"],
    [502, "source_failed", "unavailable"],
    [400, undefined, "unavailable"],
  ])(
    "GivenHttp %s %s_WhenGettingTheForecast_ThenTheFailureIs %s",
    async (status, code, failure) => {
      const { api } = client(() => json(code ? { error: "x", code } : {}, status));
      expect(await api.getAvalancheForecast(coords)).toEqual({ ok: false, failure });
    },
  );

  it("GivenATimeoutOrABodyThatIsNotAForecast_WhenGettingIt_ThenItIsUnavailable", async () => {
    const timeout = client(() => Promise.reject(new DOMException("t", "TimeoutError")));
    expect(await timeout.api.getAvalancheForecast(coords)).toEqual({
      ok: false,
      failure: "unavailable",
    });
    const odd = client(() => json({ zone: {} }));
    expect(await odd.api.getAvalancheForecast(coords)).toEqual({
      ok: false,
      failure: "unavailable",
    });
    expect(odd.log).toHaveBeenCalledWith("avalanche forecast returned an unexpected shape");
  });
});

describe("toApiAvalancheForecast", () => {
  const body = () => sampleAvalancheBody() as Record<string, unknown>;

  it("GivenALevelThatDisagreesWithItsWord_WhenRead_ThenTheWholeAnswerIsUnreadable", () => {
    const b = sampleAvalancheBody();
    b.danger[0]!.upper = { level: 2, rating: "high" };
    expect(toApiAvalancheForecast(b)).toBeUndefined();
    const c = sampleAvalancheBody();
    c.danger[0]!.upper = { level: 0 as unknown as number, rating: "noRating" };
    expect(toApiAvalancheForecast(c)).toBeUndefined();
  });

  it("GivenAnUpperBandWithNoRating_WhenRead_ThenKeepsTheOtherBandsRated", () => {
    const b = sampleAvalancheBody();
    b.danger[0]!.upper = { level: null, rating: "noRating" };
    expect(toApiAvalancheForecast(b)!.danger[0]).toMatchObject({
      upper: { level: null },
      middle: { level: 4 },
    });
  });

  it("GivenGosZeroTimeForExpiry_WhenRead_ThenThereIsNoExpiryAndItCountsAsExpired", () => {
    const f = toApiAvalancheForecast({ ...body(), expiresAt: "0001-01-01T00:00:00Z" })!;
    expect(f.expiresAt).toBeNull();
    expect(f.expired).toBe(true);
  });

  it("GivenGosZeroTimeForIssue_WhenRead_ThenThereIsNoIssueTimeAndTheForecastStays", () => {
    const f = toApiAvalancheForecast({ ...body(), issuedAt: "0001-01-01T00:00:00Z" })!;
    expect(f).toMatchObject({ issuedAt: null, expired: false });
    expect(toApiAvalancheForecast({ ...body(), issuedAt: "soon" })).toBeUndefined();
  });

  it("GivenLinksThatAreNotHttp_WhenRead_ThenRefusesTheOriginalAndDropsTheCentersSite", () => {
    expect(
      toApiAvalancheForecast({ ...body(), forecastUrl: "javascript:alert(1)" }),
    ).toBeUndefined();
    const f = toApiAvalancheForecast({
      ...body(),
      center: { id: "CAIC", name: "CAIC", url: "javascript:alert(1)" },
    })!;
    expect(f.center.url).toBeNull();
  });

  it("GivenSaltLakeAndMountWashington_WhenRead_ThenKeepsLinkOnlyAndSummary", () => {
    const utah = toApiAvalancheForecast({
      ...body(),
      linkOnly: true,
      author: "",
      overallDanger: { level: 2, rating: "moderate" },
      danger: [],
      problems: [],
      bottomLine: "",
    })!;
    expect(utah).toMatchObject({ linkOnly: true, overallDanger: { level: 2 }, author: "" });
    const summary = toApiAvalancheForecast({ ...body(), kind: "summary", danger: [] })!;
    expect(summary.kind).toBe("summary");
    expect(toApiAvalancheForecast({ ...body(), kind: "other" })).toBeUndefined();
  });

  it("GivenTodaysDangerFromAForecastThatEnded_WhenRead_ThenItIsKeptWithItsDateOrTheAnswerIsUnreadable", () => {
    const danger = { ...sampleAvalancheBody().danger[0]!, day: "today", date: "2026-02-19" };
    const ended = { danger, endedAt: "2026-02-19T23:30:00Z", until: "2026-02-20T07:00:00Z" };
    expect(toApiAvalancheForecast({ ...body(), endedToday: ended })!.endedToday).toMatchObject({
      danger: { date: "2026-02-19", upper: { level: 4 } },
      endedAt: "2026-02-19T23:30:00Z",
    });
    expect(toApiAvalancheForecast({ ...body(), endedToday: null })!.endedToday).toBeNull();
    expect(toApiAvalancheForecast(body())!.endedToday).toBeNull();
    for (const odd of [
      { ...ended, danger: { ...danger, date: null } },
      { ...ended, until: "soon" },
      { ...ended, endedAt: undefined },
      "today",
    ]) {
      expect(toApiAvalancheForecast({ ...body(), endedToday: odd })).toBeUndefined();
    }
  });

  it("GivenTooManyProblemsOrTooLongAText_WhenRead_ThenItIsUnreadable", () => {
    const b = sampleAvalancheBody();
    const many = Array.from({ length: 11 }, () => b.problems[0]!);
    expect(toApiAvalancheForecast({ ...b, problems: many })).toBeUndefined();
    expect(toApiAvalancheForecast({ ...b, discussion: "x".repeat(200_001) })).toBeUndefined();
  });
});

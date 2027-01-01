import { describe, expect, it, vi } from "vitest";
import { sampleHistoryBody, type SampleHistoryDay } from "../app/forecast/history-sample";
import { createMediApiClient, SignedOutError, toApiHistoryDays } from "./medi-api-client";

const coords = { latitude: 37.8989, longitude: -107.7128 };
const span = { from: "2026-12-01", to: "2026-12-10" };
const body = () => sampleHistoryBody(span);

function client(respond: () => Promise<Response>) {
  const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(() => respond());
  const log = vi.fn();
  return {
    fetch,
    log,
    api: createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "t", log }),
  };
}
const json = (answer: unknown, status = 200, headers: Record<string, string> = {}) =>
  Promise.resolve(new Response(JSON.stringify(answer), { status, headers }));

describe("getHistory", () => {
  it("GivenARange_ThenCallsTheRouteOnceAndKeepsTheAvalanchePart", async () => {
    const { fetch, api } = client(() => json(body()));
    const result = await api.getHistory(coords, span);
    expect(fetch.mock.calls.map(([url]) => url)).toEqual([
      "http://api:8080/history?from=2026-12-01&to=2026-12-10&latitude=37.8989&longitude=-107.7128",
    ]);
    if (!result.ok) throw new Error("not ok");
    expect(result.days).toHaveLength(10);
    // December 2 has no stored forecast.
    expect(result.days[1]).toEqual({ date: "2026-12-02", avalanche: null });
    expect(result.days[9]).toEqual({
      date: "2026-12-10",
      avalanche: {
        center: {
          name: "Colorado Avalanche Information Center",
          url: "https://avalanche.state.co.us/",
        },
        danger: {
          upper: { level: 4, state: "rated", display: null },
          middle: { level: 4, state: "rated", display: null },
          lower: { level: 3, state: "rated", display: null },
        },
        problems: [
          { name: "Storm Slab", likelihood: "likely", likelihoodText: null },
          { name: "Persistent Slab", likelihood: "possible", likelihoodText: null },
        ],
      },
    });
  });

  it.each([
    ["the day's reads used up", () => json({ code: "daily_limit" }, 503), "daily_limit"],
    ["stored days it can't read", () => json({ code: "history_unavailable" }, 503), "unavailable"],
    ["a refused range", () => json({ error: "from and to" }, 400), "unavailable"],
    [
      "another range's days",
      () => json(sampleHistoryBody({ ...span, to: "2026-12-09" })),
      "unavailable",
    ],
    ["an odd shape", () => json({ days: null }), "unavailable"],
    [
      "a timeout",
      () => Promise.reject(new DOMException("timed out", "TimeoutError")),
      "unavailable",
    ],
  ])("Given %s_ThenItFailsAndIsLogged", async (_name, respond, failure) => {
    const { api, log } = client(respond);
    expect(await api.getHistory(coords, span)).toEqual({ ok: false, failure });
    expect(log).toHaveBeenCalled();
  });

  it("GivenTooManyRequests_ThenRateLimitedWithTheWait", async () => {
    const { api } = client(() => json({ code: "rate_limited" }, 429, { "retry-after": "40" }));
    expect(await api.getHistory(coords, span)).toEqual({
      ok: false,
      failure: "rate_limited",
      retryAfterSeconds: 40,
    });
  });

  it("GivenARefusedSession_ThenThrowsSignedOut", async () => {
    const { api } = client(() => json({ code: "unauthenticated" }, 401));
    await expect(api.getHistory(coords, span)).rejects.toBeInstanceOf(SignedOutError);
  });
});

describe("toApiHistoryDays", () => {
  /** The answer with the last day's forecast changed. */
  const withLast = (change: Record<string, unknown>) => {
    const { days, ...rest } = body();
    const last = days.at(-1)!;
    const avalanche = { ...last.avalanche, ...change };
    return { ...rest, days: [...days.slice(0, -1), { ...last, avalanche }] };
  };
  const withDays = (change: (days: SampleHistoryDay[]) => unknown[]) => ({
    days: change(body().days),
  });
  const last = (change: Record<string, unknown>) => toApiHistoryDays(withLast(change))?.at(-1);

  it("GivenADayWithNoRatingOrNoProblemsRead_ThenBothAreNull", () => {
    expect(last({ danger: null, problems: null })?.avalanche).toMatchObject({
      danger: null,
      problems: null,
    });
  });

  const rated = { level: 2, rating: "moderate", display: "" };
  it.each([
    ["no days", { days: [] }],
    ["a day missing", withDays((days) => days.filter((_, i) => i !== 3))],
    ["a day that doesn't exist", withDays(([first]) => [{ ...first, date: "2026-02-30" }])],
    ["more days than the API gives", sampleHistoryBody({ from: "2026-10-01", to: "2027-06-08" })],
    ["a day with no avalanche field", withDays((days) => days.map(({ date }) => ({ date })))],
    [
      "a level off the scale",
      withLast({ danger: { upper: rated, middle: rated, lower: { ...rated, level: 6 } } }),
    ],
    [
      "a level and another word",
      withLast({ danger: { upper: rated, middle: rated, lower: { ...rated, level: 3 } } }),
    ],
    ["a band missing", withLast({ danger: { upper: rated, middle: rated } })],
    ["no problems field", withLast({ problems: undefined })],
    ["a problem with no name", withLast({ problems: [{ rank: 1, locations: [] }] })],
    ["a link that is a script", withLast({ url: "javascript:alert(1)" })],
    ["no center", withLast({ center: null })],
  ])("Given %s_ThenTheWholeAnswerIsUnreadable", (_name, answer) => {
    expect(toApiHistoryDays(answer)).toBeUndefined();
  });
});

import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import BenchmarkPage from "./page";

const session = vi.hoisted(() => ({ token: "token-1" as string | null }));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === "medi_session" && session.token ? { name, value: session.token } : undefined,
  }),
}));

const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));
const stubApi = (respond: (path: string, init?: RequestInit) => Promise<Response>) => {
  const fetch = vi.fn((url: string, init?: RequestInit) => respond(new URL(url).pathname, init));
  vi.stubGlobal("fetch", fetch);
  return fetch;
};
const digest = (error: unknown) => String((error as { digest?: unknown }).digest ?? "");
const plain = (html: string) => html.split(/<[^>]*>/).join("");

const rogers = {
  id: "rogers-pass",
  name: "Rogers Pass",
  status: "ok",
  station: {
    id: "2A99P",
    name: "Glacier Ridge",
    network: "BC snow station",
    elevation: 6200,
    distance: 2.6,
    url: "https://open.canada.ca/data/en/dataset/x",
  },
  from: "2026-10-31",
  to: "2026-12-29",
  scores: [
    {
      model: "ecmwf_ifs",
      daysAhead: 1,
      days: 54,
      measuredInches: 6.2,
      forecastInches: 5.6,
      ratio: 0.9,
      correlation: 0.77,
    },
    {
      model: "ecmwf_ifs",
      daysAhead: 3,
      days: 50,
      measuredInches: 6,
      forecastInches: 7.2,
      ratio: 1.2,
      correlation: 0.6,
    },
  ],
};
const answer = (sites: unknown[]) => ({ minDays: 20, minMeasuredInches: 1, sites });

beforeEach(() => {
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.spyOn(console, "error").mockImplementation(() => {});
});
afterEach(() => {
  session.token = "token-1";
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("BenchmarkPage", () => {
  it("GivenScores_WhenOpened_ThenEachSiteByModelAndDaysAheadWithTheToken", async () => {
    const fetch = stubApi(() => reply(answer([rogers])));
    const html = renderToStaticMarkup(await BenchmarkPage());
    const text = plain(html);
    expect(fetch).toHaveBeenCalledTimes(1);
    const [url, init] = fetch.mock.calls[0]!;
    expect(new URL(url).pathname).toBe("/forecast-scores/benchmark");
    expect((init?.headers as Record<string, string>).authorization).toBe("Bearer token-1");
    expect(text).toContain("Rogers Pass");
    expect(text).toContain("Glacier Ridge, a BC snow station, 2.6 mi away, Oct 31 to Dec 29.");
    expect(text).toContain("1 day ahead");
    expect(text).toContain("3 days ahead");
    expect(text).toContain("ECMWF");
    expect(text).toContain("90%54 days, correlation 0.77");
    expect(text).toContain("120%50 days, correlation 0.60");
    expect(text).toContain("Open Government Licence - British Columbia");
  });

  it("GivenASiteWithNoScoredDays_WhenOpened_ThenSaysSoAndShowsNoTable", async () => {
    stubApi(() => reply(answer([{ ...rogers, status: "no_scored_days", scores: [] }])));
    const html = renderToStaticMarkup(await BenchmarkPage());
    expect(plain(html)).toContain("Rogers Pass has no scored days yet");
    expect(html).not.toContain("<table");
    expect(plain(html)).not.toContain("No data");
  });

  it("GivenNoSession_WhenOpened_ThenGoesToSignInWithoutAskingTheApi", async () => {
    session.token = null;
    const fetch = stubApi(() => reply({}));
    const error = await BenchmarkPage().catch((e: unknown) => e);
    expect(digest(error)).toContain("/sign-in");
    expect(fetch).not.toHaveBeenCalled();
  });

  it("GivenTheApiRefusesTheSignIn_WhenOpened_ThenGoesToSignIn", async () => {
    stubApi(() => reply({ code: "unauthenticated" }, 401));
    const error = await BenchmarkPage().catch((e: unknown) => e);
    expect(digest(error)).toContain("/sign-in");
  });

  it.each([
    ["502", () => reply({ code: "source_failed" }, 502)],
    ["an odd answer", () => reply({ sites: "x" })],
  ])("GivenTheApiAnswers %s_WhenOpened_ThenSaysTheScoresDidntLoad", async (_name, respond) => {
    stubApi(respond);
    expect(plain(renderToStaticMarkup(await BenchmarkPage()))).toContain(
      "The benchmark scores didn&#x27;t load.",
    );
  });
});

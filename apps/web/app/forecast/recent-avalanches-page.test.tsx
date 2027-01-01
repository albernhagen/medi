import type { ReactNode } from "react";
import { prerender } from "react-dom/static";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { recentAvalanchesAction } from "./actions";
import {
  activityBody,
  avalancheBody,
  reportBody,
  sixAvalanches,
  sourceBody,
} from "./activity-sample";
import ForecastPage from "./page";
import { sampleAvalancheBody, sampleForecast } from "./sample";

// "Recent avalanches nearby" in the Avalanche view (MEDI-693), over a stand-in for the API.

const session = vi.hoisted(() => ({ token: "token-1" as string | null }));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === "medi_session" && session.token ? { name, value: session.token } : undefined,
  }),
}));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {} }),
}));

const point = { latitude: "39.11539", longitude: "-107.6584" };
const reply = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  Promise.resolve(new Response(JSON.stringify(body), { status, headers }));
const plain = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replaceAll("&#x27;", "'");

// In force at the page's clock, for the same day, with one problem on north to east slopes.
const forecast = (change: object = {}) => ({
  ...sampleAvalancheBody(),
  issuedAt: "2026-02-20T13:55:00Z",
  expiresAt: "2026-02-21T13:55:00Z",
  problems: [
    {
      name: "Persistent Slab",
      rank: 1,
      likelihood: "likely",
      size: { min: 1, max: 2 },
      locations: ["north", "northeast", "east"].map((aspect) => ({ aspect, elevation: "middle" })),
      discussion: "",
    },
  ],
  ...change,
});

let activity = () => reply(activityBody(sixAvalanches()));
let avalanche = () => reply(forecast());
let weather = () => reply(sampleForecast());
let urls: string[] = [];

beforeEach(() => {
  vi.useFakeTimers({ now: new Date("2026-02-20T18:00:00Z"), toFake: ["Date"] });
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.spyOn(console, "error").mockImplementation(() => {});
  activity = () => reply(activityBody(sixAvalanches()));
  avalanche = () => reply(forecast());
  weather = () => reply(sampleForecast());
  urls = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((url: string) => {
      urls.push(url.replace("http://api:8080", ""));
      if (url.includes("/avalanche/activity")) return activity();
      if (url.includes("/avalanche/forecast")) return avalanche();
      if (url.includes("/weather/forecast")) return weather();
      if (url.includes("/avalanche/reports")) return reply({ reports: [], total: 0 });
      return reply({ code: "source_failed" }, 502);
    }),
  );
});
afterEach(() => {
  session.token = "token-1";
  vi.useRealTimers();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

async function open(view = "avalanche") {
  const page: ReactNode = await ForecastPage({
    searchParams: Promise.resolve({ ...point, view }),
  });
  return new Response((await prerender(page)).prelude).text();
}

/** What streamed into the block, from its switch to its last link, wherever the stream put it. */
const block = (html: string) => {
  const from = html.indexOf('aria-label="Days to show"');
  return html.slice(from, html.indexOf("See on the map", from));
};
const canadian = () => {
  const f = sampleForecast();
  return reply({ ...f, point: { ...f.point, countryCode: "CA" } });
};

describe("ForecastPage with recent avalanches", () => {
  it("GivenAvalanchesNearby_ThenThePatternTheRoseTheNewestFiveAndTheCreditsShow", async () => {
    const html = await open();
    expect(urls.filter((url) => url.includes("activity"))).toEqual([
      "/avalanche/activity?days=7&latitude=39.11539&longitude=-107.6584",
    ]);
    expect(html).toContain('<h2 id="recent-avalanches-heading">Recent avalanches nearby</h2>');
    const own = block(html);
    const words = plain(own);
    expect(words).toContain("Most on north to east slopes near treeline. 2 triggered by people.");
    expect(words).toContain("4 of 6 match today's persistent slab problem.");
    // The same drawing as the forecast's problem: four of its 24 cells are on.
    expect(own.match(/class="rose-on"/g)).toHaveLength(4);
    expect(own.match(/class="rose-off"/g)).toHaveLength(20);
    const [first, rest] = [own.slice(0, own.indexOf('<details class="report-more"')), own];
    expect(first.match(/<li class="report">/g)).toHaveLength(5);
    expect(rest.match(/<li class="report">/g)).toHaveLength(6);
    expect(words).toContain("Show all 6");
    expect(own).toContain('href="https://avalanche.state.co.us/invented/1"');
    expect(words).toMatch(/Counts only what was reported to Avalanche Canada.* and Colorado/);
    expect(own).toContain('href="https://avalanche.ca/min"');
    expect(html).toContain('href="/areas?latitude=39.11539&amp;longitude=-107.6584"');
    expect(own).not.toMatch(/danger-\d/);
  });

  it("GivenReportersWords_ThenNoneReachThePage", async () => {
    expect(await open()).not.toMatch(/Jane Invented|onerror|Somewhere/);
  });

  it("GivenACanadianPoint_ThenTheBlockShowsAndThePublicReportsStay", async () => {
    weather = canadian;
    const html = await open();
    expect(plain(block(html))).toContain("6 avalanches reported");
    // overview-page.test.tsx holds the order of the view's sections.
    expect(html).toContain('<section class="avalanche-reports"');
  });

  it("GivenNothingReported_ThenSaysItDoesNotMeanNoneHappened", async () => {
    activity = () => reply(activityBody([reportBody(1, [])]));
    const own = block(await open());
    expect(plain(own)).toContain(
      "No avalanches reported nearby in the last 7 days. Few people report here, so this does not mean none happened.",
    );
    expect(own).not.toMatch(/rose-on|class="report"/);
    expect(plain(own)).toContain("Counts only what was reported to");
  });

  it("GivenAStaleSource_ThenSaysReportsMayBeMissingAndWhenItWasRead", async () => {
    const sources = [sourceBody({ status: "stale" })];
    activity = () => reply(activityBody([reportBody(1, [avalancheBody()])], { sources }));
    expect(plain(block(await open()))).toContain(
      "Some reports may be missing. Avalanche Canada Mountain Information Network last read Fri, Feb 20, 10:50 AM MST.",
    );
  });

  it("GivenAnExpiredForecast_ThenNoMatchButTheAvalanchesStay", async () => {
    avalanche = () => reply(forecast({ expired: true }));
    const words = plain(block(await open()));
    expect(words).toContain("6 avalanches reported");
    expect(words).not.toContain("match today");
  });

  it("GivenTheForecastRunsOut_ThenAKeptPageDropsTheMatch (MEDI-651)", async () => {
    expect(block(await open())).toMatch(
      /data-valid-until="2026-02-21T13:55:00Z" data-after-expiry=""><p>4 of 6/,
    );
  });

  it.each([
    ["fails", () => reply({ code: "store_unavailable" }, 503), "Recent avalanches didn't load"],
    [
      "is rate limited",
      () => reply({ code: "rate_limited" }, 429, { "Retry-After": "40" }),
      "Try again in 40 seconds",
    ],
  ])("GivenTheRoute %s_ThenTheBlockSaysSoAndTheRestShows", async (_, answer, says) => {
    activity = answer;
    const html = await open();
    expect(plain(block(html))).toContain(says);
    expect(html).toContain('class="danger-mountain"');
    expect(plain(html)).toContain("What the avalanche center says");
    expect(plain(html)).not.toContain("No avalanches reported");
  });

  it("GivenTheDanger_ThenTheBlockDoesntChangeIt", async () => {
    const danger = (html: string) =>
      /<div class="danger-days[^]*?<h3 class="row-heading">Ava/.exec(html)?.[0];
    const withSome = danger(await open());
    activity = () => reply(activityBody([]));
    expect(withSome).toBeTruthy();
    expect(danger(await open())).toBe(withSome);
  });

  it("GivenAnotherView_ThenTheRouteIsNotAsked", async () => {
    for (const view of ["overview", "charts"]) await open(view);
    expect(urls.some((url) => url.includes("activity"))).toBe(false);
  });
});

describe("recentAvalanchesAction", () => {
  const ask = (days: unknown, page = point) => recentAvalanchesAction(page, "America/Denver", days);

  it("GivenThirtyDays_ThenOneCallForThatRange", async () => {
    const shown = await ask(30);
    expect(urls).toEqual(["/avalanche/activity?days=30&latitude=39.11539&longitude=-107.6584"]);
    expect(shown).toMatchObject({ kind: "shown", days: 30, count: 6 });
    expect(JSON.stringify(shown)).not.toMatch(/Jane|onerror|Somewhere/);
  });

  it("GivenAnythingElseFromTheBrowser_ThenNoCall", async () => {
    for (const days of [365, "7", null]) expect(await ask(days)).toEqual({ kind: "failed" });
    expect(await ask(7, { latitude: "999", longitude: "0" })).toEqual({ kind: "failed" });
    expect(urls).toEqual([]);
  });

  it("GivenTheSessionEnded_ThenGoesToSignInAndBackToThePoint", async () => {
    session.token = null;
    await expect(ask(30)).rejects.toMatchObject({
      digest: expect.stringContaining("/sign-in?next=%2Fforecast%3Flatitude%3D39.11539"),
    });
  });
});

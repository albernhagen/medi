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

// "Recent reports nearby" in the Avalanche view (MEDI-693, MEDI-764), over a stand-in for the API, for a
// US point: an account that reads CAIC gets its records, any other doesn't. reports-page.test.tsx has a
// Canadian point.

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
describe("ForecastPage with recent avalanches", () => {
  it("GivenAvalanchesNearby_ThenThePatternTheRoseTheNewestFiveAndTheCreditsShow", async () => {
    const html = await open();
    expect(urls.filter((url) => url.includes("activity"))).toEqual([
      "/avalanche/activity?days=7&latitude=39.11539&longitude=-107.6584",
    ]);
    expect(html).toContain('<h2 id="recent-avalanches-heading">Recent reports nearby</h2>');
    const own = block(html);
    const words = plain(own);
    expect(words).toContain("Most on north to east slopes near treeline. 2 triggered by people.");
    expect(words).toContain("4 of 6 match today's persistent slab problem.");
    // The same drawing as the forecast's problem: four of its 24 cells are on.
    expect(own.match(/class="rose-on"/g)).toHaveLength(4);
    expect(own.match(/class="rose-off"/g)).toHaveLength(20);
    const avalanches = own.slice(0, own.indexOf(">Field reports</h3>"));
    const [first, rest] = [
      avalanches.slice(0, avalanches.indexOf('<details class="report-more"')),
      avalanches,
    ];
    expect(first.match(/<li class="report">/g)).toHaveLength(5);
    expect(rest.match(/<li class="report">/g)).toHaveLength(6);
    expect(words).toContain("Show all 6");
    expect(own).toContain('href="https://avalanche.state.co.us/invented/1"');
    expect(words).toMatch(/Counts only what was reported to Avalanche Canada.* and Colorado/);
    expect(own).toContain('href="https://avalanche.ca/min"');
    // "See on the map": this point's Maps view.
    expect(html).toMatch(/href="\/forecast\?latitude=39\.11539[^"]*view=maps#maps"/);
    expect(own).not.toMatch(/danger-\d/);
  });

  it("GivenFieldReports_ThenTheSentenceCountsTheSignsAndTheNewestFiveShowWithShowAll", async () => {
    const cracking = { sign: "cracking", strength: "Moderate" };
    const collapsing = { sign: "collapsing", strength: "" };
    const text = "Cold and clear.\nOne whumpf.\nFacets under the slab.\nTurned around early.";
    const reports = [
      reportBody(1, [avalancheBody()], { instability: [cracking, collapsing], text }),
      reportBody(2, [], {
        instability: [cracking],
        approximateLocation: true,
        region: "Front Range",
        title: "Berthoud Pass",
        text: "Quiet.",
      }),
      reportBody(3, [], { instability: [{ sign: "none", strength: "" }] }),
      ...[4, 5, 6, 7, 8].map((n) => reportBody(n, [])),
    ];
    activity = () => reply(activityBody(reports));
    const own = block(await open());
    const words = plain(own);
    expect(words).toContain(
      "8 field reports within 31 miles in the last 7 days. 2 noted cracking and 1 noted collapsing.",
    );
    // After the avalanche sentence, rose and match line, before the avalanche list.
    expect(words.indexOf("match today")).toBeLessThan(words.indexOf("8 field reports"));
    expect(own.indexOf("field reports within")).toBeLessThan(own.indexOf('<li class="report">'));
    const list = own.slice(own.indexOf(">Field reports</h3>"));
    const first = list.slice(0, list.indexOf('<details class="report-more"'));
    expect(first.match(/<li class="report">/g)).toHaveLength(5);
    expect(list.match(/<li class="report">/g)).toHaveLength(8);
    expect(plain(list)).toContain("Show all 8 field reports");
    expect(plain(list)).toContain("Thursday, Feb 19, 3.2 miles away.");
    expect(plain(list)).toContain("Signs of instability: Cracking (Moderate), Collapsing.");
    expect(plain(list)).toContain("No signs of instability.");
    expect(plain(list)).toContain("Avalanche seen");
    expect(plain(list)).toContain("No avalanche reported");
    expect(plain(list)).toContain("Front Range.");
    expect(list).toContain("<h4>Berthoud Pass</h4>");
    expect(list).toContain('href="https://avalanche.state.co.us/invented/2"');
    // The first three lines, and all of it behind "Show more", which needs no JavaScript.
    expect(list).toContain(
      '<p class="quoted-text report-preview">Cold and clear.\nOne whumpf.\nFacets under the slab. …</p>',
    );
    expect(plain(list)).toContain("Show more");
    expect(list).toContain(`<p class="quoted-text">${text}</p>`);
    expect(list).toContain('<p class="quoted-text">Quiet.</p>');
    // Only the report the source flagged.
    expect(plain(list).match(/location approximate/g)).toHaveLength(1);
    expect(plain(list)).toMatch(/Wednesday, Feb 18, [\d.]+ miles away, location approximate\./);
  });

  it("GivenReportersWords_ThenTheyShowAsTextAndNeverAsHtml", async () => {
    const html = await open();
    const own = block(html);
    expect(own).toContain("&lt;script&gt;alert(1)&lt;/script&gt; met Jane Invented");
    expect(own).toContain("&lt;img src=x onerror=alert(1)&gt;");
    expect(own).toContain("&lt;b&gt;Somewhere&lt;/b&gt;");
    expect(own).not.toMatch(/<script>alert|<img src=x|<b>Somewhere/);
  });

  it("GivenNoSigns_ThenSaysNoneWereNoted", async () => {
    expect(plain(block(await open()))).toContain(
      "6 field reports within 31 miles in the last 7 days. None noted cracking or collapsing.",
    );
  });

  it("GivenAnAccountThatIsntACaicReader_ThenItsListHasWhatTheApiSentAndNoCaic", async () => {
    const sources = [sourceBody()];
    const own = { source: "avcan", url: "https://avalanche.ca/min", text: "Settled snow." };
    activity = () => reply(activityBody([reportBody(1, [], own)], { sources }));
    const words = plain(block(await open()));
    expect(words).toContain("1 field report within 31 miles in the last 7 days.");
    expect(words).toContain("Settled snow.");
    expect(words).toContain("Source's reports page");
    expect(words).not.toContain("Colorado");
  });

  it("GivenNoFieldReports_ThenSaysSoAndTheAvalanchePartStays", async () => {
    activity = () => reply(activityBody([]));
    const own = block(await open());
    const words = plain(own);
    expect(words).toContain("No avalanches reported nearby in the last 7 days.");
    expect(words).toContain("No field reports nearby in the last 7 days.");
    expect(own).not.toContain(">Field reports</h3>");
  });

  it("GivenNothingReported_ThenSaysItDoesNotMeanNoneHappened", async () => {
    activity = () => reply(activityBody([reportBody(1, [])]));
    const own = block(await open());
    expect(plain(own)).toContain(
      "No avalanches reported nearby in the last 7 days. Few people report here, so this does not mean none happened.",
    );
    expect(own).not.toMatch(/rose-on/);
    expect(plain(own)).toContain("Counts only what was reported to");
  });

  it("GivenASourceReadToday_ThenSaysWhenAndThatNothingIsMissing", async () => {
    const words = plain(block(await open()));
    expect(words).toContain(
      "Avalanche Canada Mountain Information Network reports read Fri, Feb 20, 10:50 AM MST.",
    );
    expect(words).not.toContain("may be missing");
  });

  it("GivenAStaleSource_ThenSaysReportsMayBeMissingAndWhenItWasRead", async () => {
    const sources = [sourceBody({ status: "stale" })];
    activity = () => reply(activityBody([reportBody(1, [avalancheBody()])], { sources }));
    expect(plain(block(await open()))).toContain(
      "Some reports may be missing. Avalanche Canada Mountain Information Network reports read Fri, Feb 20, 10:50 AM MST.",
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
    ["fails", () => reply({ code: "store_unavailable" }, 503), "Recent reports didn't load"],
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
  const ask = (days: unknown, page = point) =>
    recentAvalanchesAction(page, "America/Denver", "imperial", days);

  it("GivenThirtyDays_ThenOneCallForThatRange", async () => {
    const shown = await ask(30);
    expect(urls).toEqual(["/avalanche/activity?days=30&latitude=39.11539&longitude=-107.6584"]);
    expect(shown).toMatchObject({ kind: "shown", days: 30, count: 6 });
    expect(shown).toMatchObject({ fieldCount: 6 });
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

import type { ReactNode } from "react";
import { prerender } from "react-dom/static";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { activityBody, avalancheBody, reportBody, sourceBody } from "./activity-sample";
import ForecastPage from "./page";
import { sampleCanadianAvalancheBody, sampleForecast } from "./sample";

// A Canadian point's public reports in the Field reports list of "Recent reports nearby" (MEDI-77,
// MEDI-764): the activity answer lists them, and GET /avalanche/reports gives the rest of each.

const session = vi.hoisted(() => ({ token: "token-1" as string | null }));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === "medi_session" && session.token ? { name, value: session.token } : undefined,
  }),
}));
// The line with the data's age reads the app router, which only Next.js mounts (MEDI-647).
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {} }),
}));

const input = { latitude: "51.3014", longitude: "-117.52" };
const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));
const plain = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replaceAll("&#x27;", "'");

/** What GET /avalanche/reports says of report `i`. */
function published(i: number, change: Record<string, unknown> = {}) {
  return {
    id: `r${i}`,
    date: `2026-02-${20 - i}`,
    distanceMiles: 2.24 + i,
    title: `Report ${i}`,
    region: "Selkirks",
    activities: ["skiing"],
    sawAvalanche: false,
    instability: [],
    comments: "",
    avalanches: [],
    ...change,
  };
}

/** What GET /avalanche/activity says of the same report: no activities, and fewer signs. */
const listed = (i: number, change: object = {}) =>
  reportBody(i, [], {
    id: `r${i}`,
    source: "avcan",
    url: "https://avalanche.ca/min",
    title: `Report ${i}`,
    region: "Selkirks",
    text: "",
    ...change,
  });

const detailed = published(1, {
  sawAvalanche: true,
  activities: ["skiing", "iceClimbing"],
  instability: ["whumpfing", "windLoading", "newSnow"],
  comments: "Cold and clear.\nOne whumpf.",
  avalanches: [
    {
      size: "1",
      aspect: "W, NW",
      elevation: "belowTreeline",
      trigger: "natural",
      problem: "stormSlab",
    },
  ],
});

let activity = () => reply({});
let reports = () => reply({});
let urls: string[] = [];

beforeEach(() => {
  vi.useFakeTimers({ now: new Date("2026-02-20T18:00:00Z"), toFake: ["Date"] });
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.spyOn(console, "error").mockImplementation(() => {});
  activity = () =>
    reply(
      activityBody(
        [
          reportBody(1, [avalancheBody()], {
            id: "r1",
            source: "avcan",
            url: "https://avalanche.ca/min",
            instability: [{ sign: "collapsing", strength: "" }],
          }),
          ...[2, 3, 4, 5, 6, 7].map((i) => listed(i)),
        ],
        { sources: [sourceBody()] },
      ),
    );
  reports = () =>
    reply({ reports: [detailed, ...[2, 3, 4, 5, 6, 7].map((i) => published(i))], total: 7 });
  urls = [];
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

async function open(country = "CA") {
  const forecast = sampleForecast();
  vi.stubGlobal(
    "fetch",
    vi.fn((url: string) => {
      urls.push(url);
      if (url.includes("/avalanche/activity")) return activity();
      if (url.includes("/avalanche/reports")) return reports();
      if (url.includes("/avalanche/forecast")) return reply(sampleCanadianAvalancheBody());
      if (url.includes("/weather/forecast")) {
        const point = { ...forecast.point, countryCode: country, timeZone: "America/Vancouver" };
        return reply({ ...forecast, point });
      }
      return reply({ code: "source_failed" }, 502);
    }),
  );
  const page: ReactNode = await ForecastPage({
    searchParams: Promise.resolve({ ...input, view: "avalanche" }),
  });
  return new Response((await prerender(page)).prelude).text();
}

/** What streamed into the block, from its switch to its last link. */
const block = (html: string) => {
  const from = html.indexOf('aria-label="Days to show"');
  return html.slice(from, html.indexOf("See on the map", from));
};
const list = (html: string) => {
  const own = block(html);
  const from = own.indexOf(">Field reports</h3>");
  return from < 0 ? "" : own.slice(from);
};
const times = (html: string, text: string) => plain(html).split(text).length - 1;

describe("ForecastPage with a Canadian point's public reports", () => {
  it("GivenTheyLoad_ThenEachShowsOnceInTheFieldReportsListWithEveryFieldOfTheOldList", async () => {
    const html = await open();
    expect(urls).toContain("http://api:8080/avalanche/reports?latitude=51.3014&longitude=-117.52");
    expect(html).not.toContain("Public reports nearby");
    const own = list(html);
    const words = plain(own);
    for (const i of [1, 2, 7]) {
      expect(own.split(`<h4>Report ${i}</h4>`)).toHaveLength(2);
    }
    expect(own.match(/<li class="report">/g)).toHaveLength(7);
    expect(words).toContain("Show all 7 field reports");
    expect(words).toContain("Thursday, Feb 19, 3.2 miles away.");
    expect(words).toContain("Selkirks. Skiing, ice climbing.");
    expect(words).toContain("Avalanche seen");
    expect(words).toContain(
      "Size 1, storm slab, W and NW aspects, below treeline, natural trigger.",
    );
    expect(words).toContain("Signs of instability: Whumpfing, Wind loading, New snow.");
    expect(times(html, "Cold and clear.\nOne whumpf.")).toBe(1);
    expect(own).toContain('href="https://avalanche.ca/min"');
    // The sentence counts what the activity answer counts.
    expect(plain(block(html))).toContain("7 field reports within 31 miles in the last 7 days. 1");
    expect(own).not.toMatch(/danger-[1-5]/);
  });

  it("GivenAReportWithHtml_ThenItIsText", async () => {
    const html = "<img src=x onerror=alert(1)>";
    reports = () =>
      reply({ reports: [published(2, { title: html, comments: "<b>bold</b>" })], total: 1 });
    const own = list(await open());
    expect(own).toContain("&lt;img src=x onerror=alert(1)&gt;");
    expect(own).toContain("&lt;b&gt;bold&lt;/b&gt;");
    expect(own).not.toMatch(/<img|<b>/);
  });

  it("GivenTheReportsFail_ThenTheListStaysAndSaysDetailsAreMissing", async () => {
    reports = () => reply({ code: "source_failed" }, 502);
    const words = plain(list(await open()));
    expect(words).toContain("Report 2");
    expect(words).not.toContain("Skiing");
    expect(words).toContain("Medi couldn't load all of the public reports' details");
  });

  it("GivenTheActivityFails_ThenThePublicReportsStillShow", async () => {
    activity = () => reply({ code: "store_unavailable" }, 503);
    const html = await open();
    expect(plain(block(html))).toContain("Recent reports didn't load");
    const words = plain(list(html));
    expect(words).toContain("Cold and clear.");
    expect(words).toContain("Selkirks. Skiing, ice climbing.");
    expect(words).toContain("Source's reports page");
    // The reports' source is still named and linked without the activity answer's credits.
    expect(words).toContain(
      "Counts only what was reported to Avalanche Canada Mountain Information Network.",
    );
    expect(list(html)).toContain(
      '<a href="https://avalanche.ca/min" rel="noreferrer">Avalanche Canada Mountain Information Network</a>',
    );
  });

  it("GivenNoReportsNearby_ThenSaysNoFieldReports", async () => {
    activity = () => reply(activityBody([], { sources: [sourceBody()] }));
    reports = () => reply({ reports: [], total: 0 });
    const html = await open();
    expect(plain(block(html))).toContain("No field reports nearby in the last 7 days.");
    expect(list(html)).toBe("");
  });

  it("GivenAUsPoint_ThenNoPublicReportsCall", async () => {
    await open("us");
    expect(urls.some((url) => url.includes("/avalanche/reports"))).toBe(false);
  });
});

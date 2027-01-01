import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { prerender } from "react-dom/static";
import { beforeEach, afterEach, describe, expect, it, vi } from "vitest";
import Loading from "./loading";
import ForecastPage from "./page";
import { AREA_VIEWS, PAGE_SECTIONS, type AreaView } from "./page-sections";
import { sampleAvalancheBody, sampleForecast } from "./sample";
import { sampleSeasonBody } from "./season-sample";

// The area page's eight views (MEDI-706, MEDI-757, MEDI-811), rendered as the server does, over a stand-in for the API.

const address = vi.hoisted(() => ({ query: null as URLSearchParams | null }));
vi.mock("next/headers", () => ({
  cookies: async () => ({ get: () => ({ name: "medi_session", value: "token-1" }) }),
}));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {}, replace: () => {} }),
  useSearchParams: () => address.query,
}));

const NOW = new Date("2026-02-20T18:00:00Z");
const point = { latitude: "39.11539", longitude: "-107.6584" };
const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));
const plain = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replaceAll("&#x27;", "'");

const VIDEO = {
  areaId: "a1",
  summary: "Invented snow.",
  video: {
    title: "x",
    url: "https://www.youtube.com/watch?v=a",
    publishedAt: "2026-02-20T01:00:00Z",
  },
};
const MESA_LAKES = {
  id: "a1",
  name: "Mesa Lakes",
  latitude: 39.11539,
  longitude: -107.6584,
  placeName: "",
  createdAt: "2026-02-01T09:00:00Z",
  elevations: [{ label: "Lake", feet: 10536 }],
};
let saved: object[] = [];
let chartModels: () => Promise<Response> = () => reply({ hidden: null });
let avalanche: () => Promise<Response> = () => reply(sampleAvalancheBody());
beforeEach(() => {
  vi.useFakeTimers({ now: NOW, toFake: ["Date"] });
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.stubEnv("MEDI_ACCURACY_ENABLED", "true");
  vi.spyOn(console, "error").mockImplementation(() => {});
  saved = [];
  chartModels = () => reply({ hidden: null });
  avalanche = () => reply(sampleAvalancheBody());
});
afterEach(() => {
  address.query = null;
  vi.useRealTimers();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

/** Waits for every streamed part, as the browser gets it once the stream ends. */
const streamed = async (page: ReactNode) => new Response((await prerender(page)).prelude).text();

async function open(params: Record<string, string>, render = streamed): Promise<string> {
  vi.stubGlobal(
    "fetch",
    vi.fn((url: string) => {
      const { pathname } = new URL(url);
      if (pathname === "/areas") return reply({ areas: saved });
      if (pathname === "/areas/a1/video-summary") return reply(VIDEO);
      if (pathname === "/weather/forecast") return reply(sampleForecast());
      if (pathname === "/avalanche/forecast") return avalanche();
      if (pathname === "/chart-models") return chartModels();
      if (pathname === "/snow/season") return reply(sampleSeasonBody());
      return reply({ code: "source_failed" }, 502);
    }),
  );
  const page: ReactNode = await ForecastPage({
    searchParams: Promise.resolve({ ...point, ...params }),
  });
  return render(page);
}

const nav = (html: string) => /<nav [^>]*aria-label="Area sections"[^]*?<\/nav>/.exec(html)![0];
const homes = (view: AreaView) =>
  PAGE_SECTIONS.filter(
    (s) => s.view === view || ("alsoIn" in s && (s.alsoIn as readonly string[]).includes(view)),
  ).map((s) => s.id as string);

describe("the area page's views", () => {
  it.each(AREA_VIEWS)("GivenTheView_%s_ThenOnlyItsOwnSectionsShow", async (view) => {
    saved = [MESA_LAKES];
    const html = await open({ view });
    const ids = [...html.matchAll(/<section [^>]*?\bid="([^"]+)"/g)].map((m) => m[1]!);
    expect(ids.length).toBeGreaterThan(0);
    for (const id of ids) expect(homes(view)).toContain(id);
    // One header, sub nav and footer in every view, and no "On this page" row.
    expect(html.match(/<h1>/g)).toHaveLength(1);
    expect(html).toContain('<footer id="sources"');
    expect(html).not.toContain("On this page");
    expect([...nav(html).matchAll(/aria-current="page"/g)]).toHaveLength(1);
    expect(nav(html)).toMatch(
      new RegExp(`view=${view}"[^>]*aria-current|aria-current="page"[^>]*view=${view}"`),
    );
  });

  it("GivenNoViewOrAnUnknownOne_ThenOverview", async () => {
    for (const params of [{}, { view: "nope" }]) {
      const html = await open(params as Record<string, string>);
      expect(html).toContain('<section id="snow"');
      expect(html).toContain('<section id="avalanche"');
      expect(html).not.toContain('<section id="hourly"');
      expect(html).not.toContain('<section id="nearby"');
    }
  });

  it("GivenTheSubNav_ThenItsPlainLinksKeepTheRestOfTheAddress", async () => {
    saved = [MESA_LAKES];
    const html = await open({ area: "a1", elevation: "12500", day: "2026-02-21", view: "charts" });
    const links = [...nav(html).matchAll(/<a [^>]*href="([^"]+)"/g)].map((m) =>
      Object.fromEntries(new URLSearchParams(m[1]!.replaceAll("&amp;", "&").split("?")[1])),
    );
    const kept = { ...point, area: "a1", elevation: "12500", day: "2026-02-21" };
    expect(links).toEqual(AREA_VIEWS.map((view) => ({ ...kept, view })));
  });

  it("GivenASharedLinkToTheOldWeatherView_ThenChartsOpensAndTheLinksSayCharts (MEDI-757)", async () => {
    const html = await open({ view: "weather" });
    expect(html).toContain('<section id="hourly"');
    expect(html).toContain('<section id="by-model"');
    expect(plain(nav(html))).toMatch(/^OverviewChartsAvalanche/);
    expect(html).not.toContain("view=weather");
  });

  it("GivenTheAccuracyIsSwitchedOff_ThenTheHistoryViewHasOnlyTheHistory (MEDI-701)", async () => {
    vi.stubEnv("MEDI_ACCURACY_ENABLED", "");
    const html = await open({ view: "history" });
    expect(plain(nav(html))).toContain("History");
    expect(html).toContain('<section id="history"');
    expect(html).not.toContain("forecast-accuracy");
  });

  it("GivenADayChosenOnTheStake_ThenOverviewMarksItAndTheChartsOpenOnIt", async () => {
    const overview = await open({ day: "2026-02-22" });
    const marked = overview
      .split('<div class="day-card">')
      .filter((c) => /class="day-card-press" aria-current="true"/.test(c));
    expect(marked).toHaveLength(1);
    expect(plain(marked[0]!)).toContain("February 22");
    expect(await open({ view: "charts", day: "2026-02-21" })).toContain(
      'aria-valuetext="Saturday, February 21, 3 PM"',
    );
    // A day the forecast doesn't have is ignored.
    expect(await open({ view: "charts", day: "1999-01-01" })).toContain(
      "Friday, February 20, 11 PM",
    );
  });
});

describe("the account's choice of models (MEDI-428)", () => {
  const ECMWF = 'class="line model-ecmwf" d=';

  it("GivenAModelSwitchedOff_ThenChartsDrawWithoutItAndTheRestOfThePageKeepsIt", async () => {
    const overview = await open({});
    const charts = await open({ view: "charts" });
    expect(charts).toContain(ECMWF);
    chartModels = () => reply({ hidden: ["EcmwIfs"] });
    const without = await open({ view: "charts" });
    expect(without).not.toContain(ECMWF);
    expect(without).toContain('class="line model-gfs" d=');
    const table = (html: string) => /<section id="by-model"[^]*?<\/section>/.exec(html)![0];
    expect(table(without)).toBe(table(charts));
    // The headline and the 14-day strip.
    expect(await open({})).toBe(overview);
  });

  it.each([
    ["fails", () => reply({ code: "chart_models_unavailable" }, 503)],
    ["never answers", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
  ])("GivenItsReadThat_%s_ThenTheChartsStillShowWithEveryModel", async (_, answer) => {
    chartModels = answer;
    expect(await open({ view: "charts" })).toContain(ECMWF);
  });
});

describe("links from Overview to a section in another view", () => {
  const LINK =
    /<a href="([^"]+)">What the avalanche center says<\/a>(?:<!-- -->)?, in the Avalanche view\./;
  const summary = { kind: "summary", danger: [], problems: [], discussion: "<p>Thin cover.</p>" };
  const unrated = { danger: [], message: "", bottomLine: "<p>Forecasts resume in March.</p>" };

  it.each([
    ["a summary with no ratings", summary, "gave no danger ratings", "Its full text is under"],
    ["no rating for today", unrated, "No rating for today", "note for this period is"],
  ])(
    "Given_%s_ThenOverviewLinksTheCentersTextAndAvalancheHasItBelow",
    async (_, body, says, at) => {
      avalanche = () => reply({ ...sampleAvalancheBody(), ...body });
      const overview = await open({ area: "a1" });
      expect(plain(overview)).toContain(says);
      expect(plain(overview)).toContain(at);
      expect(overview).not.toContain('id="avalanche-text"');
      expect(plain(overview)).not.toMatch(/, below\.|is below\./);
      expect(LINK.exec(overview)?.[1]?.replaceAll("&amp;", "&")).toBe(
        `/forecast?latitude=39.11539&longitude=-107.6584&area=a1&view=avalanche#avalanche-text`,
      );

      const own = await open({ view: "avalanche" });
      expect(own).toContain('id="avalanche-text"');
      expect(plain(own)).toMatch(/“What the avalanche center says”, below\.|is below\./);
      expect(own).not.toMatch(LINK);
    },
  );

  it("GivenADayChosenOnThePage_ThenThePercentOfNormalLinkKeepsIt", async () => {
    // The browser's address has the day; the query the server read doesn't.
    address.query = new URLSearchParams({ ...point, view: "overview", day: "2026-02-22" });
    const html = await open({ view: "overview" });
    const href = /<a href="([^"]+)">Snowpack is \d+% of normal<\/a>/.exec(html)![1]!;
    expect(href.replaceAll("&amp;", "&")).toBe(
      "/forecast?latitude=39.11539&longitude=-107.6584&view=snowpack&day=2026-02-22#season-snowpack",
    );
  });
});

describe("today's danger beside the Avalanche link", () => {
  // The streamed chip follows the page, in its own hidden block.
  const chip = (html: string) =>
    /<span class="area-nav-danger"[^>]+><span>(?:<span [^>]*>[^<]*<\/span>)*<\/span><\/span>/.exec(
      html,
    )?.[0] ?? null;

  it("GivenACurrentRating_ThenOnlyTheHighestNumberShowsInItsColour", async () => {
    for (const view of AREA_VIEWS) {
      const found = chip(await open({ view }))!;
      expect(found).toContain('<span class="danger-chip danger-swatch-4">4</span>');
      // The word and "danger" are for screen readers, which name the link "Avalanche, danger 4 High".
      const shown = found.replaceAll(/<span class="visually-hidden">[^<]*<\/span>/g, "");
      expect(plain(shown).trim()).toBe("4");
      expect(plain(found).trim()).toBe(", danger 4 High");
    }
  });

  it("GivenTheRatingIsStillLoading_ThenItsPlaceIsHeldBesideTheName (MEDI-757)", async () => {
    avalanche = () => new Promise<Response>(() => {});
    const html = await open({}, async (page) => renderToStaticMarkup(page));
    expect(nav(html)).toMatch(
      /Avalanche<\/span>(?:<!--[^<>]*-->)*<span class="area-nav-danger"><\/span>/,
    );
  });

  it("GivenNoCurrentRating_ThenNoNumber", async () => {
    for (const answer of [
      () => reply({ ...sampleAvalancheBody(), expired: true }),
      () => reply({ code: "no_zone" }, 404),
      () => reply({}, 502),
    ]) {
      avalanche = answer;
      const html = await open({});
      expect(chip(html)).toBeNull();
      expect(plain(nav(html))).toContain("Avalanche");
    }
  });
});

describe("the header", () => {
  const head = (html: string) => /<header class="forecast-head">[^]*?<\/header>/.exec(html)![0];

  it("GivenASavedArea_ThenManageHoldsItsControlsAndFullAddress", async () => {
    saved = [MESA_LAKES];
    const top = head(await open({ area: "a1", view: "snowpack" }));
    expect(top).toContain("<h1>Mesa Lakes</h1>");
    expect(top.match(/>Manage<\/button>/g)).toHaveLength(1);
    const panel = /<div id="([^"]+)" class="area-manage" hidden="">([^]*)<\/div>/.exec(top)!;
    expect(top).toContain(`aria-expanded="false" aria-controls="${panel[1]}"`);
    const words = plain(panel[2]!);
    let from = -1;
    for (const part of [
      "Refresh",
      "Edit elevations",
      "Rename",
      "Delete",
      "Grand Mesa, Mesa County, Colorado, United States",
    ]) {
      expect(words.indexOf(part)).toBeGreaterThan(from);
      from = words.indexOf(part);
    }
    expect(top).not.toContain("Save this area");
  });

  it("GivenACustomArea_ThenATagBesideItsName_AndNoneOnAnOfficialPlaceOrAnUnsavedOne (MEDI-847)", async () => {
    saved = [{ ...MESA_LAKES, official: false, placeId: "" }];
    expect(head(await open({ area: "a1" }))).toContain(
      '<h1>Mesa Lakes</h1><span class="custom-tag" title="Only you see this place">Custom</span>',
    );
    saved = [{ ...MESA_LAKES, official: true, placeId: "mesa-lakes-co" }];
    const official = head(await open({ area: "a1" }));
    expect(official).toContain("<h1>Mesa Lakes</h1>");
    expect(official).not.toContain("custom-tag");
    saved = [];
    expect(head(await open({}))).not.toContain("custom-tag");
  });

  it("GivenAPlaceThatIsntSaved_ThenSaveAndNoManage", async () => {
    const top = head(await open({}));
    expect(top).toContain("Save this area");
    expect(top).toContain(">Refresh</button>");
    expect(top).not.toMatch(/Manage|Rename|Delete|Edit elevations/);
    expect(plain(top)).toMatch(
      /10,536 ft · Mesa County, Colorado · Weather forecast from Thu, Feb 19, 5:00 PM MST/,
    );
  });
});

describe("Sources and the loading state", () => {
  it("GivenAnyView_ThenSourcesIsAClosedDisclosureAndTheCreditStillShows", async () => {
    for (const view of AREA_VIEWS) {
      const html = await open({ view });
      const foot = html.slice(html.indexOf('<footer id="sources"'), html.indexOf("</footer>"));
      expect(foot).toMatch(/<details class="sources-more"><summary><h2 id="sources-heading">/);
      expect(foot.slice(foot.indexOf("</details>"))).toContain("Open-Meteo.com");
    }
  });

  it("GivenTheForecastIsLoading_ThenTheHeaderAndSubNavShowWithTheViewMarked", () => {
    address.query = new URLSearchParams({ ...point, name: "Wolf Creek Pass", view: "avalanche" });
    const html = renderToStaticMarkup(<Loading />);
    expect(html).toContain("<h1>Wolf Creek Pass</h1>");
    expect(plain(nav(html))).toBe("OverviewChartsAvalancheDiscussionSnowpackMapsHistory");
    // The danger's place is held, so the names after it don't move when the page comes (MEDI-757).
    expect(nav(html)).toContain('<span class="area-nav-danger"></span>');
    expect(nav(html)).not.toContain("area-nav-held");
    const current = nav(html)
      .split("<li>")
      .find((li) => li.includes('aria-current="page"'));
    expect(plain(current!)).toContain("Avalanche");
    expect(html).toContain("Loading the forecast");
    // A saved area always has a Tomer tab (MEDI-907).
    address.query = new URLSearchParams({ ...point, area: "a1" });
    expect(plain(nav(renderToStaticMarkup(<Loading />)))).toContain("DiscussionTomerSnowpack");
    // No point in the address: no area, so no views.
    address.query = new URLSearchParams();
    expect(renderToStaticMarkup(<Loading />)).not.toContain("Area sections");
  });
});

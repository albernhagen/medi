import { readFileSync } from "node:fs";
import { prerender } from "react-dom/static";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { stationsBody } from "./nearby-sample";
import ForecastPage from "./page";
import { AREA_VIEWS, type AreaView } from "./page-sections";
import {
  sampleAvalancheBody,
  sampleCanadianAvalancheBody,
  sampleForecast,
  sampleTownForecastBody,
} from "./sample";
import { sampleSeasonBody } from "./season-sample";

// Overview (MEDI-707) and the order of the other views, rendered as the server does over a stand-in
// for the API, for a saved area with every part's data.

vi.mock("next/headers", () => ({
  cookies: async () => ({ get: () => ({ name: "medi_session", value: "token-1" }) }),
}));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {}, replace: () => {} }),
}));

// Noon at the point on the sample's Friday, the day its avalanche forecast is for.
const NOW = new Date("2026-02-20T19:00:00Z");
const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));
const summary = {
  areaId: "a1",
  status: "ready",
  summary: "Snow on Friday, then a break.",
  suggestions: {
    ride: [],
    avoid: [{ title: "Persistent Slab", where: "N", places: [], reason: "Likely." }],
  },
  watch: ["Wind on the ridges"],
  gaps: [],
  createdAt: "2026-02-20T14:00:00Z",
  forecastUrl: "https://avalanche.state.co.us/",
};
const video = {
  areaId: "a1",
  summary: "Invented snow.",
  video: {
    title: "x",
    url: "https://www.youtube.com/watch?v=a",
    publishedAt: "2026-02-20T01:00:00Z",
  },
};
const EVERYTHING: Record<string, () => Promise<Response>> = {
  "/areas": () =>
    reply({
      areas: [
        {
          id: "a1",
          name: "Mesa Lakes",
          latitude: 39.11539,
          longitude: -107.6584,
          placeName: "",
          createdAt: "2026-02-01T09:00:00Z",
        },
      ],
    }),
  "/areas/a1/summary": () => reply(summary),
  "/areas/a1/video-summary": () => reply(video),
  "/weather/forecast": () => reply(sampleForecast()),
  "/avalanche/forecast": () => reply(sampleAvalancheBody()),
  "/snow/season": () => reply(sampleSeasonBody()),
  "/snow/stations": () => {
    const body = stationsBody();
    return reply({ ...body, stations: body.stations.map((s) => ({ ...s, date: "2026-02-20" })) });
  },
};
const canadianForecast = () => {
  const f = sampleForecast();
  return reply({
    ...f,
    point: { ...f.point, country: "Canada", countryCode: "CA", timeZone: "America/Vancouver" },
  });
};

beforeEach(() => {
  vi.useFakeTimers({ now: NOW, toFake: ["Date"] });
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.stubEnv("MEDI_ACCURACY_ENABLED", "true");
  vi.spyOn(console, "error").mockImplementation(() => {});
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const plain = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replaceAll("&#x27;", "'");

/** Puts each streamed part where its loading line was, as the browser does. */
function settle(html: string): string {
  let page = html;
  for (;;) {
    const part = /<div hidden(?:="")? id="S:([^"]+)">/.exec(page);
    if (!part) return page;
    const from = part.index + part[0].length;
    let depth = 1;
    let end = from;
    for (const tag of page.slice(from).matchAll(/<(\/?)div\b[^>]*>/g)) {
      depth += tag[1] ? -1 : 1;
      end = from + tag.index;
      if (depth === 0) break;
    }
    const content = page.slice(from, end);
    page = page.slice(0, part.index) + page.slice(end + "</div>".length);
    const place = page.indexOf(`<template id="B:${part[1]}"></template>`);
    const close = page.indexOf("<!--/$-->", place);
    page = page.slice(0, place) + content + page.slice(close);
  }
}

async function open(
  view: AreaView,
  answers: Record<string, () => Promise<Response>> = {},
): Promise<string> {
  const api = { ...EVERYTHING, ...answers };
  vi.stubGlobal(
    "fetch",
    vi.fn((url: string) => {
      const answer = api[new URL(url).pathname];
      return answer ? answer() : reply({ code: "source_failed" }, 502);
    }),
  );
  const page = await ForecastPage({
    searchParams: Promise.resolve({
      latitude: "39.11539",
      longitude: "-107.6584",
      area: "a1",
      view,
    }),
  });
  const { prelude } = await prerender(page);
  const html = await new Response(prelude).text();
  return settle(html);
}

const expectOrder = (html: string, marks: string[]) => {
  const at = marks.map((mark) => html.indexOf(mark));
  expect(Object.fromEntries(marks.map((m, i) => [m, at[i]! >= 0]))).toEqual(
    Object.fromEntries(marks.map((m) => [m, true])),
  );
  expect([...at].sort((a, b) => a - b)).toEqual(at);
};
const section = (html: string, id: string) => {
  const from = html.indexOf(`<section id="${id}"`);
  return html.slice(from, html.indexOf("</section>", from));
};
const links = (html: string) =>
  Object.fromEntries(
    [...html.matchAll(/<a href="(\/forecast[^"]+)"[^>]*>([^<]+)<\/a>/g)].map((m) => [
      m[2]!.replace("&#x27;", "'"),
      m[1]!.replaceAll("&amp;", "&").replace(/^.*&area=a1/, ""),
    ]),
  );
const warned = () =>
  reply({ ...sampleAvalancheBody(), notices: [{ kind: "warning", content: "<p>Stay out.</p>" }] });

describe("Overview", () => {
  it("GivenEveryPart_ThenWarningReadingsDangerBesideTheStormDaysAndLinksInOrder", async () => {
    const html = await open("overview", { "/avalanche/forecast": warned });
    expectOrder(html, [
      "<strong>Avalanche warning</strong>",
      ">Temperature<",
      ">Wind<",
      ">Sky<",
      ">Snow on the ground<",
      '<section id="avalanche"',
      '<section id="snow"',
      "Snow on Friday, then a break.",
      '<section id="days"',
      ">Snowpack is 124% of normal</a>",
      '<footer id="sources"',
    ]);
    expect(html.match(/<div class="now-reading">/g)).toHaveLength(4);
    expect(plain(html)).toContain(
      "Avalanche warning, with the forecast that runs until Fri, Feb 20, 4:30 PM MST. Read the warning",
    );
    // The warning's text, the drawings and the suggestions are in the Avalanche view.
    expect(html).not.toMatch(/Stay out|danger-mountain|<svg width="140"|Wind on the ridges/);
    expect(plain(html)).toContain("Snowpack is 124% of normal, 3 snow stations nearby");
  });

  it("GivenEachLink_ThenItOpensTheNamedViewAtItsSection", async () => {
    expect(links(await open("overview", { "/avalanche/forecast": warned }))).toMatchObject({
      "Read the warning": "&view=avalanche#avalanche",
      "Problems, the center's forecast and recent avalanches": "&view=avalanche#avalanche",
      "Hour by hour, by elevation and by model": "&view=charts#hourly",
      "What the weather office says": "&view=discussion#discussion",
      "What Chris Tomer says": "&view=tomer#video-summary",
      "Snowpack is 124% of normal": "&view=snowpack#season-snowpack",
    });
  });

  it.each([
    [
      "no video summary",
      () => reply({ areaId: "a1", video: null }),
      "No summary for this area yet.",
    ],
    ["one that didn't load", () => reply({}, 503), "couldn't be loaded. Reload the page"],
    ["an odd answer", () => reply({ video: 3 }), "couldn't be loaded. Reload the page"],
  ])("Given %s_ThenASavedAreaKeepsItsTomerTabAndLink (MEDI-907)", async (_, answer, said) => {
    const answers = { "/areas/a1/video-summary": answer };
    expect(links(await open("overview", answers))).toHaveProperty("What Chris Tomer says");
    const html = await open("tomer", answers);
    expect(html).toMatch(/aria-current="page"[^>]*view=tomer|view=tomer"[^>]*aria-current="page"/);
    const shown = plain(section(html, "video-summary"));
    expect(shown).toContain(said);
    expect(shown).not.toMatch(/nothing|didn't say/i);
  });

  it("GivenAPlaceThatIsntSaved_ThenNoTomerTabOrLink_AndItsAddressOpensOverview (MEDI-757)", async () => {
    for (const view of ["overview", "tomer"] as const) {
      const html = await open(view, { "/areas": () => reply({ areas: [] }) });
      expect(html).toContain('<section id="snow"');
      expect(plain(html)).not.toContain("Tomer");
      expect(links(html)).toHaveProperty("What the weather office says");
    }
  });

  it("GivenACurrentForecast_ThenEachBandIsHeardAsNumberWordAndBandWithTheProblemsInWords", async () => {
    const danger = section(await open("overview"), "avalanche");
    expect(plain(danger)).toContain(
      "Today, Fri Feb 204 High, Above treeline4 High, Near treeline3 Considerable, Below treeline" +
        "Tomorrow, Sat Feb 213 Considerable, Above treeline",
    );
    expect(danger).toContain('<span class="danger-chip danger-swatch-4">4</span>');
    expect(plain(danger)).toMatch(
      /Persistent Slab [A-Z][a-z ]+, size [\d. to]+, northwest to east/,
    );
    expect(danger).not.toContain("<svg");
  });

  it.each([
    ["a full forecast", {}],
    ["one rating", { linkOnly: true, overallDanger: { level: 3, rating: "considerable" } }],
    ["a text summary", { kind: "summary" }],
  ])("GivenACurrentForecast_ThenItsCenterZoneExpiryAndOriginalAreNamed (%s)", async (_, change) => {
    const body = sampleAvalancheBody();
    const forecast = { ...body, zone: { ...body.zone, name: "Grand Mesa" }, ...change };
    const answers = { "/avalanche/forecast": () => reply(forecast) };
    const html = section(await open("overview", answers), "avalanche");
    expect(plain(html)).toContain(
      "Avalanche dangerColorado Avalanche Information Center · Grand Mesa. " +
        "Avalanche forecast for today, issued Thu, Feb 19, 4:30 PM MST, expires Fri, Feb 20, 4:30 PM MST. " +
        "Original forecast",
    );
    expect(html).toContain(
      '<a class="standalone-link" href="https://avalanche.state.co.us/?lat=39.11539&amp;lng=-107.6584" rel="noreferrer">Original forecast</a>',
    );
  });

  it("GivenTodaysSunTimes_ThenTheyShowOutsideTheClosedExplanation", async () => {
    const days = section(await open("overview"), "days");
    const inView = days.replace(/<details class="how-to-read">[^]*?<\/details>/, "");
    expect(plain(inView)).toContain("Today the sun rises at 7:02 AM and sets at 5:48 PM.");
  });

  it("GivenNoData_ThenThePartIsLeftOutWithNoDashOrEmptyHeading", async () => {
    const { conditions: _conditions, ...bare } = sampleForecast();
    void _conditions;
    const failed = () => reply({}, 502);
    const html = await open("overview", {
      "/weather/forecast": () => reply(bare),
      "/areas/a1/summary": failed,
      "/snow/season": failed,
      "/snow/stations": failed,
      "/avalanche/forecast": () => reply({ ...sampleAvalancheBody(), problems: [] }),
    });
    // Temperature and wind come from the models; the sky and the snow have no source here.
    expect(html.match(/<div class="now-reading">/g)).toHaveLength(2);
    const top = html.slice(html.indexOf('class="area-view"'), html.indexOf('<section id="days"'));
    expect(plain(top)).not.toMatch(/—|AI summary|Avalanche problems|Sky/);
    expect(html).not.toContain("problem-lines");
    expect(html).not.toContain("Snowpack is ");
    expect(html).not.toContain("Read the warning");
  });

  it("GivenNoCurrentAvalancheForecast_ThenTheExistingSentenceAndNoRating", async () => {
    const html = await open("overview", {
      "/avalanche/forecast": () => reply({ ...sampleAvalancheBody(), expired: true }),
    });
    const danger = section(html, "avalanche");
    expect(plain(danger)).toContain(
      "No new avalanche forecast since Thu, Feb 19, so there is no danger rating to show.",
    );
    expect(danger).not.toMatch(/danger-swatch|problem-lines/);
  });

  it("GivenOneRatingForTheWholeZone_ThenItsChipAndTheCentersOwnPage", async () => {
    const html = await open("overview", {
      "/avalanche/forecast": () =>
        reply({
          ...sampleAvalancheBody(),
          linkOnly: true,
          overallDanger: { level: 3, rating: "considerable" },
        }),
    });
    const danger = section(html, "avalanche");
    expect(plain(danger)).toContain("3 Considerable, Whole zone");
    expect(danger).toContain(
      'href="https://avalanche.state.co.us/?lat=39.11539&amp;lng=-107.6584"',
    );
  });

  it("GivenACanadianPoint_ThenItsWarningsLeadToTheirTextAndTheForecastIsCredited", async () => {
    const answers = {
      "/weather/forecast": canadianForecast,
      "/weather/town-forecast": () => reply(sampleTownForecastBody()),
      "/avalanche/forecast": () =>
        reply({ ...sampleCanadianAvalancheBody(), notices: [], expiresAt: "2026-12-27T00:00:00Z" }),
    };
    const html = await open("overview", answers);
    expect(plain(html)).toContain(
      "Snowfall warning, until Fri, Feb 20, 1:30 PM PST. Read the warning",
    );
    expect(links(html)["Read the warning"]).toBe("&view=avalanche#alerts");
    expect(html).not.toContain("Heavy snowfall is expected.");
    expect(plain(section(html, "avalanche"))).toContain(
      "Issued by Parks Canada, through Avalanche Canada.",
    );
    // A band with no rating has the center's words and no chip.
    expect(plain(section(html, "avalanche"))).toContain("Early Season, Treeline");
    expect(await open("avalanche", answers)).toContain("Heavy snowfall is expected.");
  });

  // With no percent-of-normal line the day cards are the last thing above the footer (MEDI-755).
  it("GivenNothingAfterTheDays_ThenNoStyleTakesTheGapUnderTheDayCardsAway", () => {
    const css = readFileSync(new URL("./overview.css", import.meta.url), "utf8");
    const rules = [...css.matchAll(/([^{}]*\.forecast-days[^{}]*)\{([^}]*)\}/g)];
    const bottom = rules.flatMap(([, , body]) =>
      [...body!.matchAll(/padding(?:-bottom|-block(?:-end)?)?\s*:\s*([^;]+);/g)].map((m) => m[1]),
    );
    expect(bottom).toEqual(["var(--space-2)"]);
  });

  it("GivenThePhonesStyles_ThenTheReadingsAreTwoByTwoAndNothingIsADangerColourButTheChips", () => {
    const css = readFileSync(new URL("./overview.css", import.meta.url), "utf8");
    const phone = css.slice(css.indexOf("@media (max-width: 700px)"));
    expect(phone).toMatch(/\.readings \{\s*grid-template-columns: repeat\(2, minmax\(0, 1fr\)\);/);
    // Tokens only, and flat.
    expect(css).not.toMatch(/var\(--danger|#[0-9a-f]{3,8}\b|box-shadow|gradient/i);
  });
});

describe("the order inside the other views", () => {
  it("GivenCharts_ThenHoursThenModels_AndNoForecaster (MEDI-757)", async () => {
    const html = await open("charts");
    expectOrder(html, ['<section id="hourly"', '<section id="by-model"']);
    expect(html).not.toMatch(/<section id="(discussion|video-summary)"/);
    // Sources lists only what the view shown used.
    expect(html).not.toMatch(/Weather office|Chris Tomer&#x27;s video/);
  });

  it("GivenAvalanche_ThenTheWarningDangerProblemsSuggestionsTheCentersWordsThenReports", async () => {
    const html = await open("avalanche", {
      "/weather/forecast": canadianForecast,
      "/weather/town-forecast": () => reply(sampleTownForecastBody()),
      "/avalanche/forecast": warned,
    });
    expectOrder(html, [
      '<section id="alerts"',
      '<section id="avalanche"',
      "Stay out.",
      "Colorado Avalanche Information Center",
      'class="danger-mountain"',
      "Avalanche problems",
      '<section class="ai-summary"',
      "<h3>Avoid</h3>",
      "Watch: ",
      '<section id="avalanche-text"',
      '<section id="recent-avalanches"',
    ]);
  });

  it("GivenSnowpack_ThenTheSeasonTheStationsThenTheMapAndPlaces", async () => {
    const html = await open("snowpack", {
      "/avalanche/zones": () => reply({ type: "FeatureCollection", features: [], sources: [] }),
      "/places/around": () => reply({ places: [] }),
    });
    expectOrder(html, [
      '<section id="season-snowpack"',
      '<section id="nearby"',
      "<h3>Snow stations</h3>",
      "Invented Mesa",
      'id="nearby-map',
      "<h3>Places</h3>",
    ]);
  });

  it.each([
    ["overview", ["days"], "their range narrows because models drop out"],
    [
      "charts",
      ["hourly", "by-model"],
      "Point at a chart or move the slider to read every chart at that hour.",
    ],
    ["snowpack", ["season-snowpack", "nearby"], "New snow is the rise in the measured depth"],
  ] as const)(
    "Given_%s_ThenEachSectionsExplanationIsInOneClosedDisclosure",
    async (view, ids, words) => {
      const html = await open(view);
      for (const id of ids) {
        const from = html.indexOf(`<section id="${id}"`);
        const next = html.indexOf('<section id="', from + 1);
        const own = html.slice(from, next < 0 ? undefined : next);
        expect(own.match(/<details class="how-to-read">/g)).toHaveLength(1);
      }
      const inside = [...html.matchAll(/<details class="how-to-read">([^]*?)<\/details>/g)];
      expect(inside.map((m) => plain(m[1]!)).join(" ")).toContain(words);
      const outside = html.replace(/<details class="how-to-read">[^]*?<\/details>/g, "");
      expect(plain(outside)).not.toContain(words);
    },
  );
});

// The page's clock is Friday at noon.
describe("which day the avalanche forecast is for (MEDI-781)", () => {
  const BOTH = ["overview", "avalanche"] as const;
  const danger = async (view: AreaView, change: object) => {
    const forecast = { ...sampleAvalancheBody(), ...change };
    const html = await open(view, { "/avalanche/forecast": () => reply(forecast) });
    return plain(section(html, "avalanche"));
  };

  it.each([
    [
      "today's",
      { issuedAt: "2026-02-20T13:55:00Z", expiresAt: "2026-02-21T13:55:00Z" },
      "Avalanche forecast for today, issued Fri, Feb 20, 6:55 AM MST, expires Sat, Feb 21, 6:55 AM MST. ",
    ],
    [
      "tomorrow's",
      { issuedAt: "2026-02-20T19:00:01Z", expiresAt: "2026-02-21T23:30:00Z" },
      "Avalanche forecast for tomorrow, issued Fri, Feb 20, 12:00 PM MST, expires Sat, Feb 21, 4:30 PM MST. ",
    ],
  ])("Given%s_ThenBothViewsSayTheDayAndWhenItWasIssued", async (_, times, line) => {
    for (const view of BOTH) expect(await danger(view, times)).toContain(line);
  });

  it("GivenYesterdaysStillInForce_ThenBothViewsSaySo", async () => {
    vi.setSystemTime(new Date("2026-02-20T13:00:00Z")); // 6 AM
    const times = { issuedAt: "2026-02-19T14:00:00Z", expiresAt: "2026-02-20T14:00:00Z" };
    for (const view of BOTH) {
      expect(await danger(view, times)).toContain(
        "Yesterday's avalanche forecast, still in force, issued Thu, Feb 19, 7:00 AM MST, " +
          "expires Fri, Feb 20, 7:00 AM MST. ",
      );
    }
  });

  it("GivenOneForSeveralDaysEndingThisMorning_ThenNeitherViewCallsItYesterdays", async () => {
    vi.setSystemTime(new Date("2026-02-20T13:00:00Z")); // 6 AM
    const times = { issuedAt: "2026-02-17T23:00:00Z", expiresAt: "2026-02-20T14:00:00Z" };
    for (const view of BOTH) {
      const words = await danger(view, times);
      expect(words).toContain(
        "Avalanche forecast still in force, issued Tue, Feb 17, 4:00 PM MST, " +
          "expires Fri, Feb 20, 7:00 AM MST. ",
      );
      expect(words).not.toContain("Yesterday's");
    }
  });

  it("GivenTheEvening_ThenBothViewsKeepTodaysDangerOrSayNoneIsSaved (MEDI-885)", async () => {
    vi.setSystemTime(new Date("2026-02-20T01:15:00Z")); // 6:15 PM on Thu Feb 19
    const band = { level: 2, rating: "moderate" };
    const until = "2026-02-20T07:00:00Z";
    const endedToday = {
      danger: { day: "today", date: "2026-02-19", upper: band, middle: band, lower: band },
      endedAt: "2026-02-19T23:30:00Z",
      until,
    };
    for (const view of BOTH) {
      const kept = await danger(view, { endedToday });
      const today = kept.slice(kept.indexOf("Today, Thu Feb 19"), kept.indexOf("Tomorrow, Fri"));
      expect(today).toMatch(/From the forecast that ended at 4:30 PM\./);
      expect(today).toContain("2 Moderate");
      expect(today).not.toContain("4 High");
      expect(kept).toContain("Avalanche forecast for tomorrow, issued");
      const none = await danger(view, {});
      expect(none).toContain(
        "Medi has no saved rating for today. This forecast starts Fri Feb 20.",
      );
      expect(none).not.toContain("Today, ");
    }
    // A kept page drops today's rating, in the tab too, at midnight.
    const html = await open("avalanche", {
      "/avalanche/forecast": () => reply({ ...sampleAvalancheBody(), endedToday }),
    });
    expect(html).toContain(
      `class="danger-day" data-valid-until="${until}" data-after-expiry="Today&#x27;s rating ended at midnight."`,
    );
    expect(html).toContain(`class="area-nav-danger" data-valid-until="${until}"`);
  });

  it("GivenNoPublishTime_ThenTheLineIsLeftOutAndTheDangerStays", async () => {
    for (const view of BOTH) {
      const words = await danger(view, { issuedAt: "0001-01-01T00:00:00Z" });
      expect(words).not.toMatch(/issued|expires|Avalanche forecast for|\. \./i);
      expect(words).toContain("4 High");
      expect(words).toContain("Original forecast");
    }
  });
});

describe("when each source is from (MEDI-756)", () => {
  const WEATHER = "Weather forecast from Thu, Feb 19, 5:00 PM MST";
  /** The API's sample stations, read on the page's day. */
  const stations = (readingAt: string | null) => ({
    "/snow/stations": () => {
      const body = stationsBody();
      const read = { date: "2026-02-20", readingAt };
      return reply({ ...body, stations: body.stations.map((s) => ({ ...s, ...read })) });
    },
  });
  const nowLine = (html: string) =>
    plain(/<p class="note quiet readings-time">[^]*?<\/p>/.exec(html)?.[0] ?? "none");

  it("GivenAStationsReading_WhenOverviewShows_ThenItsTimeIsUnderTheReadings", async () => {
    const html = await open("overview", stations("2026-02-20T08:00:00Z"));
    expect(nowLine(html)).toBe("Snow on the ground from Fri, Feb 20, 1:00 AM MST");
    expect(html).toContain('<time dateTime="2026-02-20T08:00:00Z">');
  });

  it.each([
    ["no station answers", { "/snow/stations": () => reply({}, 502) }],
    ["the API sends no reading time", stations(null)],
    ["the point is in Canada", { "/weather/forecast": canadianForecast }],
  ])("Given %s_WhenOverviewShows_ThenTheReadingsHaveTheForecastsTime", async (_, answers) => {
    expect(nowLine(await open("overview", answers))).toMatch(
      /^Weather forecast from Thu, Feb 19, [45]:00 PM (MST|PST)$/,
    );
  });

  it("GivenChartsAndTheForecastersViews_ThenTheForecastsTimeIsUnderBothHeadingsAndEachWriterHasItsOwn", async () => {
    const discussion = {
      officeId: "GJT",
      officeName: "Grand Junction",
      productName: "Area Forecast Discussion",
      issuedAt: "2026-02-20T18:00:00Z",
      text: ".SHORT TERM...\nSnow.\n",
      url: "https://forecast.weather.gov/product.php?site=GJT",
    };
    const html = await open("charts");
    expect(plain(section(html, "hourly"))).toContain(WEATHER);
    expect(plain(section(html, "by-model"))).toMatch(new RegExp(`^Snow by model${WEATHER}`));
    const office = await open("discussion", { "/weather/discussion": () => reply(discussion) });
    expect(plain(section(office, "discussion"))).toContain("Issued Fri, Feb 20, 11:00 AM MST.");
    expect(plain(section(await open("tomer"), "video-summary"))).toContain(
      "Video from Thu, Feb 19, 6:00 PM MST. Watch it on YouTube",
    );
  });

  it("GivenTheSnowpackView_ThenEachStationAndTheSeasonChartSayWhen", async () => {
    const html = await open("snowpack", stations("2026-02-20T08:00:00Z"));
    expect(plain(html).split("Reading from Fri, Feb 20, 1:00 AM MST")).toHaveLength(4);
    expect(section(html, "season-snowpack")).toContain(
      'Newest value from <time dateTime="2026-12-29">Tue, Dec 29</time>.',
    );
  });

  it("GivenAnyView_ThenTheHeaderHasTheForecastsTimeOnce", async () => {
    for (const view of AREA_VIEWS) {
      const html = await open(view);
      const head = plain(/<header class="forecast-head">[^]*?<\/header>/.exec(html)![0]);
      expect(head.split(WEATHER)).toHaveLength(2);
      expect(html).not.toMatch(/Forecast as of|Updated/);
    }
  });
});

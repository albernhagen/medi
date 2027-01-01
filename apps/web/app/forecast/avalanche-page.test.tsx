import { readFileSync } from "node:fs";
import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { prerender } from "react-dom/static";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import ForecastPage from "./page";
import { sampleAvalancheBody, sampleCanadianAvalancheBody, sampleForecast } from "./sample";

// The page reads the session cookie through next/headers, which needs a Next.js request. Tests set
// the cookie's token here; null is a signed-out visitor.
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

const input = { latitude: "39.11539", longitude: "-107.65840" };
const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));
const plain = (html: string) => html.split(/<[^>]*>/).join("");
/** Danger colours: a band, swatch or class for levels 1 to 5. */
const DANGER_COLOUR = /danger-[1-5]/;

/** Waits for every streamed part, as the browser gets it once the stream ends. */
const streamed = async (node: ReactNode) => {
  const { prelude } = await prerender(node);
  return new Response(prelude).text();
};

type Body = ReturnType<typeof sampleAvalancheBody>;
const avalanche =
  (change: (b: Body) => unknown = (b) => b) =>
  () =>
    reply(change(sampleAvalancheBody()));

async function render(
  caic: () => Promise<Response>,
  {
    weather = () => reply(sampleForecast()),
    finish = streamed,
  }: {
    weather?: () => Promise<Response>;
    finish?: (node: ReactNode) => Promise<string> | string;
  } = {},
) {
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  const fetch = vi.fn((url: string) => {
    if (url.includes("/avalanche/forecast")) return caic();
    if (url.includes("/weather/forecast")) return weather();
    return reply({ code: "source_failed" }, 502);
  });
  vi.stubGlobal("fetch", fetch);
  vi.spyOn(console, "error").mockImplementation(() => {});
  try {
    const page = await finish(
      await ForecastPage({ searchParams: Promise.resolve({ ...input, view: "avalanche" }) }),
    );
    return { page, text: plain(page), urls: fetch.mock.calls.map(([url]) => url) };
  } finally {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  }
}

/** "What the avalanche center says", from the finished stream, up to the CAIC or reports part. */
const centerSection = (page: string) => {
  const start = page.lastIndexOf('aria-labelledby="avalanche-text-heading"');
  return page.slice(start, page.indexOf("</details>", start));
};

/** The danger section beside the summary, from the finished stream. */
const dangerSection = (page: string) => {
  const start = page.lastIndexOf('<section id="avalanche"');
  return page.slice(start, page.indexOf("</section>", start));
};

describe("ForecastPage with the avalanche forecast", () => {
  it("GivenAUsPointInAZone_WhenThePageOpens_ThenShowsDangerProblemsTextTimesAndLinks", async () => {
    const { page, urls } = await render(
      avalanche((b) => ({
        ...b,
        discussion: "<p>A weak <strong>base</strong>.</p><ul><li>Avoid steep slopes</li></ul>",
        problems: b.problems.map((p, i) => ({ ...p, discussion: i ? "" : "<p>Weak snow.</p>" })),
      })),
    );
    expect(urls).toContain(
      "http://api:8080/avalanche/forecast?latitude=39.11539&longitude=-107.6584",
    );
    // The danger block: two days side by side, each headed with its date, in the center's
    // ratings, top band first.
    const top = dangerSection(page);
    expect(top).toContain(
      '<h2 id="avalanche-heading">Avalanche danger</h2><p class="quiet zone-name">Colorado Avalanche Information Center<!-- --> · Grand Mesa</p>',
    );
    expect(top).toContain('<div class="danger-days"><div class="danger-day">');
    expect(plain(top)).toContain(
      "Fri Feb 204 High, Above treeline4 High, Near treeline3 Considerable, Below treeline" +
        "Sat Feb 213 Considerable, Above treeline3 Considerable, Near treeline3 Considerable, Below treeline",
    );
    expect(top.match(/class="danger-mountain"/g)).toHaveLength(2);
    expect(top).toMatch(/class="band danger-4"/);
    expect(plain(top)).not.toContain("forecast day");
    // Issue and expiry times in the point's zone, beside the danger, and the original.
    expect(plain(top)).toContain(
      "Issued Thu, Feb 19, 4:30 PM MST, expires Fri, Feb 20, 4:30 PM MST.",
    );
    expect(top).toContain('href="https://avalanche.state.co.us/?lat=39.11539&amp;lng=-107.6584"');
    // The problem rows sit in the danger section, under the danger blocks (MEDI-290).
    expect(plain(top)).toContain("Persistent Slab");
    expect(plain(top)).toContain(
      "North, northeast, east, northwest above treeline; north, northeast, east, northwest near treeline",
    );
    expect(top).toContain('role="img" aria-label="Likelihood: very likely"');
    expect(plain(top)).toContain("Each ring is an elevation band: above treeline in the centre");
    expect(plain(top)).not.toContain("Weak snow.");
    // What the avalanche center says: the bottom line shows; the problem notes, the whole
    // discussion and the field reports link are in place behind "Read the full forecast".
    const words = centerSection(page);
    expect(words).toContain('<h2 id="avalanche-text-heading">What the avalanche center says</h2>');
    expect(plain(words)).toContain(
      "Word for word from Colorado Avalanche Information Center, by Ben Pritchett.",
    );
    const [shown = "", full = ""] = words.split('<details class="read-more">');
    expect(shown).toContain('<blockquote class="quote center-text"><p>The Avalanche Warning');
    expect(full).toMatch(/^<summary>Read the full forecast<\/summary>/);
    expect(plain(full)).toContain("Persistent SlabWeak snow.");
    expect(full).toContain(
      "<p>A weak <strong>base</strong>.</p><ul><li>Avoid steep slopes</li></ul>",
    );
    expect(full).toContain('href="https://avalanche.state.co.us/observations/view-field-reports"');
    // It streams into the forecasters' block, after the danger as its view has them.
    const block = page.indexOf('<div class="forecast-wrap forecasters">');
    expect(block).toBeGreaterThan(page.indexOf('<div class="forecast-wrap forecast-top">'));
  });

  it("GivenScriptsAndEventHandlersInTheText_WhenShown_ThenNoneReachesThePage", async () => {
    const { page, text } = await render(
      avalanche((b) => ({
        ...b,
        bottomLine:
          '<p onmouseover="alert(1)">Stay safe<script>alert("x")</script></p><img src=x onerror=alert(2)><a href="javascript:alert(3)">here</a>',
      })),
    );
    expect(page).not.toMatch(/<script>alert|onmouseover|onerror|<img|javascript:/i);
    expect(text).toContain("Stay safe");
    expect(text).toContain("here");
  });

  it("GivenATableInTheDiscussion_WhenShown_ThenItScrollsInItsOwnBox", async () => {
    const { page } = await render(
      avalanche((b) => ({
        ...b,
        discussion: "<table><tr><th>Site</th><td>12 in</td></tr></table>",
      })),
    );
    expect(page).toContain(
      '<div class="center-table" tabindex="0" role="region" aria-label="Colorado Avalanche Information Center discussion table"><table><tbody><tr><th>Site</th><td>12 in</td></tr></tbody></table></div>',
    );
  });

  it("GivenColoradosEmptyDiscussionAndProblemText_WhenShown_ThenLeavesThemOutAndLinksTheSite", async () => {
    const { page, text } = await render(
      avalanche((b) => ({
        ...b,
        zone: { ...b.zone, name: "CAIC zone" },
        discussion: "",
        bottomLine: "",
        author: "",
      })),
    );
    expect(text).not.toContain("CAIC zone");
    expect(text).not.toContain(", by");
    expect(page).not.toContain("<blockquote");
    expect(text).toContain(
      "Colorado Avalanche Information Center&#x27;s full discussion is on its site. Read it there.",
    );
  });

  it("GivenAnExpiredForecast_WhenShown_ThenSaysSoAndShowsNoDangerRating", async () => {
    const { page, text } = await render(avalanche((b) => ({ ...b, expired: true, danger: [] })));
    expect(text).toMatch(
      /No new avalanche forecast since [A-Z][a-z]{2}, Feb \d+, so there is no danger rating to show\./,
    );
    expect(text).not.toMatch(/expired/i);
    expect(page).not.toMatch(DANGER_COLOUR);
    expect(text).not.toMatch(/\d (Considerable|High)|Persistent Slab/);
  });

  it("GivenLinkOnly_WhenShown_ThenTheOverallRatingIsTheZonesSingleRatingWithTheLink", async () => {
    const { page, text } = await render(
      avalanche((b) => ({
        ...b,
        center: {
          id: "UAC",
          name: "Utah Avalanche Center",
          url: "https://utahavalanchecenter.org/",
        },
        zone: { ...b.zone, name: "Salt Lake" },
        linkOnly: true,
        author: "",
        overallDanger: { level: 2, rating: "moderate" },
        danger: [],
        problems: [],
        bottomLine: "",
        discussion: "",
        forecastUrl: "https://utahavalanchecenter.org/forecast/salt-lake",
      })),
    );
    const top = plain(dangerSection(page));
    expect(top).toContain("The zone&#x27;s single rating2 Moderate");
    expect(top).toContain(
      "Utah Avalanche Center publishes the full forecast, with the danger by elevation and the problems, on its own site. Read the full forecast",
    );
    expect(page).toContain('href="https://utahavalanchecenter.org/forecast/salt-lake"');
    expect(page).toMatch(/<rect class="band danger-2"/);
    // Field reports on the center's own site, since Medi knows of no reports page for it.
    expect(text).toContain("For field reports, see Utah Avalanche Center.");
  });

  it("GivenASummary_WhenShown_ThenShowsItsFullTextAndSaysThereAreNoRatings", async () => {
    const { page, text } = await render(
      avalanche((b) => ({
        ...b,
        center: {
          id: "MWAC",
          name: "Mount Washington Avalanche Center",
          url: "https://www.mountwashingtonavalanchecenter.org/",
        },
        kind: "summary",
        danger: [],
        problems: [],
        bottomLine: "<p>Early season.</p>",
        discussion: "<p>Thin cover.</p>",
      })),
    );
    expect(text).toContain(
      "Mount Washington Avalanche Center published a summary and gave no danger ratings.",
    );
    expect(text).toContain("Early season.");
    expect(text).toContain("Thin cover.");
    expect(page).not.toMatch(DANGER_COLOUR);
  });

  it("GivenADayWithNoRatingOnAnyBand_WhenShown_ThenSaysNoRatingWithNoDangerColour", async () => {
    const none = { level: null, rating: "noRating" };
    const { page } = await render(
      avalanche((b) => ({
        ...b,
        danger: [
          { day: "today", lower: none, middle: none, upper: none },
          { day: "tomorrow", lower: none, middle: none, upper: none },
        ],
      })),
    );
    const top = dangerSection(page);
    expect(plain(top)).toContain(
      "Fri Feb 20No ratingThe center gave no danger rating for this day." +
        "Sat Feb 21No ratingThe center gave no danger rating for this day.",
    );
    expect(top).not.toMatch(DANGER_COLOUR);
  });

  it("GivenNoZoneOffSeasonOrAFailure_WhenShown_ThenEachHasItsOwnMessageAndNoDangerColour", async () => {
    const messages = [];
    for (const answer of [
      () => reply({ code: "no_zone" }, 404),
      () => reply({ code: "off_season" }, 404),
      () => reply({ code: "source_failed" }, 502),
      () => Promise.reject(new DOMException("timed out", "TimeoutError")),
    ]) {
      const { page } = await render(answer);
      const top = dangerSection(page);
      expect(top).not.toMatch(DANGER_COLOUR);
      expect(plain(top)).not.toMatch(/Low|No rating/);
      messages.push(plain(top));
      // The forecast's page still shows, not its error frame.
      expect(page).toContain("<h1>Grand Mesa</h1>");
      expect(page).toContain("Weather data by");
      expect(page).not.toContain('class="avalanche-text"');
    }
    expect(messages[0]).toContain("There is no avalanche forecast zone at this point.");
    expect(messages[1]).toContain("is off-season and has no current forecast");
    expect(messages[2]).toContain("The avalanche forecast didn&#x27;t load");
    expect(messages[3]).toBe(messages[2]);
    expect(new Set(messages.slice(0, 3)).size).toBe(3);
  });

  it.each([
    ["warning", "Avalanche warning"],
    ["watch", "Avalanche watch"],
    ["special", "Special avalanche bulletin"],
  ])(
    "GivenAUsZoneUnderA_%s_WhenThePageOpens_ThenItsOwnNameAndTextShowAboveTheRatings",
    async (kind, title) => {
      const notices = [{ kind, content: "<p>Avoid avalanche terrain.</p>" }];
      const { page } = await render(avalanche((b) => ({ ...b, notices })));
      const top = dangerSection(page);
      const words = plain(top);
      expect(words).toContain(`${title}Avoid avalanche terrain.`);
      expect(words.indexOf(title)).toBeLessThan(words.indexOf("4 High, Above treeline"));
      expect(top).toContain(`role="note" aria-label="${title}"`);
      expect(words).not.toContain("Special public avalanche warning");
    },
  );

  it.each([
    ["link-only", { linkOnly: true, danger: [], problems: [] }, "single rating"],
    ["summary", { kind: "summary", danger: [] }, "gave no danger ratings"],
    ["expired", { expired: true, danger: [] }, "No new avalanche forecast since"],
  ])(
    "GivenAWarningWithA_%s_Forecast_WhenThePageOpens_ThenTheWarningShowsFirst",
    async (_name, change, after) => {
      const notices = [{ kind: "warning", content: "<p>Avoid avalanche terrain.</p>" }];
      const { page } = await render(avalanche((b) => ({ ...b, ...change, notices })));
      const words = plain(dangerSection(page));
      expect(words).toContain("Avalanche warningAvoid avalanche terrain.");
      expect(words.indexOf("Avalanche warning")).toBeLessThan(words.indexOf(after));
    },
  );

  it("GivenAWarningWhoseTextDidntLoad_WhenThePageOpens_ThenItSaysSoAndLinksTheCenter", async () => {
    const notices = [{ kind: "warning", content: "" }];
    const { page } = await render(avalanche((b) => ({ ...b, notices })));
    const top = dangerSection(page);
    expect(plain(top)).toContain(
      "Avalanche warningIn effect for this zone, but Medi couldn&#x27;t load its text. Read it on the center&#x27;s site.",
    );
    expect(top).toContain(
      `<a class="standalone-link" href="${sampleAvalancheBody().forecastUrl.replaceAll("&", "&amp;")}"`,
    );
  });

  it("GivenNoNotice_WhenThePageOpens_ThenNoWarningShows", async () => {
    const { page } = await render(avalanche((b) => ({ ...b, notices: [] })));
    expect(dangerSection(page)).not.toContain("avalanche-warning");
  });

  it("GivenASlowAvalancheForecast_WhenThePageFirstRenders_ThenTheWeatherShowsWithALoadingLine", async () => {
    const { page } = await render(() => new Promise<Response>(() => {}), {
      finish: renderToStaticMarkup,
    });
    expect(page).toContain("<h1>Grand Mesa</h1>");
    expect(page).toContain("Loading the avalanche forecast.");
  });

  it("GivenTheWeatherForecastFails_WhenThePageOpens_ThenTheAvalancheForecastStillShowsInUtc", async () => {
    const { page, text } = await render(avalanche(), {
      weather: () => reply({ code: "daily_limit" }, 503),
    });
    expect(text).toContain("Medi has used all of today&#x27;s weather data calls");
    expect(plain(dangerSection(page))).toContain("4 High, Above treeline");
    expect(text).toContain("Issued Thu, Feb 19, 11:30 PM UTC, expires Fri, Feb 20, 11:30 PM UTC.");
    expect(text).toContain("Persistent Slab");
  });

  it("GivenACanadianPoint_WhenThePageOpens_ThenShowsTheAvalancheCanadaForecast", async () => {
    const f = sampleForecast();
    const canada = {
      ...f,
      point: { ...f.point, countryCode: "CA", timeZone: "America/Vancouver" },
    };
    const { page, urls } = await render(() => reply(sampleCanadianAvalancheBody()), {
      weather: () => reply(canada),
    });
    expect(urls.filter((url) => url.includes("/avalanche/forecast"))).toHaveLength(1);
    const top = dangerSection(page);
    const words = plain(top);
    // The warning comes before the ratings.
    expect(words.indexOf("Special public avalanche warning")).toBeLessThan(
      words.indexOf("Sat Dec 26"),
    );
    expect(words.indexOf("Sat Dec 26")).toBeGreaterThan(-1);
    expect(words).toContain("3 - Considerable, Alpine");
    expect(words).toContain("Early Season, Treeline");
    expect(words).toContain("Spring, Below Treeline");
    expect(words).toContain("Issued by Parks Canada, through Avalanche Canada.");
    // Monday is the next day the center rates: the second pyramid.
    expect(words).toContain("Mon Dec 28No Rating, Alpine1 - Low, Treeline1 - Low, Below Treeline");
    expect(words).toContain("Confidence: Moderate.");
    expect(top).toContain('href="https://avalanche.ca/"');
    // Only the rated band has a danger colour.
    expect(top.match(/danger-[1-5]/g)).toEqual(["danger-3", "danger-1", "danger-1"]);
    expect(top).toContain('class="quiet zone-name"');
    expect(page).toContain("Terrain and travel advice");
    expect(page).toContain("Avoid avalanche terrain.");
    expect(page).toContain("<h3>Snowpack Summary</h3>");
    expect(page).toContain("Very likely to likely");
    // The range fills the likely and very likely steps.
    expect(page).toContain(
      '<div class="step-bar" role="img" aria-label="Likelihood: very likely to likely">' +
        '<span class="step-title quiet">Likelihood</span><span class="steps">' +
        '<span class="step"></span><span class="step"></span><span class="step step-on"></span>' +
        '<span class="step step-on"></span><span class="step"></span></span>',
    );
  });

  it("GivenAThirdRatedDay_WhenShown_ThenItIsALineThatGoesWithTheForecast", async () => {
    const body = sampleCanadianAvalancheBody();
    const third = { ...body.danger[1]!, date: "2026-12-29", label: "Tuesday" };
    const { page } = await render(() => reply({ ...body, danger: [...body.danger, third] }));
    const top = dangerSection(page);
    expect(plain(top)).toMatch(/Tue Dec 29: No Rating [^.]*, 1 - Low [^.]*\./);
    // Inside the part a kept page drops when the forecast ends (MEDI-651).
    const [before, dropped] = top.split(`data-valid-until="${body.expiresAt}"`);
    expect(before).not.toContain("Tue Dec 29");
    expect(dropped).toContain("Tue Dec 29");
  });

  it("GivenACanadianPoint_WhenItsForecastFails_ThenTheSectionLinksAvalancheCanada", async () => {
    const f = sampleForecast();
    const { page } = await render(() => reply({ code: "source_failed" }, 502), {
      weather: () => reply({ ...f, point: { ...f.point, countryCode: "CA" } }),
    });
    const top = dangerSection(page);
    expect(top).toContain('href="https://avalanche.ca/"');
    expect(top).not.toContain("avalanche.org");
    expect(page).toContain("<h1>Grand Mesa</h1>");
  });

  it("GivenEveryRatedDayHasPassed_WhenShown_ThenNoOldDayReadsAsToday", async () => {
    const body = {
      ...sampleCanadianAvalancheBody(),
      danger: [],
      message: "<p>See you in spring.</p>",
    };
    const { page } = await render(() => reply(body));
    const words = plain(dangerSection(page));
    expect(words).toContain("No rating for today");
    expect(words).toContain("See you in spring.");
    // Without a message, the words that apply are the highlights, quoted below.
    const quoted = await render(() =>
      reply({ ...body, message: "", bottomLine: "<p>Forecasts resume in March.</p>" }),
    );
    expect(plain(dangerSection(quoted.page))).toContain(
      "The center&#x27;s note for this period is below.",
    );
    expect(quoted.page).toContain("Forecasts resume in March.");
    expect(dangerSection(page)).not.toMatch(DANGER_COLOUR);
  });

  it("GivenThePageHasTheSection_WhenItRenders_ThenItHasTheIdTheEmailLinksTo", async () => {
    const { page } = await render(avalanche());
    expect(page).toContain('<section id="avalanche"');
  });

  it("GivenACaicProblemRatedPossibleSize1To2_WhenShown_ThenFillsTheSecondLikelihoodStepAndSizes1And2", async () => {
    const { page } = await render(avalanche());
    const start = page.indexOf("<h3>Wind Slab</h3>");
    const wind = page.slice(start, page.indexOf("</li>", start));
    const off = '<span class="step"></span>';
    const on = '<span class="step step-on"></span>';
    expect(wind).toContain(
      '<div class="step-bar" role="img" aria-label="Likelihood: possible">' +
        '<span class="step-title quiet">Likelihood</span>' +
        `<span class="steps">${off}${on}${off}${off}${off}</span>` +
        '<span class="step-words">Possible</span></div>',
    );
    expect(wind).toContain(
      '<div class="step-bar" role="img" aria-label="Size: 1 to 2">' +
        '<span class="step-title quiet">Size</span>' +
        `<span class="steps">${on}${on}${off}${off}${off}</span>` +
        '<span class="step-words">1 to 2</span></div>',
    );
    // Bars use the link colour, never a danger colour.
    expect(wind).not.toMatch(DANGER_COLOUR);
  });

  it("GivenTheClockOnTheForecastDay_WhenThePageOpens_ThenTheDaysReadTodayAndTomorrow", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-02-20T15:00:00Z"));
    try {
      const { page } = await render(avalanche());
      const words = plain(dangerSection(page));
      expect(words).toContain("Today, Fri Feb 20");
      expect(words).toContain("Tomorrow, Sat Feb 21");
    } finally {
      vi.useRealTimers();
    }
  });

  it("GivenOneRatedDay_WhenShown_ThenShowsOnePyramid", async () => {
    const { page } = await render(avalanche((b) => ({ ...b, danger: b.danger.slice(0, 1) })));
    const top = dangerSection(page);
    expect(top).toContain('<div class="danger-days one-day">');
    expect(top.match(/class="danger-mountain"/g)).toHaveLength(1);
  });

  it("GivenZonesWithNoProblemData_WhenShown_ThenShowNoBarsAndKeepTheirTextAndLink", async () => {
    const linkOnly = await render(
      avalanche((b) => ({ ...b, linkOnly: true, problems: [], danger: [] })),
    );
    expect(linkOnly.page).not.toContain("step-bar");
    expect(linkOnly.text).toContain("Read the full forecast");
    const summary = await render(
      avalanche((b) => ({
        ...b,
        kind: "summary",
        danger: [],
        problems: [],
        discussion: "<p>Thin cover.</p>",
      })),
    );
    expect(summary.page).not.toContain("step-bar");
    expect(summary.text).toContain("Thin cover.");
    // A problem with no likelihood or size has its rose and name, and no empty bar.
    const bare = await render(
      avalanche((b) => ({
        ...b,
        problems: b.problems.map((p) => ({ ...p, likelihood: null, size: null })),
      })),
    );
    expect(bare.text).toContain("Persistent Slab");
    expect(bare.page).not.toContain("step-bar");
  });

  it("GivenTheBandNames_WhenStyled_ThenTheySitBesideThePyramidNotOverThePage", async () => {
    // The Areas table's coloured edge was an absolute "danger-band", a class the names also had.
    const { page } = await render(avalanche());
    expect(dangerSection(page)).toContain('<span class="danger-band-name quiet">Above treeline');
    expect(dangerSection(page)).not.toContain('class="danger-band ');
  });

  it("GivenTwoDays_WhenTheScreenIs700PxOrNarrower_ThenTheyStack", () => {
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(css).toMatch(
      /\.danger-days \{[^}]*grid-template-columns: repeat\(2, minmax\(0, 1fr\)\);/,
    );
    const phone = css.slice(css.indexOf("@media (max-width: 700px)"));
    expect(phone).toMatch(/\.danger-days \{\s*grid-template-columns: minmax\(0, 1fr\);/);
    // The bars use the link colour, which has a light and a dark value.
    expect(css).toMatch(/\.step-on \{[^}]*background: var\(--link\);/);
    expect(css).not.toMatch(/\.step[^{]*\{[^}]*--danger/);
  });

  it("GivenA360PxScreen_WhenTheCentersTextIsWide_ThenOnlyATableScrollsSideways", () => {
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(css).toMatch(/\.center-table \{[^}]*min-width: 0;[^}]*overflow-x: auto;/);
    expect(css).toMatch(
      /\.center-text \{[^}]*grid-template-columns: minmax\(0, 1fr\);[^}]*overflow-wrap: anywhere;/,
    );
    expect(css).toMatch(/\.problem \{[^}]*grid-template-columns: minmax\(0, 1fr\);/);
    expect(css).toMatch(/\.problem-list \{\s*grid-template-columns: minmax\(0, 1fr\);/);
    // With nothing from either forecaster, their block takes no room.
    expect(css).toMatch(/\.forecasters:empty \{\s*display: none;/);
  });
});

describe("ForecastPage asks for the avalanche forecast together with the weather (MEDI-945)", () => {
  const FORECAST = "/weather/forecast";
  const AVALANCHE = "/avalanche/forecast";
  const ACTIVITY = "/avalanche/activity";
  const refused = () => reply({ code: "unauthenticated" }, 401);

  const unhandled: unknown[] = [];
  const onUnhandled = (reason: unknown) => void unhandled.push(reason);
  beforeEach(() => {
    vi.stubEnv("MEDI_API_URL", "http://api:8080");
    vi.spyOn(console, "error").mockImplementation(() => {});
    unhandled.length = 0;
    process.on("unhandledRejection", onUnhandled);
  });
  afterEach(() => {
    process.off("unhandledRejection", onUnhandled);
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  /** Opens a view. The weather answers once `letWeatherCome` is called, the rest at once. */
  function open(view: string, weather: () => Promise<Response>, rest: () => Promise<Response>) {
    let letWeatherCome = () => {};
    const held = new Promise<void>((resolve) => (letWeatherCome = resolve));
    const asked: string[] = [];
    vi.stubGlobal("fetch", (url: string) => {
      const path = new URL(url).pathname;
      asked.push(path);
      if (path === FORECAST) return held.then(weather);
      return path.startsWith("/avalanche/") ? rest() : reply({ code: "source_failed" }, 502);
    });
    const page = ForecastPage({ searchParams: Promise.resolve({ ...input, view }) });
    return { page, asked, letWeatherCome };
  }

  it.each([
    ["overview", false],
    ["charts", false],
    ["avalanche", true],
  ])(
    "GivenTheWeatherIsSlow_When_%s_Opens_ThenItsAvalancheCallsHaveStartedToo_AndEachOnlyOnce",
    async (view, showsReports) => {
      const { page, asked, letWeatherCome } = open(
        view,
        () => reply(sampleForecast()),
        avalanche(),
      );
      await vi.waitFor(() => expect(asked).toContain(FORECAST));
      // The weather hasn't answered, and the page waits for nothing else.
      await vi.waitFor(() => expect(asked).toContain(AVALANCHE));
      if (showsReports) await vi.waitFor(() => expect(asked).toContain(ACTIVITY));
      letWeatherCome();
      const text = plain(await streamed(await page));
      if (view !== "charts") expect(text).toContain("Colorado Avalanche Information Center");
      expect(asked.filter((path) => path === AVALANCHE)).toHaveLength(1);
      expect(asked.filter((path) => path === ACTIVITY)).toHaveLength(showsReports ? 1 : 0);
    },
  );

  it.each<[string, () => Promise<Response>]>([
    ["AForecast", avalanche()],
    ["AFailure", () => reply({ code: "source_failed" }, 502)],
    ["ARefusedSession", refused],
    ["NoAnswerYet", () => new Promise<Response>(() => {})],
  ])(
    "GivenAPointMediDoesntCover_WhenTheAvalancheCallsGive_%s_ThenThePageShowsOnlyThatItIsntCovered",
    async (_, rest) => {
      for (const view of ["overview", "avalanche"]) {
        const notCovered = () => reply({ code: "not_covered" }, 404);
        const { page, letWeatherCome } = open(view, notCovered, rest);
        letWeatherCome();
        const html = await streamed(await page);
        expect(plain(html)).toContain("It covers the US and Canada only.");
        expect(html).not.toMatch(/id="(avalanche|avalanche-text|recent-avalanches)"/);
        // Not in the sub nav, the page or Sources, and no word of an avalanche part that failed.
        expect(plain(html)).not.toMatch(/avalanche|Reload|didn&#x27;t load/i);
      }
      await new Promise((resolve) => setTimeout(resolve, 0));
      expect(unhandled).toEqual([]);
    },
  );

  it("GivenTheSessionEnded_WhenTheOtherCallsAnswerFirst_ThenThePageGoesToSignInWithNoUnhandledError", async () => {
    const { page, asked, letWeatherCome } = open("avalanche", refused, refused);
    const left = page.catch((error: unknown) => error);
    await vi.waitFor(() => expect(asked).toEqual(expect.arrayContaining([AVALANCHE, ACTIVITY])));
    // Node reports an unhandled rejection once the microtasks are done: give it that turn.
    await new Promise((resolve) => setTimeout(resolve, 0));
    letWeatherCome();
    const error = (await left) as { digest?: string };
    expect(error.digest).toContain("NEXT_REDIRECT");
    expect(error.digest).toContain("/sign-in?next=");
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(unhandled).toEqual([]);
  });
});

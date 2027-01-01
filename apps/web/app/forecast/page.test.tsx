import { readdirSync, readFileSync } from "node:fs";
import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { prerender } from "react-dom/static";
import { describe, expect, it, vi } from "vitest";
import { DangerBlock } from "./avalanche";
import { ModelCard, SnowField, StakeCard } from "./charts";
import { Discussion, leadSection } from "./discussion";
import { discussionSections, type ApiForecast, type ForecastState } from "./forecast";
import { ForecastScreen } from "./forecast-screen";
import { retryProbabilitiesAction } from "./actions";
import {
  loadActivity,
  loadAvalanche,
  loadDiscussion,
  loadProbabilities,
  loadTownForecast,
} from "./load";
import { probabilityPanel, type ProbabilityResult } from "./probabilities";
import ForecastPage, { generateMetadata } from "./page";
import {
  SAMPLE,
  sampleForecast,
  sampleTownForecastBody,
  withoutModels,
  withRunEnding,
} from "./sample";
import { readingsAt } from "./stake";
import type { AreaView } from "./page-sections";
import { dated } from "./freshness";
import { formatTime } from "./time-text";
import { buildForecastView } from "./view";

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
  useSearchParams: () => address.query,
}));
const address = vi.hoisted(() => ({ query: null as URLSearchParams | null }));

const forecast = sampleForecast();
/** Within the hour after the sample's fetch time, so the page doesn't call the data old. */
const NOW = new Date("2026-02-20T00:30:00Z");
const input = { latitude: "39.11539", longitude: "-107.65840" };

const screen = (state: ForecastState, now = NOW, shown: AreaView = "overview") =>
  renderToStaticMarkup(<ForecastScreen state={state} now={now} shown={shown} />);
const ready = (f: ApiForecast = forecast, now = NOW, shown: AreaView = "overview") =>
  screen({ status: "ready", input, forecast: f }, now, shown);
const plain = (html: string) => html.split(/<[^>]*>/).join("");
/** A snow by model cell's snow, without the water under it. */
const snowPart = (cell: string) => cell.split('<span class="water-cell">')[0]!;
/** What a sighted reader sees: the text without the words only screen readers get. */
const visible = (html: string) =>
  html
    .replace(/<span class="visually-hidden">[^<]*<\/span>/g, "")
    .split(/<[^>]*>/)
    .join("");

const html = ready();
const text = plain(html);
const chartsHtml = ready(forecast, NOW, "charts");
const chartsText = plain(chartsHtml);

describe("ForecastPage", () => {
  const render = async (respond: () => Promise<Response>) => {
    vi.stubEnv("MEDI_API_URL", "http://api:8080");
    vi.stubGlobal("fetch", vi.fn(respond));
    vi.spyOn(console, "error").mockImplementation(() => {});
    try {
      const searchParams = Promise.resolve(input);
      const page = renderToStaticMarkup(await ForecastPage({ searchParams }));
      const { title } = await generateMetadata({ searchParams });
      return { page: plain(page), title };
    } finally {
      vi.unstubAllEnvs();
      vi.unstubAllGlobals();
      vi.restoreAllMocks();
    }
  };

  it.each([
    ["times out", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
    ["answers 502", () => Promise.resolve(new Response("{}", { status: 502 }))],
  ])("GivenTheApi %s_WhenThePageRenders_ThenItSaysSoWithTheTimeItTried", async (_name, api) => {
    const { page, title } = await render(api);
    expect(page).toContain("didn&#x27;t load");
    // The message keeps the Refresh button, and the line doesn't claim new data (MEDI-647).
    expect(page).toMatch(/^Forecast\s*Tried [\d:]+ [AP]M UTCRefresh/);
    expect(page).not.toContain("Weather forecast from");
    expect(title).toBe("Forecast | Medi");
  });

  it("GivenTheApiAnswers_WhenThePageRenders_ThenItsHeaderSaysWhenTheForecastIsFrom", async () => {
    const { page, title } = await render(() =>
      Promise.resolve(new Response(JSON.stringify(sampleForecast()))),
    );
    expect(page).toContain("Grand Mesa");
    // The forecast's own time, not when this page was loaded (MEDI-756).
    expect(page).toContain("Colorado · Weather forecast from Thu, Feb 19, 5:00 PM MST");
    expect(page).not.toMatch(/Updated|Forecast as of/);
    expect(title).toBe("Grand Mesa | Medi");
  });
});

describe("ForecastPage with the live discussion", () => {
  const discussion = (text = SAMPLE.discussion.productText) => ({
    officeId: "GJT",
    officeName: "Grand Junction",
    productName: "Area Forecast Discussion",
    issuedAt: "2026-02-19T20:25:00Z",
    text,
    url: "https://forecast.weather.gov/product.php?site=GJT&issuedby=GJT&product=AFD",
  });
  const reply = (body: unknown, status = 200) =>
    Promise.resolve(new Response(JSON.stringify(body), { status }));
  const usForecast = () => reply(sampleForecast());

  /** Waits for every streamed part, as the browser gets it once the stream ends. */
  const streamed = async (node: ReactNode) => {
    const { prelude } = await prerender(node);
    return new Response(prelude).text();
  };

  const render = async (
    forecast: () => Promise<Response>,
    nws: () => Promise<Response>,
    finish: (node: ReactNode) => Promise<string> | string = streamed,
  ) => {
    vi.stubEnv("MEDI_API_URL", "http://api:8080");
    const fetch = vi.fn((url: string) =>
      url.includes("/weather/discussion") ? nws() : forecast(),
    );
    vi.stubGlobal("fetch", fetch);
    vi.spyOn(console, "error").mockImplementation(() => {});
    try {
      const page = await finish(
        await ForecastPage({ searchParams: Promise.resolve({ ...input, view: "discussion" }) }),
      );
      return { page, urls: fetch.mock.calls.map(([url]) => url) };
    } finally {
      vi.unstubAllEnvs();
      vi.unstubAllGlobals();
      vi.restoreAllMocks();
    }
  };
  const headings = (page: string) =>
    [...page.matchAll(/<h2 id="[^"]+">([^<]+)<\/h2>/g)].map((m) => m[1]);

  it("GivenAUsPoint_WhenThePageOpens_ThenShowsTheWholeDiscussionWithItsOfficeTimeAndLink", async () => {
    const { page, urls } = await render(usForecast, () => reply(discussion()));
    expect(urls).toContain(
      "http://api:8080/weather/discussion?latitude=39.11539&longitude=-107.6584",
    );
    // The view's only section (MEDI-757).
    expect(headings(page)).toEqual(["What the weather office says", "Sources"]);
    const text = plain(page);
    expect(page).toContain(
      '<h2 id="discussion-heading">What the weather office says</h2><p class="row-heading">NWS Grand Junction</p>',
    );
    expect(text).toContain("National Weather Service. Issued Thu, Feb 19, 1:25 PM MST.");
    expect(page).toContain(
      'href="https://forecast.weather.gov/product.php?site=GJT&amp;issuedby=GJT&amp;product=AFD"',
    );
    expect(text).toContain("Weaker flow has set up across the region");
    expect(text).toContain("aforementioned locations (aside from some localized heavier");
  });

  it.each([
    ["another office", { officeId: "BOU", officeName: "Denver/Boulder" }, "NWS Denver/Boulder"],
    ["an office with no known name", { officeId: "BOU", officeName: "" }, "NWS BOU"],
    ["an API that sends no name", { officeId: "BOU", officeName: undefined }, "NWS BOU"],
  ])("Given %s_WhenThePageOpens_ThenTheHeaderNamesIt (MEDI-882)", async (_name, office, shown) => {
    const { page } = await render(usForecast, () => reply({ ...discussion(), ...office }));
    expect(page).toContain(`says</h2><p class="row-heading">${shown}</p></hgroup>`);
  });

  it("GivenATableInTheDiscussion_WhenShown_ThenItSitsInAKeyboardScrollableBoxWithItsColumns", async () => {
    const pendleton = [
      "000",
      "AFDPDT",
      "",
      ".Preliminary Point Temps/PoPs...",
      "PDT  47  32  50  35 /  10   0  60  30 ",
      "YKM  32  24  37  25 /  10   0 100  20 ",
      "",
      "&&",
    ].join("\n");
    const { page } = await render(usForecast, () => reply(discussion(pendleton)));
    expect(page).toContain(
      '<pre class="discussion-table" tabindex="0" role="region" aria-label="Preliminary Point Temps, PoPs table">' +
        "PDT  47  32  50  35 /  10   0  60  30\nYKM  32  24  37  25 /  10   0 100  20</pre>",
    );
  });

  it.each([
    ["answers 502", () => reply({ code: "source_failed" }, 502)],
    ["times out", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
  ])("GivenNws %s_WhenThePageOpens_ThenOnlyTheDiscussionSectionSaysSo", async (_name, nws) => {
    const { page } = await render(usForecast, nws);
    expect(plain(page)).toContain(
      "What the weather office saysThe NWS forecast discussion didn&#x27;t loadMedi couldn&#x27;t get it",
    );
    expect(page).toContain("<h1>Grand Mesa</h1>");
    expect(page).toContain(
      'href="https://forecast.weather.gov/MapClick.php?lat=39.11539&amp;lon=-107.6584"',
    );
  });

  it("GivenACanadianPoint_WhenNwsDoesntCoverIt_ThenThereIsNoNwsDiscussionSection", async () => {
    const f = sampleForecast();
    const canada = { ...f, point: { ...f.point, countryCode: "ca" } };
    for (const nws of [
      () => reply({ code: "not_covered" }, 404),
      () => reply({ code: "source_failed" }, 502),
    ]) {
      // The mock answers the town forecast route with the forecast body too, which isn't a town
      // forecast, so that section says it failed. MEDI-120's own tests cover it.
      const { page } = await render(() => reply(canada), nws);
      expect(page).toContain("<h1>Grand Mesa</h1>");
      expect(page).not.toMatch(/What the weather office says|National Weather Service/);
      expect(page).toContain("Town forecast");
    }
  });

  it("GivenTheForecastFails_WhenTheDiscussionComesBack_ThenTheDiscussionStillShows", async () => {
    const { page } = await render(
      () => reply({}, 502),
      () => reply(discussion()),
    );
    expect(plain(page)).toContain("The weather forecast didn&#x27;t load");
    expect(page).toContain('<section id="discussion"');
    // With no forecast, the point's zone is unknown, so the time says UTC.
    expect(plain(page)).toContain("Issued Thu, Feb 19, 8:25 PM UTC.");
  });

  it("GivenTheForecastFails_WhenThePageOpens_ThenItNeverAsksForTheCostlyProbabilities", async () => {
    const { urls } = await render(
      () => reply({ code: "daily_limit" }, 503),
      () => reply(discussion()),
    );
    expect(urls.filter((url) => url.includes("/weather/probabilities"))).toEqual([]);
  });

  it("GivenASlowDiscussion_WhenThePageFirstRenders_ThenTheForecastShowsWithALoadingLine", async () => {
    const { page } = await render(
      usForecast,
      () => new Promise<Response>(() => {}),
      renderToStaticMarkup,
    );
    expect(page).toContain("<h1>Grand Mesa</h1>");
    expect(page).toContain(">Discussion</span>");
    expect(page).toContain("Loading the forecast discussion from the National Weather Service.");
  });

  it("GivenTheStyles_WhenATextUsesTheFixedWidthFont_ThenItIsADiscussionTableAndNothingIsDownloaded", () => {
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(css).toMatch(/\.discussion-table \{[^}]*font-family: ui-monospace,[^}]*monospace;/);
    expect(css.match(/monospace;/g)).toHaveLength(1);
    expect(css).not.toContain("@font-face");
  });

  it("GivenANarrowScreen_WhenATableIsWide_ThenOnlyItsOwnBoxScrollsSideways", () => {
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(css).toMatch(
      /\.discussion-table \{[^}]*min-width: 0;[^}]*overflow-x: auto;[^}]*white-space: pre;/,
    );
    expect(css).toMatch(/\.full-text \{[^}]*grid-template-columns: minmax\(0, 1fr\);/);
    expect(css).toMatch(/\.discussion-lines \{\s*white-space: pre-wrap;/);
    expect(css).toMatch(
      /\.forecast \.discussion-part \{\s*grid-template-columns: minmax\(0, 1fr\);/,
    );
  });
});

describe("ForecastPage for a Canadian point", () => {
  const f = sampleForecast();
  const canada = {
    ...f,
    point: { ...f.point, country: "Canada", countryCode: "CA", timeZone: "America/Vancouver" },
  };
  const usPoint = sampleForecast();
  const reply = (body: unknown, status = 200) =>
    Promise.resolve(new Response(JSON.stringify(body), { status }));
  const town = () => reply(sampleTownForecastBody());
  const SAMPLE_DISCUSSION = {
    officeId: "GJT",
    officeName: "Grand Junction",
    productName: "Area Forecast Discussion",
    issuedAt: "2026-02-19T20:25:00Z",
    text: SAMPLE.discussion.productText,
    url: "https://forecast.weather.gov/product.php?site=GJT&issuedby=GJT&product=AFD",
  };

  /** Waits for every streamed part, as the browser gets it once the stream ends. */
  const streamed = async (node: ReactNode) => {
    const { prelude } = await prerender(node);
    return new Response(prelude).text();
  };

  const render = async (
    eccc: () => Promise<Response>,
    forecast: unknown = canada,
    finish: (node: ReactNode) => Promise<string> | string = streamed,
    status = 200,
    nws = () => reply({ code: "not_covered" }, 404),
    view = "discussion",
  ) => {
    vi.stubEnv("MEDI_API_URL", "http://api:8080");
    const fetch = vi.fn((url: string) => {
      if (url.includes("/weather/town-forecast")) return eccc();
      if (url.includes("/weather/discussion")) return nws();
      return reply(forecast, status);
    });
    vi.stubGlobal("fetch", fetch);
    vi.spyOn(console, "error").mockImplementation(() => {});
    try {
      const page = await finish(
        await ForecastPage({ searchParams: Promise.resolve({ ...input, view }) }),
      );
      return { page, text: plain(page), urls: fetch.mock.calls.map(([url]) => url) };
    } finally {
      vi.unstubAllEnvs();
      vi.unstubAllGlobals();
      vi.restoreAllMocks();
    }
  };
  /** Overview, which has a line for each alert, Avalanche, which has their text, then Discussion,
   * which has the town forecast (MEDI-706, MEDI-707). */
  const renderBoth = async (
    eccc: () => Promise<Response>,
    forecast: unknown = canada,
    finish: (node: ReactNode) => Promise<string> | string = streamed,
    status = 200,
    nws = () => reply({ code: "not_covered" }, 404),
  ) => {
    const views = [
      await render(eccc, forecast, finish, status, nws, "overview"),
      await render(eccc, forecast, finish, status, nws, "avalanche"),
      await render(eccc, forecast, finish, status, nws, "discussion"),
    ];
    return {
      page: views.map((v) => v.page).join("\n"),
      text: views.map((v) => v.text).join("\n"),
      urls: views.flatMap((v) => v.urls),
    };
  };
  const headings = (page: string) =>
    [...page.matchAll(/<h2 id="[^"]+">([^<]+)<\/h2>/g)].map((m) => m[1]);
  const withBody = (change: (b: ReturnType<typeof sampleTownForecastBody>) => unknown) => () => {
    const b = sampleTownForecastBody();
    return reply(change(b));
  };

  it("GivenACanadianPoint_WhenThePageOpens_ThenShowsTheNearestTownsFullForecastWithItsNameDistanceTimeAndLink", async () => {
    const { page, text, urls } = await render(town);
    expect(urls).toContain(
      "http://api:8080/weather/town-forecast?latitude=39.11539&longitude=-107.6584",
    );
    expect(text).toContain("Revelstoke, 32 miles from the point");
    expect(text).toContain(
      "A valley forecast for the town, not the forecast for the point. Word for word from Environment Canada, in its metric units. Issued Thu, Feb 19, 2:00 PM PST.",
    );
    expect(page).toContain(
      'href="https://weather.gc.ca/en/location/index.html?coords=51.000,-118.200"',
    );
    expect(text).toContain("TonightThursday night");
    expect(text).toContain("Snow. Amount 10 to 15 cm. Low minus 6.");
    expect(text).toContain("Snow at times heavy. High minus 2.");
    expect(page).toContain('href="https://www.avalanche.ca/weather/forecast"');
    // It takes the discussion's place and id, so the navigation's Discussion item opens it, and
    // is never called a discussion.
    expect(page).toContain('<section id="discussion" class="discussion town-forecast"');
    expect(page).not.toMatch(/What the weather office says|National Weather Service/);
    // It takes the weather office's place: the Discussion view's only section (MEDI-757).
    expect(new Set(headings(page))).toEqual(new Set(["Town forecast", "Sources"]));
  });

  it("GivenAnAlertCoversThePoint_WhenThePageOpens_ThenAvalancheOpensWithItsNameFullTextAndExpiry", async () => {
    const { page, text } = await render(town, canada, streamed, 200, undefined, "avalanche");
    expect(headings(page)[0]).toBe("Weather alerts");
    expect(text).toContain("Warning snowfall warning");
    expect(text).toContain(
      "For Glacier National Park - Rogers Pass. Expires Fri, Feb 20, 1:30 PM PST. Issued Thu, Feb 19, 1:30 PM PST.",
    );
    // Every word, line breaks kept, and markup shown as text, never read as HTML.
    expect(page).toContain(
      '<p class="quoted-text">Heavy snowfall is expected.\n\nTotal snowfall: 30 to 40 cm.\n\n&lt;b&gt;Not HTML&lt;/b&gt;</p>',
    );
    expect(page).not.toContain("<b>Not HTML</b>");
    // Never a danger colour, in the markup or in the alerts' own CSS.
    const alerts = page.slice(page.lastIndexOf('<section id="alerts"'));
    const section = alerts.slice(0, alerts.indexOf("</section>"));
    expect(section).toContain('<li class="alert">');
    expect(section).not.toMatch(/danger/);
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    const rules = [...css.matchAll(/^[^\n{}]*\.alert(?:s|-list)?\b[^{}]*\{[^}]*\}/gm)].map(
      (m) => m[0],
    );
    expect(rules.length).toBeGreaterThanOrEqual(3);
    expect(rules.join()).not.toMatch(/danger/);
  });

  it("GivenNoAlerts_WhenThePageOpens_ThenShowsNothingAboutAlerts", async () => {
    const { text } = await renderBoth(
      withBody((b) => ({ ...b, alerts: { status: "ok", items: [] } })),
    );
    expect(text).not.toMatch(/couldn.t check|Warning/);
    expect(text).toContain("Revelstoke, 32 miles from the point");
  });

  it("GivenTheAlertLookupFails_WhenThePageOpens_ThenSaysAlertsCouldntBeCheckedAndLinksToWeatherGcCa", async () => {
    const { page, text } = await renderBoth(
      withBody((b) => ({ ...b, alerts: { status: "failed", error: "alerts are unknown" } })),
    );
    expect(text).toContain(
      "Medi couldn&#x27;t check Environment Canada for weather alerts at this point, so there may be alerts it can&#x27;t show. Check weather.gc.ca before you go.",
    );
    expect(page).toContain('href="https://weather.gc.ca"');
    expect(text).toContain("Revelstoke, 32 miles from the point");
  });

  it("GivenTheTownForecastFailed_WhenThePageOpens_ThenSaysSoAndStillShowsTheForecastAndAlerts", async () => {
    const { page, text } = await renderBoth(
      withBody((b) => ({ ...b, townForecast: { status: "failed", error: "x" } })),
    );
    expect(text).toContain("The Environment Canada town forecast didn&#x27;t load");
    expect(page).toContain("<h1>Grand Mesa</h1>");
    expect(headings(page)).toContain("Next storm");
    expect(text).toContain("Warning snowfall warning");
  });

  it("GivenNoTownIsNear_WhenDiscussionIsAskedFor_ThenOverviewOpensWithNoDiscussionTabOrLink (MEDI-757)", async () => {
    const { page, text } = await renderBoth(
      withBody((b) => ({ ...b, townForecast: { status: "none" } })),
    );
    expect(page).not.toContain('<section id="discussion"');
    expect(page).not.toMatch(/>Discussion<|view=discussion#|What the weather office says/);
    expect(page.split('<section id="snow"')).toHaveLength(3);
    expect(text).toContain("Warning snowfall warning");
  });

  it.each([
    ["answers 502", () => reply({ code: "source_failed" }, 502)],
    ["times out", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
  ])("GivenTheRoute%s_WhenThePageOpens_ThenBothPartsSaySoAndTheForecastShows", async (_n, eccc) => {
    const { page, text } = await renderBoth(eccc);
    expect(page).toContain("<h1>Grand Mesa</h1>");
    expect(text).toContain("The Environment Canada town forecast didn&#x27;t load");
    expect(text).toContain("Medi couldn&#x27;t check Environment Canada for weather alerts");
    expect(text).not.toContain("Data Source: Environment and Climate Change Canada");
  });

  it.each(["overview", "avalanche", "charts"])(
    "GivenASlowTownForecast_WhenTheView_%s_FirstRenders_ThenTheForecastShowsAndTheTabsPlaceIsHeld",
    async (view) => {
      const { page } = await render(
        () => new Promise<Response>(() => {}),
        canada,
        (node) => renderToStaticMarkup(node),
        200,
        undefined,
        view,
      );
      expect(page).toContain("<h1>Grand Mesa</h1>");
      expect(page).toContain('aria-hidden="true" data-name="Discussion"');
      expect(page).not.toContain(">Discussion<");
      expect(page.includes("Checking Environment Canada for weather alerts.")).toBe(
        view !== "charts",
      );
    },
  );

  it("GivenACanadianPoint_WhenThePageOpens_ThenNeverAsksNws", async () => {
    const { urls } = await renderBoth(town);
    expect(urls.filter((url) => url.includes("/weather/discussion"))).toEqual([]);
  });

  it("GivenTheForecastFails_WhenAnAlertCoversThePoint_ThenTheAlertAndCreditStillShow", async () => {
    const { page, text } = await renderBoth(town, { code: "daily_limit" }, undefined, 503);
    expect(page).not.toContain("Hour by hour");
    expect(text).toContain("Medi has used all of today&#x27;s weather data calls");
    expect(text).toContain("Warning snowfall warning");
    // With no forecast the point's zone is unknown, so times are in UTC.
    expect(text).toContain("Expires Fri, Feb 20, 9:30 PM UTC.");
    expect(text).toContain("Revelstoke, 32 miles from the point");
    expect(text).toContain("Data Source: Environment and Climate Change Canada");
  });

  it.each([
    ["answers", () => reply(SAMPLE_DISCUSSION)],
    ["fails", () => reply({ code: "source_failed" }, 502)],
    ["times out", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
  ])(
    "GivenAUsPointWhoseForecastFails_WhenNws%s_ThenTheRouteIsNeverCalledAndNothingSaysCanada",
    async (_name, nws) => {
      const { text, urls } = await renderBoth(town, { code: "daily_limit" }, undefined, 503, nws);
      expect(urls.filter((url) => url.includes("/weather/town-forecast"))).toEqual([]);
      expect(text).toContain("Medi has used all of today&#x27;s weather data calls");
      expect(text).not.toMatch(/Town forecast|Weather alerts|Environment Canada/);
    },
  );

  it("GivenAUsPoint_WhenThePageOpens_ThenNeverCallsTheRouteOrShowsTheSection", async () => {
    const { page, urls } = await renderBoth(town, usPoint);
    expect(urls.filter((url) => url.includes("/weather/town-forecast"))).toEqual([]);
    expect(page).not.toMatch(/Town forecast|Weather alerts|Environment Canada/);
  });

  it("GivenEnvironmentCanadaText_WhenShown_ThenSourcesHasTheCreditLineAndLicenceLink", async () => {
    const { page, text } = await render(town);
    expect(text).toContain(
      "Data Source: Environment and Climate Change Canada (open data licence, eccc-msc.github.io): the town forecast and weather alerts, quoted unchanged.",
    );
    expect(page).toContain('href="https://eccc-msc.github.io/open-data/licence/readme_en"');
    expect(text).not.toMatch(/official|endorse/i);
  });

  it("GivenA360PxScreen_WhenQuotedTextHasALongWord_ThenItWrapsSoThePageNeverScrollsSideways", () => {
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(css).toMatch(/\.quoted-text \{\s*white-space: pre-wrap;\s*overflow-wrap: anywhere;/);
    // The town periods use the discussion's layout, which goes to one column on phones.
    expect(css).toMatch(
      /\.forecast \.discussion-part \{\s*grid-template-columns: minmax\(0, 1fr\);/,
    );
  });
});

describe("ForecastPage", () => {
  it("GivenALiveForecast_WhenRendered_ThenTheNextStormShowsItsHeadlineThenItsDetails", () => {
    const { storm } = buildForecastView(forecast, NOW);
    const section = html.split('<section id="snow" class="next-storm"')[1]!.split("</section>")[0]!;
    const lines = [...section.matchAll(/<p class="([^"]+)">(.*?)<\/p>/g)].map((m) => [
      m[1],
      visible(m[2]!).replaceAll("&#x27;", "'"),
    ]);
    expect(lines[0]).toEqual(["summary", storm.headline]);
    if (storm.detail) expect(lines).toContainEqual(["storm-detail", storm.detail]);
    if (storm.more) expect(lines).toContainEqual(["note quiet", storm.more]);
    expect(storm.headline).not.toContain("brings the most snow");
  });

  it("GivenALiveForecast_WhenRendered_ThenShowsTheFieldTableAndSourcesInDesignOrder", () => {
    const headings = [...html.matchAll(/<h2 id="[^"]+">([^<]+)<\/h2>/g)].map((m) => m[1]);
    expect(headings).toEqual(["Next storm", "14 days, day by day", "Sources"]);
    expect([...chartsHtml.matchAll(/<h2 id="[^"]+">([^<]+)<\/h2>/g)].map((m) => m[1])).toEqual([
      "Hour by hour",
      "Snow by model",
      "Sources",
    ]);
    expect(html).toContain("<h1>Grand Mesa</h1>");
    expect(text).toContain("Grand Mesa, Mesa County, Colorado, United States");
    expect(text).toContain("models disagree on how much");
  });

  it("GivenEveryPart_WhenAViewShows_ThenItsPartsRunFromDecisionToDetail", () => {
    const part = (name: string) => <section className={`part-${name}`} />;
    const inOrder = (page: string, marks: string[]) => {
      const at = marks.map((mark) => page.indexOf(mark));
      expect(at.every((x) => x >= 0)).toBe(true);
      expect([...at].sort((x, y) => x - y)).toEqual(at);
    };
    const show = (shown: AreaView, parts: Partial<Parameters<typeof ForecastScreen>[0]>) =>
      renderToStaticMarkup(
        <ForecastScreen
          state={{ status: "ready", input, forecast }}
          now={NOW}
          shown={shown}
          sources={<li className="part-source" />}
          {...parts}
        />,
      );
    const overview = show("overview", {
      alerts: part("alerts"),
      avalanche: part("danger"),
      aiSummary: part("ai"),
      snowpackLine: part("links"),
    });
    inOrder(overview, [
      "<h1>",
      'aria-label="Area sections"',
      "part-alerts",
      "part-danger",
      'id="next-storm-heading"',
      'class="summary"',
      "part-ai",
      ">Hour by hour, by elevation and by model<",
      'class="day-strip"',
      "part-links",
      'id="sources-heading"',
      "part-source",
    ]);
    // The danger and the next storm share one row above 1000 px.
    expect(overview).toContain(
      '<div class="forecast-wrap forecast-top"><section class="part-danger"></section><section id="snow" class="next-storm"',
    );
    inOrder(show("charts", { discussion: part("office") }), [
      'class="snow-field"',
      'class="by-model"',
      "part-office",
      'id="sources-heading"',
    ]);
    const avalanche = show("avalanche", {
      avalanche: part("danger"),
      avalancheText: part("center"),
    });
    inOrder(avalanche, ["part-danger", "part-center", 'id="sources-heading"']);
    expect(avalanche).toContain(
      '<div class="forecast-wrap forecasters"><section class="part-center"></section></div>',
    );
    const snowpack = show("snowpack", { nearby: part("nearby"), seasonSnowpack: part("season") });
    expect(snowpack).toContain(
      '<div class="forecast-wrap forecast-lower"><section class="part-season"></section><section class="part-nearby"></section></div>',
    );
  });

  it("GivenTheForecastFailed_WhenTheOtherPartsShow_ThenTheyKeepTheSameOrderAroundTheMessage", () => {
    const part = (name: string) => <section className={`part-${name}`} />;
    const page = renderToStaticMarkup(
      <ForecastScreen
        state={{ status: "failed", input, failure: "daily_limit" }}
        now={NOW}
        alerts={part("alerts")}
        avalanche={part("danger")}
        avalancheText={part("center")}
        discussion={part("office")}
        sources={<li className="part-source" />}
      />,
    );
    const marks = [
      "<h1>Forecast</h1>",
      "part-alerts",
      "part-danger",
      "today&#x27;s weather data calls",
      "part-center",
      "part-office",
      "part-source",
    ].map((mark) => page.indexOf(mark));
    expect(marks.every((at) => at >= 0)).toBe(true);
    expect([...marks].sort((a, b) => a - b)).toEqual(marks);
    // With no forecaster to show, there is no empty block.
    const bare = renderToStaticMarkup(
      <ForecastScreen state={{ status: "failed", input, failure: "unavailable" }} now={NOW} />,
    );
    expect(bare).not.toContain("forecasters");
  });

  it("GivenAForecast_WhenHeaded_ThenTheNameShowsOnceOverOneQuietLine", () => {
    expect(html).toContain("<h1>Grand Mesa</h1>");
    const head = /<header class="forecast-head">[^]*?<\/header>/.exec(html)![0];
    expect(plain(/<p class="quiet head-facts">[^]*?<\/p>/.exec(head)![0])).toMatch(
      /^10,536 ft · Mesa County, Colorado · Weather forecast from Thu, Feb 19, 5:00 PM MST$/,
    );
    // The long address isn't in the header of a place that isn't saved; the footer has it.
    expect(plain(head)).not.toContain("United States");
    expect(html.match(/Grand Mesa(?!,)/g)).toHaveLength(1);
  });

  it("GivenA40CharacterName_WhenShownAt360Px_ThenItsPhoneSizeFitsTwoLines", () => {
    const long = "Red Mountain Pass East Ridge Upper Bowls";
    expect(long).toHaveLength(40);
    const page = renderToStaticMarkup(
      <ForecastScreen state={{ status: "ready", input, forecast }} now={NOW} givenName={long} />,
    );
    expect(page).toContain(`<h1>${long}</h1>`);
    // 328 px of content at 360 px; 28 px Sofia Sans at weight 800 fits about 24 characters a line.
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    const phone = css.slice(css.indexOf("/* Phones, 700 px and narrower"));
    expect(phone).toMatch(/\.forecast h1 \{\s*font-size: var\(--text-h2\);/);
    expect(css).toMatch(/--text-h2: 1\.75rem;/);
    expect(css).toMatch(/\.forecast h1 \{[^}]*overflow-wrap: anywhere;/);
  });

  it("GivenTheScreenWithoutTheDiscussionSlot_WhenRendered_ThenHasNoSampleDangerRatingOrPlaceholder", () => {
    // The sample discussion is gone: the discussion comes only through the page's slot.
    // The sub nav names the Avalanche and Discussion views; nothing else does.
    expect(text.replace(/AvalancheDiscussion/, "")).not.toMatch(
      /sample|placeholder|Avalanche|treeline|Considerable|discussion/i,
    );
    expect(html).not.toMatch(/danger-/);
    expect(html).not.toContain("forecast.weather.gov");
    expect(html).not.toContain("avalanche.state.co.us");
  });

  it("GivenALiveForecast_WhenRendered_ThenTheTableHasWaterAndAnAverageRowAndTheSnowMathOpensInPlace", () => {
    // The page itself, not only stake.ts and snow-math.ts: dropping view.snowMath or the water
    // cells from the screen fails here (MEDI-327).
    expect(chartsHtml).toMatch(/<details[^>]*>\s*<summary>How snow is worked out<\/summary>/);
    expect(chartsText).toContain("Snow is water times a snow ratio");
    expect(chartsText).toMatch(/Over the next (day|\d+ days), the (ratio came from|forecast didn)/);
    const table = chartsHtml.slice(chartsHtml.indexOf(">Snow by model</h2>"));
    expect(table).toMatch(/<th[^>]*>Average<\/th>/);
    expect(table).toMatch(/\d\.\d\d/);
  });

  it("GivenWaterOnThePage_WhenRendered_ThenItIsNamedAsPartOfTheSnowAndNeverASecondTotal", () => {
    expect(chartsText).not.toMatch(/precip(itation)? total|water total|total (water|precip)/i);
    expect(chartsHtml).not.toMatch(/<(h\d|dt)[^>]*>[^<]*(water|precip)[^<]*</i);
    // The table's note names its water, in view; why it is smaller than the snow is a press away.
    const caption = plain(
      chartsHtml.slice(chartsHtml.indexOf("<caption"), chartsHtml.indexOf("</caption>")),
    );
    expect(caption).toContain("Water (rain and melted snow).");
    const explained = chartsHtml.slice(chartsHtml.indexOf('id="by-model"'));
    expect(explained).toMatch(
      /<details class="how-to-read"><summary>How to read this<\/summary><div class="how-to-read-body"><p>Water is smaller than snow because an inch of water makes about 10 to 20 inches of snow\. A dash means the model has no full day of data\.<\/p>/,
    );
    // Under the raw snow total, at body size, with its own name.
    expect(chartsText).toMatch(/Water \(rain and melted snow\): \d+\.\d\d″/);
  });

  it("GivenTheFirstRender_WhenNoScriptHasRun_ThenTheStakeShowsFriday11PmReadings", () => {
    expect(chartsHtml).toMatch(
      /<input[^>]*type="range"[^>]*aria-valuetext="Friday, February 20, 11 PM"/,
    );
    expect(chartsText).toContain("Fri Feb 20, 11 PM");
    expect(chartsHtml).toMatch(/<input[^>]*value="47"/);
    expect(chartsHtml).toMatch(/<label class="row-heading" for="[^"]+">Snow stake hour<\/label>/);
    for (const reading of ["NBM 8.5", "ECMWF 4.6", "GEM 3.5", "GFS 3.1"]) {
      expect(chartsText).toContain(reading);
    }
    expect(visible(chartsHtml)).toContain("Models say 3.0–8.5″, average 4.5″");
    expect(chartsText).toContain("3.0 to 8.5 inches");
    for (const reading of ["NBM 32°F", "ECMWF 35°F", "GEM 33°F", "GFS 29°F"]) {
      expect(chartsText).toContain(reading);
    }
    expect(chartsText).toContain("5 mph");
    expect(chartsText).toContain("5 mph, gusts 7–21");
    expect(chartsText).toContain("From the northwest.");
  });

  it("GivenFiveModels_WhenRendered_ThenTheKeyAndShadingNameThemAll", () => {
    expect(chartsText).toContain("Shading: lowest to highest of NBM, ECMWF, GEM, GFS and AIFS.");
    expect(chartsText).toContain("Open-Meteo: NBM, ECMWF, GEM, GFS and AIFS hourly");
    expect(chartsText).not.toMatch(/GraphCast|NAM/);
  });

  it("GivenGemCameBack_WhenTheSourcesAreRead_ThenTheySayItsFirstHoursComeFromHrdps", () => {
    const hrdps =
      "Where Canada&#x27;s 2.5 km HRDPS model covers the point, GEM&#x27;s first 40 hours or so come from it.";
    expect(chartsText).toContain(`AIFS hourly forecasts. ${hrdps}`);
    expect(plain(ready(withoutModels(forecast, "GemSeamless")))).not.toContain("HRDPS");
  });

  it("GivenTheSources_WhenRead_ThenTheySayHowSnowDepthIsWorkedOut", () => {
    expect(chartsText).toContain(
      "Snow: Medi works out each model&#x27;s snow depth from its water, using NBM&#x27;s snow ratio in cold storms or one from the temperature, because Open-Meteo assumes 7 inches of snow to 1 of water.",
    );
    expect(plain(ready(withoutModels(forecast, "NcepNbmConus")))).toContain(
      "using a snow ratio from the temperature, because Open-Meteo assumes 7 inches of snow to 1 of water.",
    );
  });

  it("GivenNoNbmFields_WhenRendered_ThenThereIsNoNbmLineOrKeyEntry", () => {
    // White Pass, BC: NBM doesn't cover the point, so the API sends the other four models only.
    const whitePass = withoutModels(forecast, "NcepNbmConus");
    const out = ready(whitePass);
    expect(plain(out)).not.toContain("NBM");
    expect(out).not.toContain("model-nbm");
    expect(plain(out)).toContain("Open-Meteo: ECMWF, GEM, GFS and AIFS hourly forecasts.");
  });

  it("GivenOnlySomeModelsCameBack_WhenRendered_ThenNamesOnlyThose", () => {
    const keep = new Set(["NcepNbmConus", "GfsSeamless", "EcmwfAifs025Single"]);
    const fewer: ApiForecast = {
      ...forecast,
      models: forecast.models.filter((m) => keep.has(m.id)),
      hourly: {
        ...forecast.hourly,
        models: forecast.hourly.models.filter((m) => keep.has(m.model)),
      },
      daily: { ...forecast.daily, models: forecast.daily.models.filter((m) => keep.has(m.model)) },
    };
    const out = plain(ready(fewer, NOW, "charts"));
    expect(out).toContain("Shading: lowest to highest of NBM, GFS and AIFS.");
    expect(out).toContain("Open-Meteo: NBM, GFS and AIFS hourly forecasts.");
    expect(out).not.toMatch(/ECMWF|GEM|HRDPS|seven/);
    const chartsHtml = ready(fewer, NOW, "charts");
    const start = chartsHtml.indexOf('aria-label="Models"');
    const key = chartsHtml.slice(start, chartsHtml.indexOf('<div class="field-row', start));
    expect(key).toContain("model-nbm");
    expect(key).toContain("model-gfs");
    expect(key).toContain("model-aifs");
    expect(key).not.toMatch(/model-(ecmwf|gem|other)/);
  });

  it("GivenTheSnowByModelTable_WhenRendered_ThenFridayMatchesTheDomainRoundedOnce", () => {
    const rows: Record<string, string[]> = Object.fromEntries(
      [...chartsHtml.matchAll(/<tr><th scope="row">([^<]+)<\/th>(.*?)<\/tr>/g)].map((m) => [
        m[1]!,
        [...m[2]!.matchAll(/<td>(.*?)<\/td>/g)].map((c) => visible(snowPart(c[1]!))),
      ]),
    );
    const friday = Object.fromEntries(Object.entries(rows).map(([k, v]) => [k, v[1]]));
    expect(friday).toEqual({
      NBM: "7.9″",
      ECMWF: "4.2″",
      GEM: "3.3″",
      GFS: "3.1″",
      AIFS: "2.3″",
    });
    // A run that ends early Sunday: the API marks Sunday partial, so a dash, never the partial sum.
    const ended = ready(withRunEnding(forecast, "EcmwfAifs025Single", 77), NOW, "charts");
    const aifs = ended.match(/<tr><th scope="row">AIFS<\/th>(.*?)<\/tr>/)![1]!;
    expect(
      [...aifs.matchAll(/<td>(.*?)<\/td>/g)].map((c) => plain(snowPart(c[1]!))).slice(3),
    ).toEqual(["—no data", "—no data"]);
  });

  it("GivenAModelDayMarkedPartial_WhenRendered_ThenItsTotalIsADash", () => {
    const partial: ApiForecast = {
      ...forecast,
      daily: {
        ...forecast.daily,
        models: forecast.daily.models.map((m) =>
          m.model === "NcepNbmConus" ? { ...m, partial: m.partial.map((_, i) => i === 1) } : m,
        ),
      },
    };
    const nbm = ready(partial, NOW, "charts").match(
      /<tr><th scope="row">NBM<\/th>(.*?)<\/tr>/,
    )![1]!;
    const cells = [...nbm.matchAll(/<td>(.*?)<\/td>/g)].map((c) => plain(snowPart(c[1]!)));
    expect(cells[1]).toBe("—no data");
    expect(cells[0]).not.toBe("—no data");
  });

  it("GivenAPointOutsideMountainTime_WhenRendered_ThenTimesAreInItsOwnZone", () => {
    const whistler: ApiForecast = {
      ...forecast,
      point: { ...forecast.point, name: "Whistler", timeZone: "America/Vancouver" },
      fetchedAt: "2026-02-19T16:00:00Z",
    };
    const out = plain(ready(whistler, new Date("2026-02-19T20:00:00Z")));
    expect(out).toContain(
      "Weather forecast from Thu, Feb 19, 8:00 AM PST" +
        "This forecast is more than 3 hours old. Medi couldn&#x27;t get a newer one from Open-Meteo.",
    );
    expect(out).toContain("Times are in America/Vancouver.");
    expect(out).not.toMatch(/MST|America\/Denver/);
  });

  it("GivenAUsgsElevation_WhenRendered_ThenShowsItPlainWithNoNote", () => {
    expect(chartsText).toContain("at 10,536 ft.");
    expect(chartsText).not.toContain("about 10,536 ft");
    expect(chartsText).not.toContain("90 m");
  });

  it("GivenAFallbackElevation_WhenRendered_ThenShowsItAsApproximateAndNamesItsSource", () => {
    const fallback = plain(
      ready({ ...forecast, point: { ...forecast.point, elevationSource: "open-meteo" } }),
    );
    expect(fallback).toContain("at about 10,536 ft.");
    expect(fallback).toContain(
      "The elevation is from Open-Meteo&#x27;s 90 m elevation model, because USGS didn&#x27;t answer. On steep ground it can be hundreds of feet off.",
    );
  });

  it("GivenFreshData_WhenRendered_ThenSaysNothingAboutItsAge", () => {
    expect(chartsText).not.toContain("hours ago");
  });

  it("GivenForecastData_WhenRendered_ThenCreditsOpenMeteoWithTheLicence", () => {
    expect(chartsText).toContain("Weather data by Open-Meteo.com, CC BY 4.0.");
    expect(chartsHtml).toContain(
      '<a href="https://open-meteo.com/" rel="noreferrer">Open-Meteo.com</a>',
    );
    expect(chartsHtml).toContain(
      '<a href="https://creativecommons.org/licenses/by/4.0/" rel="noreferrer">CC BY 4.0</a>',
    );
  });

  it("GivenThePage_WhenRendered_ThenLoadsNothingFromAnotherSite", () => {
    // Only plain links may point elsewhere: no scripts, styles, images or frames.
    expect(chartsHtml).not.toMatch(/<(script|link|img|iframe|source|video|audio)\b/);
    expect(chartsHtml).not.toMatch(/\bsrc="/);
    expect(chartsHtml).not.toMatch(/url\(https?:/);
  });

  it("GivenAModelMissingAfterItsRun_WhenRendered_ThenNothingShowsItAsZero", () => {
    expect(
      plain(ready(withRunEnding(forecast, "EcmwfAifs025Single", 77), NOW, "charts")),
    ).not.toMatch(/AIFS 0/);
    expect(chartsText).not.toMatch(/NaN|Infinity|undefined|null/);
  });

  it("GivenThePhoneServerRender_WhenRendered_ThenChartsFitTheColumnAndSetNoFontSizes", () => {
    const widths = [...chartsHtml.matchAll(/<svg width="(\d+)"/g)].map((m) => Number(m[1]));
    expect(Math.max(...widths)).toBeLessThanOrEqual(328);
    expect(chartsHtml).not.toMatch(/font-size/);
  });

  it("GivenAWeekInTheTable_WhenOnAPhone_ThenOnlyFiveDaysShowSoNothingScrollsSideways", () => {
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    const phone = css.slice(css.lastIndexOf("@media (max-width: 700px) {"));
    expect(phone).toMatch(/\.snow-table \.day-late \{\s*display: none;/);
  });

  it("GivenTheDrawings_WhenRendered_ThenScreenReadersSkipThem", () => {
    const svgs = [...chartsHtml.matchAll(/<svg[^>]*>/g)].map((m) => m[0]);
    expect(svgs.length).toBeGreaterThanOrEqual(5);
    // The weather row is the one drawing screen readers read: each cell names its condition
    // (MEDI-427).
    const read = svgs.filter((svg) => !svg.includes('aria-hidden="true"'));
    expect(read).toEqual([expect.stringContaining('role="group" aria-label="Weather"')]);
  });
});

describe("other states", () => {
  const failed = (failure: "not_covered" | "daily_limit" | "unavailable") =>
    plain(screen({ status: "failed", input, failure }));

  it("GivenEachFailure_WhenRendered_ThenShowsADifferentMessageAndNoCoordinateForm", () => {
    const notCovered = failed("not_covered");
    const limit = failed("daily_limit");
    const down = failed("unavailable");
    expect(notCovered).toContain(
      "Medi&#x27;s weather forecast doesn&#x27;t cover this point. It covers the US and Canada only.",
    );
    expect(limit).toContain(
      "Medi has used all of today&#x27;s weather data calls. Try again tomorrow",
    );
    expect(down).toContain(
      "Medi couldn&#x27;t reach the forecast service. Try again in a few minutes",
    );
    expect(new Set([notCovered, limit, down]).size).toBe(3);
    for (const out of [notCovered, limit, down]) {
      expect(out).not.toMatch(/Show forecast|Latitude|Longitude/);
      expect(out).not.toMatch(/Grand Mesa|sample/i);
    }
  });

  it("GivenNoPoint_WhenRendered_ThenPointsToTheHeaderSearchWithNoCoordinateForm", () => {
    const out = screen({ status: "form", input: { latitude: "", longitude: "" }, errors: {} });
    expect(out).not.toContain("<form");
    expect(out).not.toContain("<input");
    expect(plain(out)).toContain("Find a place");
    expect(plain(out)).toContain(
      "Search for a peak, pass, town or ski area at the top of the page, or press Use my location.",
    );
    expect(plain(out)).not.toMatch(/Grand Mesa|sample|Snow by model|latitude and longitude to/i);
  });

  it("GivenABadPointInTheLink_WhenRendered_ThenSaysSoAndPointsToTheHeaderSearch", () => {
    const out = screen({
      status: "form",
      input: { latitude: "91", longitude: "-107" },
      errors: { latitude: "Enter a latitude from -90 to 90, for example 39.115." },
    });
    expect(out).not.toContain("<input");
    expect(plain(out)).toContain("This link has no valid point");
    expect(plain(out)).toContain("at the top of the page");
    expect(plain(out)).not.toContain("Enter a latitude");
  });

  it("GivenNoModelHasData_WhenRendered_ThenShowsTheEmptyState", () => {
    const empty: ApiForecast = {
      ...forecast,
      models: [],
      hourly: { times: [], models: [] },
      daily: { dates: [], models: [] },
    };
    const out = plain(ready(empty));
    expect(out).toContain("No forecast data");
    expect(out).toContain("No weather model has data for this point right now.");
  });

  it("GivenNoPointInTheAddress_WhenThePageRenders_ThenPointsToTheSearchWithoutAForm", async () => {
    const page = await ForecastPage({ searchParams: Promise.resolve({ latitude: ["", "x"] }) });
    const out = renderToStaticMarkup(page);
    expect(out).toContain("<h1>Forecast</h1>");
    expect(out).toContain("Find a place");
    expect(out).not.toContain("<form");
  });
});

describe("snow field", () => {
  const view = buildForecastView(forecast, NOW);

  it("GivenTheSnowChart_WhenDrawn_ThenLayersGoRangeSolidMiddleModelsNbmLastThenStake", () => {
    const out = renderToStaticMarkup(
      <SnowField
        startClosed={[]}
        hourly={view.hourly}
        days={view.fieldDays}
        start={47}
        startDays={7}
      />,
    );
    // From the snow chart itself: the readings beside it draw small line samples too.
    const chart = out.indexOf('<div class="plot', out.indexOf(">Snow total<"));
    const snow = out.slice(chart, out.indexOf(">Temperature<"));
    const order = [
      'class="range"',
      'class="floor"',
      'class="middle"',
      'class="line model-aifs"',
      'class="line model-gfs"',
      'class="line model-gem"',
      'class="line model-ecmwf"',
      'class="line model-nbm"',
      'class="pole"',
      'class="dot model-nbm"',
    ].map((mark) => snow.indexOf(mark));
    expect(order.every((at) => at >= 0)).toBe(true);
    expect([...order].sort((a, b) => a - b)).toEqual(order);
    expect(snow).toContain("Every model has this");
  });

  it("GivenTheStakeCard_WhenDrawn_ThenNamesEachModelAlphabeticallyAndSkipsScreenReaders", () => {
    const models = readingsAt(view.hourly, 47).temperature.models;
    const draw = (hour: number) =>
      renderToStaticMarkup(
        <StakeCard
          frame={{ width: 1000, x: (h) => h * 10, hour }}
          room={{ left: 0, right: 62 }}
          label="Friday 11 PM"
        >
          <ModelCard models={models} unit="°F" />
        </StakeCard>,
      );
    const out = draw(47);
    expect(out.split(/<[^>]*>/).join("")).toBe(
      "Friday 11 PMAIFS30°FECMWF35°FGEM33°FGFS29°FNBM32°F",
    );
    expect(out).toMatch(/^<div class="stake-card" aria-hidden="true"/);
    expect(out).toContain("left:484px");
    expect(draw(95)).toContain("right:64px");
  });

  it("GivenAModelWithNoValue_WhenTheCardIsDrawn_ThenItKeepsItsRowWithADashAndNoData", () => {
    const models = readingsAt(view.hourly, 47).temperature.models.map((m) =>
      m.name === "ECMWF" ? { ...m, value: null, text: null } : m,
    );
    const rows = renderToStaticMarkup(<ModelCard models={models} unit="°F" />).split("<li>");
    expect(rows.slice(1).map((r) => /class="model-name">([^<]+)</.exec(r)![1])).toEqual([
      "AIFS",
      "ECMWF",
      "GEM",
      "GFS",
      "NBM",
    ]);
    expect(rows[2]).toContain(
      '<strong><span aria-hidden="true">—</span><span class="visually-hidden">no data</span></strong>',
    );
  });

  it("GivenEachWidth_WhenDrawn_ThenEveryChartHasOneCardAndPhonesHaveNone", () => {
    const cards = (hour: number, startAsPhone: boolean, width = 936) =>
      renderToStaticMarkup(
        <SnowField
          startClosed={[]}
          hourly={view.hourly}
          days={view.fieldDays}
          start={hour}
          startAsPhone={startAsPhone}
          startWidth={width}
          elevation={view.elevation}
        />,
      )
        .split('<div class="stake-card"')
        .slice(1)
        .map((part) =>
          part
            .slice(part.indexOf(">") + 1, part.indexOf("</div>"))
            .split(/<[^>]*>/)
            .filter(Boolean),
        );
    expect(cards(35, true)).toEqual([]);
    // Just above phone width, a chart has no room for the card beside its labels (MEDI-622).
    expect(cards(35, false, 437)).toEqual([]);
    const [snow, snowfall, temperature, freezing, wind, sky, depth, ...rest] = cards(35, false);
    expect(rest).toEqual([]);
    expect(snowfall![1]).toMatch(/^\d+\.\d(–\d+\.\d)?″$/);
    expect(freezing).toEqual(["Fri Feb 20, 11 AM", "GFS", expect.stringMatching(/ ft$/)]);
    expect(sky).toEqual([
      "Fri Feb 20, 11 AM",
      "Mostly cloudy",
      "Chance of precipitation 80%, humidity 95%, visibility 0.4 mi",
    ]);
    expect(depth).toEqual(["Fri Feb 20, 11 AM", "ECMWF", "25″", "GEM", "9″", "GFS", "21″"]);
    expect(snow).toEqual([
      "Fri Feb 20, 11 AM",
      "AIFS",
      "2.2″",
      "ECMWF",
      "3.2″",
      "GEM",
      "1.7″",
      "GFS",
      "2.2″",
      "NBM",
      "5.8″",
    ]);
    // Each model's temperature, then feels-like (MEDI-303).
    expect(temperature).toHaveLength(12);
    expect(temperature!.at(-1)).toMatch(/^feels like -?\d+°$/);
    // The middle wind, then each model with gusts; AIFS sends none, so it is left out.
    expect(wind!.slice(0, 2)).toEqual(["Fri Feb 20, 11 AM", "Wind 5 mph"]);
    expect(wind).not.toContain("AIFS");
    expect(wind).toContain("GFS");
  });

  it("GivenAClockInsideTheForecast_WhenDrawn_ThenEveryChartMarksEachMidnightAndTheCurrentHour", () => {
    const hour = 30;
    const field = (startNow?: number) =>
      renderToStaticMarkup(
        <SnowField
          startClosed={[]}
          hourly={view.hourly}
          days={view.fieldDays}
          start={47}
          startAsPhone={false}
          startNow={startNow}
          elevation={view.elevation}
        />,
      );
    const out = field(Date.parse(view.hourly.times[hour]!) + 10 * 60 * 1000);
    const charts = out
      .split("<svg")
      .slice(1)
      .filter((svg) => svg.includes('class="grid'));
    // Every chart, the new ones of MEDI-303, the weather row (MEDI-427) and the Light strip (MEDI-661)
    // too.
    expect(charts).toHaveLength(9);
    // Before measuring, a chart is the 328 px phone width: hour 30 of 120 is at 82 px.
    for (const chart of charts) {
      expect(chart.match(/class="grid midnight"/g)).toHaveLength(4);
      expect(chart).toMatch(/<line class="now-line" x1="82" x2="82"/);
    }
    // The server doesn't know the reader's clock, so its render has no current-hour line.
    expect(field()).not.toContain("now-line");
  });

  it("GivenTheSample_WhenDrawn_ThenTheStickyStakeRowHasADatedBandOneCellPerDay", () => {
    const out = renderToStaticMarkup(
      <SnowField
        startClosed={[]}
        hourly={view.hourly}
        days={view.fieldDays}
        start={47}
        startAsPhone={false}
      />,
    );
    const row = out.slice(out.indexOf('class="field-row row-slider'), out.indexOf(">Snow total<"));
    expect(row).toContain('class="stake-slider"');
    expect(plain(row)).toContain("Fri Feb 20, 11 PM");
    const cells = [...row.matchAll(/<li style="flex-basis:([\d.]+)%">(.*?)<\/li>/g)].map((m) => [
      m[1],
      plain(m[2]!).replace(/\s+/g, " "),
    ]);
    expect(cells).toEqual([
      ["20", "Thu Feb 19"],
      ["20", "Fri Feb 20"],
      ["20", "Sat Feb 21"],
      ["20", "Sun Feb 22"],
      ["20", "Mon Feb 23"],
    ]);
    // Every hourly chart sits in the same block as the stake row, so the row sticks while they
    // scroll past and lets go after the last one.
    const hours = out.slice(out.indexOf('class="field-hours"'));
    expect(hours).toContain(">Wind gusts<");
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(css).toMatch(/\.field-sticky \{\s*position: sticky;\s*top: env\(safe-area-inset-top\);/);
    expect(out.slice(out.indexOf('class="field-sticky"'))).toMatch(
      /^class="field-sticky"><div class="field-row row-slider/,
    );
    expect(css).toMatch(/\.day-band li \{[^}]*min-width: 0;[^}]*overflow: hidden;/);
  });

  it("GivenTheStickyStakeRow_WhenTheStakeMoves_ThenItsDateAndTimeStayOnOneLineOfFixedHeight", () => {
    const out = renderToStaticMarkup(
      <SnowField
        startClosed={[]}
        hourly={view.hourly}
        days={view.fieldDays}
        start={47}
        startAsPhone={false}
      />,
    );
    const sticky = out.slice(out.indexOf('class="field-sticky"'), out.indexOf('class="model-key"'));
    // The weekday has its own span so a narrow reading column can drop it and keep the date.
    expect(sticky).toContain(
      '<p class="large-reading stake-time"><span class="stake-weekday">Fri </span>Feb 20, 11 PM</p>',
    );
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    const rule = (selector: string) => {
      const start = css.indexOf(`\n${selector} {`);
      expect(start).toBeGreaterThan(-1);
      return css.slice(start, css.indexOf("}", start));
    };
    // One line at the stake reading size on every screen: the text never wraps, so the pinned
    // block keeps its height as the stake moves. Stronger than ".forecast .large-reading", which
    // phones size up later in the file.
    const label = rule(".forecast .field-sticky .large-reading");
    for (const line of [
      "font-size: var(--text-reading);",
      "white-space: nowrap;",
      "overflow: hidden;",
      "text-overflow: ellipsis;",
      "font-variant-numeric: tabular-nums;",
    ]) {
      expect(label).toContain(line);
    }
    // The 176 px reading column of 701 to 1000 px screens drops the weekday, never the date.
    expect(css).toMatch(
      /@media \(min-width: 701px\) and \(max-width: 1000px\) \{\s*\.field-sticky \.stake-weekday \{\s*display: none;/,
    );
    expect(rule(".day-band li")).toContain("font-variant-numeric: tabular-nums;");
  });

  it("GivenNoModelHasAnyValue_WhenDrawn_ThenShowsDashesAndNoBrokenShapes", () => {
    const { hourly } = view;
    const blank = <T,>(values: T[]) => values.map(() => null);
    const out = renderToStaticMarkup(
      <SnowField
        startClosed={[]}
        days={view.fieldDays}
        start={0}
        hourly={{
          times: hourly.times,
          models: hourly.models.map((m) => ({
            ...m,
            snowTotal: blank(m.snowTotal),
            hours: m.hours.map((h) => ({
              ...h,
              temperature: null,
              snowDepth: null,
              snowfall: null,
              gust: null,
              freezingLevel: null,
            })),
          })),
          snowTotal: blank(hourly.snowTotal),
          temperature: blank(hourly.temperature),
          snowDepth: blank(hourly.snowDepth),
          snowWater: blank(hourly.snowWater),
          rainWater: blank(hourly.rainWater),
          wind: blank(hourly.wind),
          gust: blank(hourly.gust),
          direction: blank(hourly.direction),
          water: blank(hourly.water),
          snowRatio: blank(hourly.snowRatio),
          snowRatioSource: blank(hourly.snowRatioSource),
          feelsLike: blank(hourly.feelsLike),
          cloudLow: blank(hourly.cloudLow),
          cloudMid: blank(hourly.cloudMid),
          cloudHigh: blank(hourly.cloudHigh),
          precipChance: blank(hourly.precipChance),
          humidity: blank(hourly.humidity),
          visibility: blank(hourly.visibility),
          weatherCode: blank(hourly.weatherCode),
        }}
      />,
    );
    expect(out).not.toMatch(/NaN|Infinity/);
    expect(out).toContain("Gusts not given");
    expect(out).toContain("No model sends the freezing level for this point.");
    expect(out).toContain("Direction not given");
    expect(out.match(/no data/g)!.length).toBeGreaterThanOrEqual(8);
    expect(out).not.toContain('class="dot');
    // No model has snow depth, so the row is left out.
    expect(out).not.toContain("Snow depth");
  });

  it("GivenModelsWithSnowDepth_WhenDrawn_ThenTheRowComesLastWithALinePerModelAndNoPole", () => {
    const out = renderToStaticMarkup(
      <SnowField
        startClosed={[]}
        hourly={view.hourly}
        days={view.fieldDays}
        start={35}
        startAsPhone
      />,
    );
    const at = out.indexOf(">Snow depth<");
    // After the sky since MEDI-303.
    expect(out.indexOf(">Sky<")).toBeLessThan(at);
    const depth = out.slice(at, out.indexOf('<div class="field-row', at));
    expect(depth).toContain('class="range"');
    for (const key of ["ecmwf", "gem", "gfs"]) {
      expect(depth).toContain(`class="line model-${key}"`);
      expect(depth).toContain(`class="dot model-${key}"`);
    }
    // NBM and AIFS send no depth: no line, and no row of dashes in the readings.
    expect(depth).not.toContain("model-nbm");
    expect(depth).not.toContain("NBM");
    expect(depth).not.toContain('class="pole"');
    const text = visible(depth);
    expect(text).toContain("ECMWF 25″");
    expect(text).toContain("GEM 9″");
    expect(text).toContain("GFS 21″");
    expect(plain(depth)).toContain("ECMWF 25″25 inches");
    expect(text).toContain("estimate for its grid square, not a measurement");
    expect(out).not.toMatch(/NaN|Infinity/);
  });

  it("GivenAModelWithoutDepthAtAnHour_WhenDrawn_ThenItsLineBreaksAndItsReadingIsADash", () => {
    const { hourly } = view;
    const gap = (h: (typeof hourly.models)[number]["hours"][number], i: number) =>
      i >= 30 && i <= 40 ? { ...h, snowDepth: null } : h;
    const out = renderToStaticMarkup(
      <SnowField
        startClosed={[]}
        days={view.fieldDays}
        start={35}
        startAsPhone
        hourly={{
          ...hourly,
          models: hourly.models.map((m) =>
            m.key === "gem" ? { ...m, hours: m.hours.map(gap) } : m,
          ),
        }}
      />,
    );
    const at = out.indexOf(">Snow depth<");
    const depth = out.slice(at, out.indexOf('<div class="field-row', at));
    const gem = /class="line model-gem" d="([^"]*)"/.exec(depth)![1]!;
    // The pen lifts over the missing hours: two runs, not one line through 0.
    expect(gem.match(/M/g)).toHaveLength(2);
    expect(depth).not.toContain('class="dot model-gem"');
    expect(depth.split(/<[^>]*>/).join("")).toContain("GEM —no data");
  });
});

describe("forecast parts", () => {
  it("GivenNoRating_WhenRendered_ThenShowsTheWordsWithoutADangerColour", () => {
    const out = renderToStaticMarkup(
      <DangerBlock
        rows={[
          {
            band: "upper",
            bandName: "Above treeline",
            level: null,
            state: "noRating",
            label: "No rating",
          },
        ]}
      />,
    );
    expect(out).toContain("danger-none");
    expect(out).toContain("No rating");
    expect(out).not.toMatch(/danger-[1-5]/);
  });

  it("GivenAnIsoTimeAndAZone_WhenFormatted_ThenReadsInThatZone", () => {
    expect(formatTime("2026-02-19T23:30:00+00:00", "America/Denver")).toBe(
      "Thu, Feb 19, 4:30 PM MST",
    );
    expect(formatTime("2026-02-19T23:30:00+00:00", "America/Toronto")).toBe(
      "Thu, Feb 19, 6:30 PM EST",
    );
    expect(formatTime("2026-02-19T23:30:00+00:00", "Not/AZone")).toBe("Thu, Feb 19, 11:30 PM UTC");
  });

  it("GivenTheSampleDiscussion_WhenRendered_ThenShowsEverySectionWordForWord", () => {
    const out = renderToStaticMarkup(
      <Discussion
        discussion={{
          office: "NWS Grand Junction",
          issued: dated("weatherOffice", "2026-02-19T20:25:00Z", "America/Denver"),
          url: "https://forecast.weather.gov/product.php?site=GJT&issuedby=GJT&product=AFD",
          sections: discussionSections(SAMPLE.discussion.productText),
        }}
      />,
    );
    expect(out).toContain('<h2 id="discussion-heading">What the weather office says</h2>');
    expect(plain(out)).toContain("Weaker flow has set up across the region");
    expect(out).toContain("Original discussion");
    // The key messages come first; every other section shows under the button (MEDI-290, MEDI-757).
    const [shown = "", full = ""] = out.split('<details class="read-more" open="">');
    expect(shown).toContain("<h3>Key messages</h3>");
    expect(full).toMatch(/^<summary>Read the full discussion<\/summary>/);
    expect(full).not.toContain("<h3>Key messages</h3>");
    expect(plain(full)).toContain("Weaker flow has set up across the region");
  });

  it("GivenADiscussionsSections_WhenOneIsPicked_ThenItIsTheKeyMessagesElseTheFirst", () => {
    const part = (title: string) => ({ title, period: null, issued: null, blocks: [] });
    expect(leadSection([part("Synopsis"), part("KEY MESSAGES"), part("Short term")])).toBe(1);
    expect(leadSection([part("Synopsis"), part("Short term")])).toBe(0);
    expect(leadSection([])).toBe(0);
    // One section only: its text shows and there is no button, since nothing is left to open.
    const one = renderToStaticMarkup(
      <Discussion
        discussion={{
          office: "NWS Grand Junction",
          issued: dated("weatherOffice", "2026-02-19T20:25:00Z", "America/Denver"),
          url: "https://example.org/",
          sections: [
            {
              title: "Synopsis",
              period: null,
              issued: null,
              blocks: [{ kind: "paragraph", text: "A lone section about a ridge." }],
            },
          ],
        }}
      />,
    );
    expect(one).toContain("A lone section about a ridge.");
    expect(one).toContain("<h3>Synopsis</h3>");
    expect(one).not.toContain("<details");
  });
});

describe("fonts", () => {
  it("GivenTheAppFonts_WhenListed_ThenOnlySofiaSansShipsAndNoBarlow", () => {
    const fonts = readdirSync(new URL("../fonts", import.meta.url));
    expect(fonts.sort()).toEqual([
      "OFL.txt",
      "sofia-sans-latin-wght-normal.woff2",
      "sofia-sans-semi-condensed-latin-wght-normal.woff2",
    ]);
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(css).not.toMatch(/barlow/i);
    expect(css).not.toMatch(/url\(https?:|@import/);
  });
});

describe("ForecastPage and sign-in (ADR-0062)", () => {
  const back = "/sign-in?next=%2Fforecast%3Flatitude%3D39.11539%26longitude%3D-107.65840";
  /** Where a Next.js redirect() error sends the browser. */
  const redirectTarget = (error: unknown) =>
    String((error as { digest?: unknown }).digest ?? "").split(";")[2];
  const reply = (body: unknown, status = 200) =>
    Promise.resolve(new Response(JSON.stringify(body), { status }));

  const withApi = async <T,>(
    respond: (url: string) => Promise<Response>,
    run: () => Promise<T>,
    token: string | null = "token-1",
  ) => {
    vi.stubEnv("MEDI_API_URL", "http://api:8080");
    const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>((url) =>
      respond(url),
    );
    vi.stubGlobal("fetch", fetch);
    vi.spyOn(console, "error").mockImplementation(() => {});
    session.token = token;
    try {
      return { result: await run().catch((error: unknown) => error), fetch };
    } finally {
      session.token = "token-1";
      vi.unstubAllEnvs();
      vi.unstubAllGlobals();
      vi.restoreAllMocks();
    }
  };

  it("GivenASignedOutVisitor_WhenTheForecastOpens_ThenGoesToSignInWithThePointAndCallsNoApi", async () => {
    const { result, fetch } = await withApi(
      () => reply(sampleForecast()),
      () => ForecastPage({ searchParams: Promise.resolve(input) }),
      null,
    );
    expect(redirectTarget(result)).toBe(back);
    expect(fetch).not.toHaveBeenCalled();
  });

  it("GivenTheSessionExpired_WhenTheApiAnswers401_ThenGoesToSignInInsteadOfSayingItDidntLoad", async () => {
    const { result } = await withApi(
      () => reply({ code: "unauthenticated" }, 401),
      () => ForecastPage({ searchParams: Promise.resolve(input) }),
    );
    expect(redirectTarget(result)).toBe(back);
  });

  it("GivenTheEmailLeftTheInviteList_WhenTheApiAnswers403_ThenSignInSaysItIsNotInvited", async () => {
    const { result } = await withApi(
      () => reply({ code: "not_invited" }, 403),
      () => ForecastPage({ searchParams: Promise.resolve(input) }),
    );
    expect(redirectTarget(result)).toBe(back.replace("?", "?status=not-invited&"));
  });

  it("GivenTheSessionEndsAfterTheForecast_WhenTheProbabilitiesAnswer401_ThenTheyAskForANewSignIn", async () => {
    const { result } = await withApi(
      () => reply({ code: "unauthenticated" }, 401),
      () => loadProbabilities(input.latitude, input.longitude, null),
    );
    expect(result).toEqual({ ok: false, failure: "signed_out" });
    expect(probabilityPanel(result as ProbabilityResult, [])).toMatchObject({
      message: expect.stringContaining("Reload the page to sign in again."),
      canRetry: false,
    });
  });

  it.each([
    ["the place's own elevation", null, null],
    ["another elevation", 12000, "12000"],
  ])(
    "GivenTryAgainAt_%s_WhenPressed_ThenItAsksForThatPointsProbabilitiesOnce (MEDI-654)",
    async (_, feet, asked) => {
      const { result, fetch } = await withApi(
        () => reply({}, 502),
        () => retryProbabilitiesAction(input, feet),
      );
      expect(result).toEqual({ ok: false, failure: "unavailable" });
      expect(fetch).toHaveBeenCalledTimes(1);
      const url = new URL(fetch.mock.calls[0]![0]);
      expect(url.pathname).toBe("/weather/probabilities");
      expect(url.searchParams.get("latitude")).toBe("39.11539");
      expect(url.searchParams.get("elevationFeet")).toBe(asked);
    },
  );

  it("GivenTryAgainWithNoSessionOrARefusedOne_WhenPressed_ThenItSaysTheSignInEndedAndStaysOnThePage (MEDI-654)", async () => {
    const press = () => retryProbabilitiesAction(input, null);
    const none = await withApi(() => reply({}), press, null);
    expect(none.result).toEqual({ ok: false, failure: "signed_out" });
    expect(none.fetch).not.toHaveBeenCalled();
    const refused = await withApi(() => reply({ code: "unauthenticated" }, 401), press);
    expect(refused.result).toEqual({ ok: false, failure: "signed_out" });
  });

  it.each<[string, { latitude: string; longitude: string }, unknown]>([
    ["a point that isn't one", { latitude: "x", longitude: "1" }, null],
    ["an elevation that isn't one", input, "12000"],
    ["an elevation out of range", input, 99999],
  ])("GivenTryAgainWith_%s_WhenSent_ThenNothingIsAsked (MEDI-654)", async (_, point, feet) => {
    const { result, fetch } = await withApi(
      () => reply({}),
      () => retryProbabilitiesAction(point, feet),
    );
    expect(result).toBeNull();
    expect(fetch).not.toHaveBeenCalled();
  });

  it("GivenASignedInVisitor_WhenThePageOpens_ThenEveryApiCallSendsTheSessionToken", async () => {
    const { fetch } = await withApi(
      (url) => (url.includes("/weather/forecast") ? reply(sampleForecast()) : reply({}, 502)),
      async () => {
        const { prelude } = await prerender(
          await ForecastPage({ searchParams: Promise.resolve({ ...input, view: "charts" }) }),
        );
        return new Response(prelude).text();
      },
    );
    const urls = fetch.mock.calls.map(([url]) => new URL(url).pathname);
    expect(urls).toEqual(
      expect.arrayContaining([
        "/weather/forecast",
        "/weather/probabilities",
        "/avalanche/forecast",
      ]),
    );
    for (const [, init] of fetch.mock.calls) {
      expect((init?.headers as Record<string, string>).authorization).toBe("Bearer token-1");
    }
  });

  it.each<[string, () => Promise<unknown>]>([
    ["discussion", () => loadDiscussion(input.latitude, input.longitude)],
    ["avalanche", () => loadAvalanche(input)],
    ["recent reports", () => loadActivity(input)],
    [
      "town forecast",
      () =>
        loadTownForecast(
          input,
          { status: "failed", input, failure: "unavailable" },
          Promise.resolve({ ok: false, failure: "not_covered" }),
        ),
    ],
  ])(
    "GivenAStreamedPart_WhenTheApiAnswers401_ThenItGoesToSignInInsteadOfFailing (%s)",
    async (_name, load) => {
      const { result } = await withApi(() => reply({ code: "unauthenticated" }, 401), load);
      expect(redirectTarget(result)).toBe(back);
    },
  );
});

describe("ForecastPage by elevation (MEDI-350, MEDI-653)", () => {
  const reply = (body: unknown, status = 200) =>
    Promise.resolve(new Response(JSON.stringify(body), { status }));
  const note =
    "Worked out from the forecast at 10,536 ft. Temperature and the rain or snow line follow the height. Water and wind are the same at every elevation, because the models can't tell them apart.";
  const area = (elevations: { label: string; feet: number }[], defaultElevationFeet: number) => ({
    id: "mesa1",
    name: "Mesa Lakes",
    latitude: 39.11539,
    longitude: -107.6584,
    placeName: "",
    createdAt: "2026-12-26T09:00:00Z",
    elevations,
    defaultElevationFeet,
  });
  const two = [
    { label: "Lake", feet: 10536 },
    { label: "Ski line", feet: 12000 },
  ];

  const render = async (
    params: Record<string, string>,
    {
      elevations = two,
      main = 10536,
      fails = null,
      limited = false,
    }: {
      elevations?: typeof two;
      main?: number;
      /** The elevation whose forecast doesn't load, or "own". */
      fails?: number | "own" | null;
      /** It fails because the user sent too many requests, with 40 seconds to wait. */
      limited?: boolean;
    } = {},
  ) => {
    vi.stubEnv("MEDI_API_URL", "http://api:8080");
    const fetch = vi.fn((url: string) => {
      if (url.endsWith("/areas")) return reply({ areas: [area(elevations, main)] });
      if (url.includes("/weather/forecast?")) {
        const feet = new URL(url).searchParams.get("elevationFeet");
        if (String(fails) === (feet ?? "own")) {
          if (!limited) return reply({ code: "unavailable" }, 502);
          const init = { status: 429, headers: { "Retry-After": "40" } };
          return Promise.resolve(new Response(JSON.stringify({ code: "rate_limited" }), init));
        }
        const sample = sampleForecast();
        if (feet === null) return reply(sample);
        const derived = { derived: true, derivedFromElevation: 10536, notes: [note] };
        return reply({
          ...sample,
          point: { ...sample.point, elevation: Number(feet) },
          ...derived,
        });
      }
      return reply({ code: "not_found" }, 404);
    });
    vi.stubGlobal("fetch", fetch);
    vi.spyOn(console, "error").mockImplementation(() => {});
    try {
      const searchParams = Promise.resolve({ ...input, ...params });
      address.query = new URLSearchParams({ ...input, ...params });
      const { prelude } = await prerender(await ForecastPage({ searchParams }));
      const page = await new Response(prelude).text();
      const urls = fetch.mock.calls.map(([url]) => url);
      return { page, urls };
    } finally {
      address.query = null;
      vi.unstubAllEnvs();
      vi.unstubAllGlobals();
      vi.restoreAllMocks();
    }
  };
  const asked = (urls: string[], path: string) => urls.filter((u) => u.includes(path));

  const OWN_URL = "http://api:8080/weather/forecast?latitude=39.11539&longitude=-107.6584";
  const SKI_URL = `${OWN_URL}&elevationFeet=12000`;
  /** The switch's or the table's pressed buttons, by their feet. */
  const pressed = (page: string) => [
    ...new Set(
      [...page.matchAll(/aria-pressed="true">(?:<strong>)?([\d,]+ ft)/g)].map((m) => m[1]),
    ),
  ];

  it("GivenTheSkiLineInTheAddress_WhenTheForecastLoads_ThenTheWeatherIsAskedThereAndTheRestIsNot", async () => {
    const { page, urls } = await render({ area: "mesa1", elevation: "12000", view: "charts" });
    // The shown one first; the place's own is for the table and the chart's thin line.
    expect(asked(urls, "/weather/forecast?")).toEqual([SKI_URL, OWN_URL]);
    expect(asked(urls, "/weather/probabilities?")).toHaveLength(1);
    expect(asked(urls, "/weather/probabilities?")[0]).toContain("elevationFeet=12000");
    for (const path of ["/avalanche/forecast?", "/snow/"]) {
      for (const url of asked(urls, path)) expect(url).not.toContain("elevationFeet");
    }
    expect(pressed(page)).toEqual(["12,000 ft"]);
    expect(page).toContain("Worked out from the forecast at 10,536 ft.");
    expect(page).toContain("Water and wind are the same at every elevation");
    // "How snow is worked out" says NBM's snow is changed from the place's own (MEDI-815).
    expect(page).toContain("NBM&#x27;s snow starts from NBM&#x27;s own at 10,536 ft");
    expect(page).not.toContain("Medi doesn&#x27;t change it");
  });

  it("GivenNoElevationOrOneTheAreaDoesntFollow_WhenTheForecastLoads_ThenTheDefault", async () => {
    for (const params of [{ area: "mesa1" }, { area: "mesa1", elevation: "13000" }]) {
      const own = await render(params);
      expect(asked(own.urls, "/weather/forecast?")).toEqual([OWN_URL]);
      expect(pressed(own.page)).toEqual(["10,536 ft"]);
      expect(own.page).not.toContain("Worked out from the forecast");
      const ski = await render(params, { main: 12000 });
      expect(asked(ski.urls, "/weather/forecast?")).toEqual([SKI_URL]);
      expect(pressed(ski.page)).toEqual(["12,000 ft"]);
      expect(ski.page).toContain("Worked out from the forecast at 10,536 ft.");
    }
  });

  it("GivenThePlacesOwnInTheAddress_WhenAnotherIsTheDefault_ThenThePlacesOwn", async () => {
    const { page, urls } = await render({ area: "mesa1", elevation: "10536" }, { main: 12000 });
    expect(asked(urls, "/weather/forecast?")).toEqual([OWN_URL]);
    expect(pressed(page)).toEqual(["10,536 ft"]);
  });

  it("GivenOverviewAndCharts_ThenEachHasOneSwitchAndOnlyChartsTheTable", async () => {
    const overview = (await render({ area: "mesa1" })).page;
    expect(overview.split('class="elevation-switch"')).toHaveLength(2);
    expect(overview).toContain("Forecast at");
    expect(overview).not.toContain('id="by-elevation"');
    expect(overview).toContain("view=charts#by-elevation");
    const charts = (await render({ area: "mesa1", view: "charts" })).page;
    expect(charts.split('class="elevation-switch"')).toHaveLength(2);
    expect(charts).toContain("Charts at");
    expect(charts.indexOf('id="by-elevation"')).toBeGreaterThan(-1);
    expect(charts.indexOf('id="by-elevation"')).toBeLessThan(charts.indexOf('id="hourly"'));
    expect(charts).toContain("★ </span>10,536 ft<!-- --> is this area&#x27;s default.");
  });

  it("GivenAnotherElevationsForecastFails_ThenItsCellsAreDashesAndThePageShows", async () => {
    const { page } = await render({ area: "mesa1", view: "charts" }, { fails: 12000 });
    expect(page).toContain("The forecast for 12,000 ft didn&#x27;t load.");
    expect(page).toContain('id="hourly"');
    expect(page).not.toContain("The forecast for 10,536 ft");
  });

  it("GivenAnotherElevationsForecastIsRateLimited_ThenItSaysTooManyRequestsAndTheWait", async () => {
    const { page } = await render(
      { area: "mesa1", view: "charts" },
      { fails: 12000, limited: true },
    );
    expect(page).toContain(
      "No forecast for 12,000 ft yet. Medi has had too many requests from your account in the last minute. Try again in 40 seconds.",
    );
    expect(page).not.toContain("The forecast for 12,000 ft didn&#x27;t load");
    expect(page).toContain('id="hourly"');
  });

  it("GivenTheShownElevationsForecastFails_ThenTheTableUnderTheMessageStillHasTheOthers", async () => {
    const { page } = await render({ area: "mesa1" }, { main: 12000, fails: 12000 });
    expect(page).toContain("The weather forecast");
    expect(page).toContain('id="by-elevation"');
    expect(page).toContain("The forecast for 12,000 ft didn&#x27;t load.");
    expect(page).not.toContain("The forecast for 10,536 ft");
    expect(pressed(page)).toEqual(["12,000 ft"]);
  });

  it("GivenAnAreaWithOneElevation_WhenTheForecastLoads_ThenNoSwitchAndNoTable", async () => {
    for (const view of ["overview", "charts"]) {
      const { page, urls } = await render(
        { area: "mesa1", view },
        { elevations: [{ label: "Lake", feet: 10536 }] },
      );
      expect(page).not.toContain("elevation-switch");
      expect(page).not.toContain("By elevation");
      expect(page).toContain("Edit elevations");
      expect(asked(urls, "/weather/forecast?")).toEqual([OWN_URL]);
    }
  });
});

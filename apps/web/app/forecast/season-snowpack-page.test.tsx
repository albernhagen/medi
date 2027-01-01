import { readFileSync } from "node:fs";
import { join } from "node:path";
import { act, isValidElement, type ReactElement, type ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { prerender } from "react-dom/static";
import { describe, expect, it, vi } from "vitest";
import { mountOnFakeDom, type FakeNode } from "../areas/fake-dom";
import { toApiSnowSeason } from "../../lib/medi-api-client";
import ForecastPage from "./page";
import { sampleForecast } from "./sample";
import { NO_OVERLAY, type TimeEvent } from "./pinned-time";
import { BC_PARTS, sampleSeasonBody } from "./season-sample";
import { seasonChart } from "./season-snowpack";
import { SeasonChartView, SeasonSnowpackChart } from "./season-snowpack-chart";

vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) => (name === "medi_session" ? { name, value: "token-1" } : undefined),
  }),
}));
// The line with the data's age reads the app router, which only Next.js mounts (MEDI-647).
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {} }),
}));

const input = { latitude: "39.11539", longitude: "-107.65840" };
const SEASON_URL = "http://api:8080/snow/season?latitude=39.11539&longitude=-107.6584";
const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));
const plain = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replaceAll("&#x27;", "'");
const streamed = async (node: ReactNode) => {
  const { prelude } = await prerender(node);
  return new Response(prelude).text();
};

async function render({
  season,
  countryCode = "us",
  finish = streamed,
  view = "snowpack",
}: {
  season: () => Promise<Response>;
  countryCode?: string;
  finish?: (node: ReactNode) => Promise<string> | string;
  view?: string;
}) {
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  const forecast = sampleForecast();
  const fetch = vi.fn((url: string) => {
    if (url.includes("/snow/season")) return season();
    if (url.includes("/weather/forecast")) {
      return reply({ ...forecast, point: { ...forecast.point, countryCode } });
    }
    return reply({ code: "source_failed" }, 502);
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
}

/** The last copy of the section: the streamed answer follows its loading frame. */
const section = (page: string) => {
  const start = page.lastIndexOf('<section id="season-snowpack"');
  return start < 0 ? "" : page.slice(start, page.indexOf("</section>", start));
};

describe("ForecastPage's season snowpack", () => {
  it("GivenAStationWithANormal_ThenOverviewsLastLineLinksToTheSection", async () => {
    const { page, text, urls } = await render({
      season: () => reply(sampleSeasonBody()),
      view: "overview",
    });
    expect(urls.filter((url) => url === SEASON_URL)).toHaveLength(1);
    expect(page).toContain(
      '<a href="/forecast?latitude=39.11539&amp;longitude=-107.65840&amp;view=snowpack#season-snowpack">Snowpack is 124% of normal</a>',
    );
    // The section itself is in the Snowpack view (MEDI-706).
    expect(section(page)).toBe("");
    expect(page.indexOf(">Snowpack is 124% of normal</a>")).toBeGreaterThan(
      page.indexOf('id="days"'),
    );
    // The station's name and distance are in the Snowpack view too (MEDI-707).
    expect(text).not.toContain("Red Mountain Pass, 0.5 miles away");
  });

  it("GivenASeason_ThenTheSectionSaysTheFiguresTheStationTheNormalAndThatItIsWater", async () => {
    const { page } = await render({ season: () => reply(sampleSeasonBody()) });
    const words = plain(section(page));
    expect(words).toContain("124% of normal");
    expect(words).toContain(
      "11.8″ of water in the snow on Tue, Dec 29. Normal for the date is 9.5″.",
    );
    expect(words).toContain("47% of the usual peak, 25.0″ around April 25.");
    expect(words).toMatch(/Red Mountain Pass SNOTEL, 0\.5 miles away at 11,060 ft, [\d,]+ ft /);
    expect(words).toContain("Normal is the 1991 to 2020 median.");
    expect(words).toContain("These figures are the water held in the snow, not its depth.");
    expect(words).toContain("Water is smaller than depth because an inch of water makes about");
    expect(section(page)).toContain('href="https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713"');
    // Before the nearby stations and places (MEDI-707).
    expect(page.indexOf('id="season-snowpack"')).toBeLessThan(page.indexOf('id="nearby"'));
    // What the figures mean is closed; the station they are from is in view.
    expect(section(page)).toMatch(
      /<details class="how-to-read"><summary>How to read this<\/summary><div class="how-to-read-body"><p>Normal is the 1991 to 2020 median\.[^]*<\/p><\/div><\/details>[^]*Red Mountain Pass SNOTEL/,
    );
  });

  it("GivenACanadianPoint_ThenTheSectionShowsAndSourcesCreditTheProvince", async () => {
    const { page, text } = await render({
      season: () => reply(sampleSeasonBody(BC_PARTS)),
      countryCode: "ca",
    });
    const words = plain(section(page));
    expect(words).toContain("Mount Revelstoke, a BC snow station, 3.5 miles away at 6,017 ft");
    expect(words).toContain("Normal is the median of 32 years on record.");
    expect(text).toContain(
      "Season snowpack: Province of British Columbia, Automated Snow Weather Stations, open.canada.ca. Contains information licensed under the Open Government Licence - British Columbia.",
    );
  });

  it("GivenASnotelStation_ThenSourcesLinkTheNetworkAndTheStation", async () => {
    const { text } = await render({ season: () => reply(sampleSeasonBody()) });
    expect(text).toContain(
      "Season snowpack: USDA NRCS SNOTEL, wcc.sc.egov.usda.gov; Red Mountain Pass SNOTEL page, wcc.sc.egov.usda.gov.",
    );
  });

  it("GivenTooEarlyInTheSeason_ThenNoLineAndTheSectionStillShows", async () => {
    const summary = {
      ...sampleSeasonBody().summary,
      normalInches: 0.6,
      percentOfNormal: null,
      percentReason: "too_early",
    };
    const { page, text } = await render({ season: () => reply(sampleSeasonBody({ summary })) });
    expect(text).not.toContain("Snowpack is ");
    expect(plain(section(page))).toContain("Too early to compare");
  });

  it.each([
    [
      "no station",
      () => reply({ code: "no_station" }, 404),
      "No snow station within 50 miles of this point has a recent reading and a normal to compare it with, so Medi has no season snowpack here.",
    ],
    [
      "a failure",
      () => reply({ code: "source_failed" }, 502),
      "This season's snowpack didn't load from the snow stations. Try again in a few minutes.",
    ],
  ])("Given %s_ThenOneSentenceNoLineAndTheRestOfThePage", async (_name, season, sentence) => {
    const { page, text } = await render({ season });
    expect(plain(section(page))).toContain(sentence);
    expect(section(page)).not.toContain("<svg");
    expect(text).not.toContain("Snowpack is ");
    expect(page).toContain("<h1>Grand Mesa</h1>");
    expect(page).toContain('<section id="nearby"');
  });

  it("GivenTheCallIsSlow_ThenTheForecastShowsWithALoadingLine", async () => {
    const { page, text } = await render({
      season: () => new Promise<Response>(() => {}),
      finish: (node) => renderToStaticMarkup(node),
    });
    expect(page).toContain("<h1>Grand Mesa</h1>");
    expect(text).toContain("Loading this season's snowpack.");
  });

  it("GivenAPointInNeitherCountry_ThenNoSectionAndNoCall", async () => {
    const { page, urls } = await render({
      season: () => reply(sampleSeasonBody()),
      countryCode: "",
    });
    expect(urls).not.toContain(SEASON_URL);
    expect(page).not.toContain("season-snowpack-heading");
  });
});

describe("the season chart", () => {
  const chart = seasonChart(toApiSnowSeason(sampleSeasonBody())!);
  const view = (day: number, chosen = "") =>
    renderToStaticMarkup(
      <SeasonChartView
        chart={chart}
        station="Red Mountain Pass SNOTEL"
        date={{ day, overlay: { ...NO_OVERLAY, over: true } }}
        chosen={chosen}
        onDate={() => {}}
        onChoose={() => {}}
      />,
    );

  it("GivenNoChoice_ThenDrawsThisSeasonTheNormalAndBothRangesWithAKeyInWords", () => {
    const html = view(89);
    for (const path of Object.values(chart.paths)) expect(html).toContain(`d="${path}"`);
    expect(html).not.toContain('<path class="season-past"');
    const key = plain(html.slice(html.indexOf('<ul class="season-key"')));
    expect(key).toMatch(
      /^This season, 2026-27NormalMiddle 8 in 10 past seasonsLowest to highest past season/,
    );
    expect(html).toContain('<option value="" selected="">None</option>');
    expect(plain(html)).toContain("1983-84, highest peak on record");
  });

  it("GivenAChosenSeason_ThenItDrawsAsAFurtherLineAndIsInTheReadingTheKeyAndTheTable", () => {
    const html = view(89, "2026");
    expect(html).toContain('<path class="season-past" d="M0,300');
    expect(html).toContain('<th scope="col">2025-26</th>');
    expect(plain(html.slice(html.indexOf("<dl>"), html.indexOf("</dl>")))).toContain("2025-26");
    expect(plain(html.slice(html.indexOf('<ul class="season-key"')))).toContain("Normal2025-26");
  });

  it("GivenADate_ThenTheReadingAndTheSliderGiveItsWaterNormalAndPercent", () => {
    const html = view(89);
    const reading = plain(
      html.slice(html.indexOf('class="season-reading"'), html.indexOf("</dl>")),
    );
    for (const words of ["Tue, Dec 29", "11.8″", "9.5″", "124%"]) expect(reading).toContain(words);
    expect(html).toMatch(/<input[^>]*type="range"[^>]*max="364"[^>]*value="89"/);
    expect(html).toContain(
      'aria-valuetext="Tue, Dec 29: This season 11.8 inches, normal 9.5 inches, 124% of normal"',
    );
    // Under an inch of normal, no percent in the reading.
    const early = view(8);
    expect(early.slice(0, early.indexOf("</dl>"))).not.toContain("Percent of normal");
  });

  it("GivenTheControls_WhenUsed_ThenTheyChooseTheSeasonAndTheDateWithNoRequest", () => {
    // The repo has no DOM for tests, so this calls the rendered elements' own handlers.
    type Control = ReactElement<{ onChange: (e: unknown) => void; children?: ReactNode }>;
    const found: Record<string, Control> = {};
    const collect = (node: ReactNode): void => {
      if (Array.isArray(node)) return node.forEach(collect);
      if (!isValidElement<{ children?: ReactNode }>(node)) return;
      if (typeof node.type === "string") found[node.type] = node as Control;
      collect(node.props.children);
    };
    const events: TimeEvent[] = [];
    const seasons: string[] = [];
    function Probe() {
      const tree = SeasonChartView({
        chart,
        station: "x",
        date: { day: null, overlay: NO_OVERLAY },
        chosen: "",
        onDate: (event) => events.push(event),
        onChoose: (s) => seasons.push(s),
      });
      collect(tree);
      return tree;
    }
    renderToStaticMarkup(<Probe />);
    const fetch = vi.fn();
    vi.stubGlobal("fetch", fetch);
    found.select!.props.onChange({ currentTarget: { value: "1984" } });
    found.input!.props.onChange({ currentTarget: { value: "88" } });
    vi.unstubAllGlobals();
    expect(seasons).toEqual(["1984"]);
    expect(events).toEqual([{ kind: "slide", hour: 88 }]);
    expect(fetch).not.toHaveBeenCalled();
  });

  it("GivenAPointerAFingerOrTheKeyboard_WhenItLeaves_ThenTheMarkerHidesAndTheNewestDateReads", async () => {
    const page = await mountOnFakeDom();
    try {
      await act(async () => page.root.render(<SeasonSnowpackChart chart={chart} station="x" />));
      const one = (name: string) =>
        page.container.all((n) => (n.attributes.get("class") ?? "").split(" ").includes(name))[0]!;
      const state = () => [
        one("season-marker").attributes.get("class") === "season-marker",
        one("season-reading").textContent.slice(0, 10),
      ];
      const plot: FakeNode = Object.assign(one("season-plot"), {
        getBoundingClientRect: () => ({ left: 0, width: 365 }),
      });
      const send = (type: string, fields: object, target = plot) =>
        page.send(type, target, { clientX: 31, clientY: 5, pointerId: 1, button: 0, ...fields });
      const newest = [false, "Tue, Dec 2"];
      const picked = [true, "Sun, Nov 1"];
      expect(state()).toEqual(newest);

      const mouse = { pointerType: "mouse", relatedTarget: null };
      await send("pointermove", mouse);
      expect(state()).toEqual(picked);
      await send("pointerout", mouse);
      expect(state()).toEqual(newest);

      const touch = { pointerType: "touch", relatedTarget: null };
      const tap = async (target = plot) => {
        await send("pointerdown", touch, target);
        await send("pointerup", touch, target);
        await send("pointerout", touch, target);
      };
      await tap();
      await tap(one("ensemble-select"));
      expect(state()).toEqual(picked);
      await tap(page.container);
      expect(state()).toEqual(newest);

      const slider = Object.assign(one("stake-slider"), { matches: () => true, value: "31" });
      await send("focusin", {}, slider);
      expect(state()).toEqual([true, "Tue, Dec 2"]);
      await send("input", {}, slider);
      await send("pointermove", mouse);
      await send("pointerout", mouse);
      expect(state()).toEqual(picked);
      await send("focusout", { relatedTarget: null }, slider);
      expect(state()).toEqual(newest);
    } finally {
      await act(async () => page.root.unmount());
      vi.unstubAllGlobals();
    }
  });

  it("GivenAScreenReader_ThenTheDrawingIsHiddenAndATableHasARowAMonth", () => {
    const html = view(89);
    expect(html).toContain('class="season-plot" aria-hidden="true"');
    expect(html).toContain('<div class="visually-hidden"><table>');
    expect(html.match(/<th scope="row">/g)).toHaveLength(12);
    const table = plain(html.slice(html.indexOf("<table>")));
    expect(table).toMatch(/Tue, Dec 1[\d.]+ inches[\d.]+ inches\d+%/);
    expect(table).toContain("Fri, Jan 1Not yet");
  });

  it("GivenTheStyles_ThenThisSeasonIsTheThickestLineAndNoDangerColourIsUsed", () => {
    const css = readFileSync(join(__dirname, "..", "globals.css"), "utf8");
    const rules = [...css.matchAll(/\.season-[^{}]*\{[^}]*\}/g)].map((m) => m[0]).join("\n");
    expect(rules).not.toContain("--danger");
    const width = (mark: string) =>
      Number(new RegExp(`\\.season-${mark} \\{[^}]*stroke-width: ([\\d.]+)`).exec(css)?.[1]);
    expect(width("water")).toBeGreaterThan(Math.max(width("normal"), width("past")));
  });
});

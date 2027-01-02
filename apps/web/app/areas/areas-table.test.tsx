import { readFileSync } from "node:fs";
import { join } from "node:path";
import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { prerender } from "react-dom/static";
import { describe, expect, it, vi } from "vitest";
import { AreaChoiceProvider } from "./area-choice";
import type { ApiArea } from "./areas";
import { AreasTable, RecentSlidesNote, SnowpackCredit } from "./areas-table";
import { AreasView, SavedAreas } from "./areas-view";
import type { ApiGlance, ApiGlanceDay, ApiSnowRange, GlanceResult } from "./glance";

// The line with the data's age reads the app router, which only Next.js mounts (MEDI-647).
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: () => {} }) }));

const plain = (html: string) => html.split(/<[^>]*>/).join("");
const FETCHED = "2026-12-30T16:05:00Z";

const area = (id: string, name: string): ApiArea => ({
  id,
  name,
  latitude: 39.1,
  longitude: -107.6,
  placeName: "",
  createdAt: "2026-12-26T09:00:00Z",
});

/** A snow window: its average and likely range. */
const snow = (average: number, low: number, high: number, modelsSplit = false): ApiSnowRange => ({
  average,
  likely: { low, high },
  modelsSplit,
});

/** A day of weather and wind, each value with its likely range (MEDI-641). */
const day = (date: string, high: number, gust: number): ApiGlanceDay => ({
  date,
  highF: { average: high, likely: { low: high - 2, high: high + 2 } },
  lowF: { average: high - 12, likely: null },
  sky: "Partly cloudy",
  gust: {
    average: gust,
    likely: { low: gust - 6, high: gust + 6 },
    peakHour: 14,
    windFromDeg: 270,
  },
  windMph: { average: 11.6, likely: null },
  freezingFt: { average: 9420, likely: { low: 8960, high: 9810 } },
});
const days = [day("2026-12-30", 21, 32), day("2026-12-31", 25, 41), day("2027-01-01", 28, 18)];

const glance: ApiGlance = {
  elevationFeet: 10318,
  station: {
    name: "Mesa Lakes",
    distanceMiles: 2,
    date: "2026-12-30",
    newSnow24hInches: 4,
    depthInches: 30,
  },
  weather: {
    status: "ok",
    snow: null,
    noSnow: false,
    modelsDisagree: false,
    gustMph: null,
    next24h: snow(0.44, 0.2, 0.7),
    next3d: snow(4, 2, 6),
    next7d: snow(9.8, 6.4, 14, true),
    next14d: { ...snow(16.2, 11, 23.4), models: 3 },
    days,
  },
  avalanche: {
    status: "rated",
    level: 3,
    day: "today",
    dayName: "",
    center: "Colorado Avalanche Information Center",
    warning: true,
    centerShortName: "CAIC",
    today: { above: 3, near: 3, below: 2 },
    tomorrow: { above: 3, near: 2, below: null },
    problems: ["Persistent Slab", "Wind Slab"],
    issuedDate: "",
  },
  snowpack: {
    percentOfNormal: 124,
    percentReason: null,
    waterInches: 11.8,
    normalInches: 9.5,
    percentOfPeak: 47,
    date: "2026-12-29",
    stationName: "Red Mountain Pass",
    distanceMiles: 0.5,
    source: { name: "USDA NRCS SNOTEL", url: "https://wcc.sc.egov.usda.gov/", attribution: "" },
  },
  rowDanger: 3,
  recentAvalanches: {
    count: 6,
    largestSize: 2.5,
    sources: [{ name: "Invented Network", url: "https://example.invalid/min" }],
  },
};

/** The glance of an area that follows two other elevations, the second with no 7-day window. */
const three: ApiGlance = {
  ...glance,
  elevations: [
    { label: "Pass", feet: 10318, next24h: null, next3d: null, next7d: snow(9.8, 6.4, 14) },
    {
      label: "Ski line",
      feet: 12500,
      next24h: snow(3, 2, 4),
      next3d: null,
      next7d: snow(20, 14, 28),
      next14d: { ...snow(31, 22, 41), models: 2 },
    },
    { label: "9,500 ft", feet: 9500, next24h: snow(1, 1, 1), next3d: null, next7d: null },
  ],
};

const ok = (g: ApiGlance = glance): Promise<GlanceResult> =>
  Promise.resolve({ ok: true, glance: g });
const never = () => new Promise<GlanceResult>(() => {});

const streamed = async (node: ReactNode) => {
  // The rows in their places: past React's usual size a loaded row is sent apart from the page.
  const { prelude } = await prerender(node, { progressiveChunkSize: Infinity });
  return new Response(prelude).text();
};

describe("AreasTable", () => {
  it("GivenSavedAreas_WhenRendered_ThenOneTableWithEveryColumnInOrder", async () => {
    const html = await streamed(
      <AreasTable areas={[area("a1", "Mesa Lakes")]} glances={{ a1: ok() }} />,
    );
    expect(html.split("<table").length - 1).toBe(1);
    const headers = [...html.matchAll(/<th scope="col"[^>]*>(.*?)<\/th>/g)].map((m) =>
      plain(m[1]!).replace(/[▲▼]/g, ""),
    );
    expect(headers).toEqual([
      "Area",
      "Danger today, tomorrow",
      "Recent slides",
      "Last 24 h",
      "Snowpack",
      "Next 24 h",
      "3 days",
      "7 days",
      "14 days",
      "Weather Today",
      "Weather Tomorrow",
      "Weather In 2 days",
      "Freezing level",
      "Wind Today",
      "Wind Tomorrow",
      "Wind In 2 days",
    ]);
  });

  it("GivenNoChosenSort_WhenRendered_ThenEveryHeaderIsAButtonAndAreaCarriesAriaSortAscending", async () => {
    const html = await streamed(
      <AreasTable areas={[area("a1", "Mesa Lakes")]} glances={{ a1: ok() }} />,
    );
    expect(html.split('<button type="button" class="sort-button"').length - 1).toBe(16);
    expect(html.match(/aria-sort="[^"]*"/g)).toEqual(['aria-sort="ascending"']);
    expect(html).toMatch(
      /<th scope="col" role="columnheader" class="col-area" aria-sort="ascending"><button[^>]*>Area/,
    );
    expect(plain(html)).toContain("sorted by Area, A to Z");
  });

  it.each([
    ["watch", "Avalanche watch"],
    ["special", "Special avalanche bulletin"],
    [null, null],
  ] as const)("GivenTheBulletin_%s_WhenRendered_ThenTheRowSays_%s", async (bulletin, words) => {
    const avalanche = { ...glance.avalanche, warning: false, bulletin };
    const html = await streamed(
      <AreasTable
        areas={[area("a1", "Mesa Lakes")]}
        glances={{ a1: ok({ ...glance, avalanche }) }}
      />,
    );
    expect(html.match(/<strong class="glance-warning">([^<]*)/)?.[1] ?? null).toBe(words);
    expect(plain(html)).not.toContain("Avalanche warning");
  });

  it("GivenALoadedArea_WhenRendered_ThenItsRowShowsEveryColumnsNumbers", async () => {
    const text = plain(
      await streamed(<AreasTable areas={[area("a1", "Mesa Lakes")]} glances={{ a1: ok() }} />),
    );
    for (const part of [
      "Mesa Lakes",
      "10,318 ft, CAIC",
      "Avalanche warning",
      "Today 3 Considerable",
      "Tomorrow 3 Considerable",
      "Persistent Slab, Wind Slab",
      "4.0″",
      "0.4″",
      "likely 0.2–0.7″",
      "likely 2–6″",
      "10″",
      "likely 6–14″",
      "Models split",
      "124% of normal",
      "11.8″ water",
      "Red Mountain Pass, 0.5 mi",
      "6, up to 2.5",
    ]) {
      expect(text).toContain(part);
    }
    expect(text.split("Models split")).toHaveLength(2);
    expect(text).not.toMatch(/same|more elevation|Good snow/);
  });

  it("GivenReportedAvalanches_WhenRendered_ThenTheSafetyTabsCellItsHeadingsHelpAndTheNote", async () => {
    const help =
      "Avalanches reported within 31 miles in the last 7 days. No reports does not mean none happened.";
    const slidesOf = (html: string) =>
      plain(/<td role="cell" class="col-safety col-slides">(.*?)<\/td>/.exec(html)?.[1] ?? "");
    const html = await streamed(
      <AreasTable areas={[area("a1", "Mesa Lakes")]} glances={{ a1: ok() }} />,
    );
    expect(slidesOf(html)).toContain("6, up to 2.5");
    expect(html).toMatch(
      new RegExp(
        `class="col-safety col-slides"><button type="button" class="sort-button" title="${help}">Recent slides`,
      ),
    );
    const none = { ...glance.recentAvalanches!, count: 0, largestSize: null };
    const quiet = await streamed(
      <AreasTable
        areas={[area("a1", "Mesa Lakes")]}
        glances={{ a1: ok({ ...glance, recentAvalanches: none }) }}
      />,
    );
    expect(slidesOf(quiet)).toBe("–none reported");

    const note = (g: ApiGlance) =>
      renderToStaticMarkup(
        <RecentSlidesNote
          rows={[{ area: area("a1", "Mesa Lakes"), result: { ok: true, glance: g } }]}
        />,
      );
    expect(plain(note({ ...glance, recentAvalanches: none }))).toBe(
      `Recent slides: ${help} Reports from Invented Network.`,
    );
    expect(note(glance)).toContain('<a href="https://example.invalid/min">Invented Network</a>');
    expect(note({ ...glance, recentAvalanches: null })).toBe("");
  });

  it("GivenKnownDanger_WhenRendered_ThenABandForTheRowAndANumberedChipWithItsWordEachDay", async () => {
    const avalanche = {
      ...glance.avalanche,
      today: { above: 2, near: 1, below: 1 },
      tomorrow: { above: 4, near: 3, below: null },
    };
    const html = await streamed(
      <AreasTable
        areas={[area("a1", "Mesa Lakes")]}
        glances={{ a1: ok({ ...glance, avalanche, rowDanger: 4 }) }}
      />,
    );
    expect(html).toMatch(
      /<span class="row-danger-band danger-swatch-4" aria-hidden="true"[^>]*><\/span>/,
    );
    const cell = /<td role="cell" class="col-safety">(.*?)<\/td>/.exec(html)?.[1] ?? "";
    expect(cell).toContain('<span class="danger-chip danger-swatch-2">2</span>');
    expect(plain(cell)).toContain("Today 2 Moderate");
    expect(plain(cell)).toContain("Tomorrow 4 High");
    // The same two lines sit under the area's name, for a table with no danger column.
    const name = /<th scope="row"[^>]*>(.*?)<\/th>/.exec(html)?.[1] ?? "";
    expect(plain(/<span class="area-danger">.*/.exec(name)?.[0] ?? "")).toMatch(
      /^Today 2 ModerateTomorrow 4 HighPersistent Slab, Wind Slab/,
    );
  });

  it("GivenOnlyTomorrowIsRated_WhenRendered_ThenBothDaysShowAndTodaySaysNoneIsSaved", async () => {
    const avalanche = { ...glance.avalanche, today: null };
    const text = plain(
      await streamed(
        <AreasTable
          areas={[area("a1", "Mesa Lakes")]}
          glances={{ a1: ok({ ...glance, avalanche }) }}
        />,
      ),
    );
    expect(text).toContain("Today No saved ratingTomorrow 3 Considerable");
  });

  it("GivenGoodSnowOrAThaw_WhenRendered_ThenTheTagWithItsReasonOrTheNoteAndElseNothing", async () => {
    const calm = {
      ...glance,
      avalanche: { ...glance.avalanche, warning: false },
      goodSnow: { averageInches: 9.2, lastDay: "Friday" as const },
      thawNote: { text: "Rain possible Thu afternoon" },
    };
    const render = async (g: ApiGlance) =>
      streamed(<AreasTable areas={[area("a1", "Mesa Lakes")]} glances={{ a1: ok(g) }} />);
    const html = await render(calm);
    expect(html).toContain('<strong class="good-snow">Good snow</strong>');
    expect(plain(html)).toContain("9″ of dry snow by Friday, light wind");
    expect(plain(html)).toContain("Rain possible Thu afternoon");
    const high = await render({ ...calm, rowDanger: 4 });
    expect(high).not.toContain("good-snow");
    expect(plain(await render(glance))).not.toMatch(/Rain possible|Thaw/);
  });

  it("GivenTheNewFieldsAreMissing_WhenRendered_ThenADashOrNothingAndTheRestOfTheRow", async () => {
    const older: ApiGlance = { ...glance };
    delete older.rowDanger;
    const html = await streamed(
      <AreasTable
        areas={[area("a1", "Mesa Lakes")]}
        glances={{
          a1: ok({
            ...older,
            weather: {
              ...glance.weather,
              next24h: null,
              next3d: { average: 4, likely: null, modelsSplit: false },
            },
          }),
        }}
      />,
    );
    const cells = [...html.matchAll(/<td role="cell" class="col-snow">(.*?)<\/td>/g)].map((m) =>
      plain(m[1]!),
    );
    expect(cells[1]).toBe("–");
    expect(cells[2]).toBe("4″4 inches");
    expect(cells[3]).toContain("10″");
    expect(html).not.toContain("danger-band");
    expect(plain(html)).toContain("Today 3 Considerable");
  });

  it("GivenAnEveningForecastAndNoneSavedForToday_WhenRendered_ThenTodaySaysSoBesideTomorrowsDanger", async () => {
    const avalanche = {
      ...glance.avalanche,
      level: 4,
      day: "tomorrow",
      today: null,
      tomorrow: { above: 4, near: 3, below: 2 },
    };
    const html = await streamed(
      <AreasTable
        areas={[area("a1", "Mesa Lakes")]}
        glances={{ a1: ok({ ...glance, avalanche }) }}
      />,
    );
    const cell = plain(/<td role="cell" class="col-safety">(.*?)<\/td>/.exec(html)?.[1] ?? "");
    expect(cell).toBe("Today No saved ratingTomorrow 4 HighPersistent Slab, Wind Slab");
  });

  it("GivenTodaysDangerFromTheForecastThatEnded_WhenRendered_ThenItStaysAndSaysSoUntilMidnight", async () => {
    // Colorado at 18:15: the forecast for tomorrow came out at 16:30.
    const until = "2027-01-01T00:00:00-07:00";
    const avalanche = {
      ...glance.avalanche,
      today: { above: 4, near: 3, below: 2 },
      tomorrow: { above: 2, near: 2, below: 1 },
      expiresAt: "2027-01-01T23:30:00Z",
      endedToday: { endedAt: "2026-12-31T16:30:00-07:00", until },
    };
    const html = await streamed(
      <AreasTable
        areas={[area("a1", "Mesa Lakes")]}
        glances={{ a1: ok({ ...glance, avalanche, rowDanger: 4 }) }}
      />,
    );
    const cell = /<td role="cell" class="col-safety">(.*?)<\/td>/.exec(html)?.[1] ?? "";
    expect(plain(cell)).toBe(
      "Today 4 HighFrom the forecast that ended at 4:30 PMTomorrow 2 ModeratePersistent Slab, Wind Slab",
    );
    // A kept page drops today's rating, and the row's band with it, at midnight; tomorrow's stays.
    const [, kept = ""] = cell.split(`data-valid-until="${until}"`);
    expect(kept).toContain("danger-swatch-4");
    expect(html).toMatch(
      new RegExp(`row-danger-band danger-swatch-4" aria-hidden="true" data-valid-until="${until}"`),
    );
  });

  it("GivenThePage_WhenRendered_ThenOneLineUnderTheHeadingHasTheTimeTheCountAndRefresh", async () => {
    const html = await streamed(
      <AreasView
        result={{ ok: true, areas: [area("a1", "Mesa Lakes"), area("a2", "Skyway")] }}
        glances={{ a1: ok(), a2: ok() }}
        fetchedAt={FETCHED}
      />,
    );
    // The server doesn't know the viewer's time zone, so the first paint names UTC (MEDI-647).
    expect(plain(html)).toMatch(/^Areas\s*Updated 4:05 PM UTC\. 2 of 25 areas\.Refresh/);
    expect(html.split(`<time dateTime="${FETCHED}">`)).toHaveLength(2);
    expect(plain(html)).not.toContain("Fetched");
  });

  it("GivenAreasStillLoading_WhenRendered_ThenEachRowIsAPlaceholderWithTheSameThreeLines", () => {
    const html = renderToStaticMarkup(
      <AreasTable
        areas={[area("a1", "Mesa Lakes"), area("a2", "Skyway")]}
        glances={{ a1: never(), a2: never() }}
      />,
    );
    expect(html.split('<tr role="row" class="area-loading">').length - 1).toBe(2);
    // Fourteen placeholder cells a row, each with the cell's three-line box.
    expect(html.split('class="cell-lines skeletons"').length - 1).toBe(30);
    // The names show while the numbers load, and the lead sentence keeps its space.
    expect(plain(html)).toContain("Mesa Lakes");
    expect(html).toContain("areas-sentence skeletons");
  });

  it("GivenAnAreaWithNoGlanceComing_WhenRendered_ThenItsRowSaysItDidntLoadAndNothingWaitsOnIt", () => {
    const html = renderToStaticMarkup(
      <AreasTable areas={[area("a1", "Mesa Lakes")]} glances={{}} />,
    );
    expect(html).toContain('<tr role="row" class="area-failed">');
    expect(html).not.toContain("skeletons");
  });

  it("GivenOneAreaFailsAndAnotherLoads_WhenRendered_ThenTheFailedRowsCellsSaySoAndTheOtherFillsIn", async () => {
    const html = await streamed(
      <AreasTable
        areas={[area("a1", "Mesa Lakes"), area("a2", "Skyway")]}
        glances={{ a1: Promise.resolve({ ok: false }), a2: ok() }}
      />,
    );
    const failed = /<tr role="row" class="area-failed">.*?<\/tr>/.exec(html)?.[0] ?? "";
    expect(plain(failed)).toContain("Mesa Lakes");
    expect(failed.split("Didn&#x27;t load").length - 1).toBe(15);
    expect(plain(html)).toContain("likely 6–14″");
  });

  it("GivenTheTable_WhenRendered_ThenTheColumnButtonsAreThereAndSnowIsChosen", async () => {
    const html = await streamed(
      <AreasTable areas={[area("a1", "Mesa Lakes")]} glances={{ a1: ok() }} />,
    );
    expect(html).toContain('role="group" aria-label="Columns to show"');
    const buttons = [...html.matchAll(/aria-pressed="(\w+)">([^<]*)</g)].map((m) => [m[2], m[1]]);
    expect(buttons).toEqual([
      ["Snow", "true"],
      ["Safety", "false"],
      ["Weather", "false"],
      ["Wind", "false"],
      ["Snowpack", "false"],
    ]);
    expect(html).toContain('<table class="areas-table" role="table" data-group="snow">');
  });

  it("GivenTooEarlyToCompare_WhenRendered_ThenTheWordsAndTheWaterWithNoPercent", async () => {
    const early = {
      ...glance.snowpack!,
      percentOfNormal: null,
      percentReason: "too_early",
      waterInches: 0.4,
    };
    const text = plain(
      await streamed(
        <AreasTable
          areas={[area("a1", "Mesa Lakes")]}
          glances={{ a1: ok({ ...glance, snowpack: early }) }}
        />,
      ),
    );
    expect(text).toContain("Too early to compare");
    expect(text).toContain("0.4″ water");
    expect(text).not.toContain("% of normal");
  });

  it("GivenNoSnowpackOrAnOlderApiWithout_WhenRendered_ThenWhyOrADashAndTheRowStillLoads", async () => {
    const older: ApiGlance = { ...glance };
    delete older.snowpack;
    for (const [g, words] of [
      [{ ...glance, snowpack: null, snowpackStatus: "failed" }, "Didn't load"],
      [{ ...glance, snowpack: null, snowpackStatus: "no_station" }, "No station within 50 miles"],
      [older, "–"],
    ] satisfies [ApiGlance, string][]) {
      const html = await streamed(
        <AreasTable areas={[area("a1", "Mesa Lakes")]} glances={{ a1: ok(g) }} />,
      );
      const cell = /<td role="cell" class="col-snowpack">(.*?)<\/td>/.exec(html)?.[1] ?? "";
      expect(plain(cell).replace("&#x27;", "'")).toBe(words);
      expect(plain(html)).toContain("Today 3 Considerable");
      expect(plain(html)).toContain("likely 6–14″");
    }
  });

  it("GivenASnowpack_WhenRendered_ThenNoDangerColourInItsCellAndItsSourceCredited", async () => {
    const bc = {
      ...glance.snowpack!,
      percentOfNormal: 40,
      source: {
        name: "Province of British Columbia",
        url: "https://catalogue.data.gov.bc.ca/",
        attribution:
          "Contains information licensed under the Open Government Licence – British Columbia.",
      },
    };
    const html = await streamed(
      <AreasTable
        areas={[area("a1", "Mesa Lakes"), area("a2", "Revelstoke")]}
        glances={{ a1: ok(), a2: ok({ ...glance, snowpack: bc }) }}
      />,
    );
    const cells = html.match(/<td role="cell" class="col-snowpack">.*?<\/td>/g) ?? [];
    expect(cells).toHaveLength(2);
    for (const cell of cells) expect(cell).not.toContain("danger");
    // The credit lists what has loaded, so it is drawn from the loaded rows.
    const credit = renderToStaticMarkup(
      <SnowpackCredit
        rows={[
          { area: area("a1", "Mesa Lakes"), result: { ok: true, glance } },
          {
            area: area("a2", "Revelstoke"),
            result: { ok: true, glance: { ...glance, snowpack: bc } },
          },
          {
            area: area("a3", "Skyway"),
            result: { ok: true, glance: { ...glance, snowpack: null } },
          },
        ]}
      />,
    );
    expect(plain(credit)).toBe(
      "Snowpack from USDA NRCS SNOTEL and Province of British Columbia. Contains information licensed under the Open Government Licence – British Columbia.",
    );
    expect(credit).toContain('href="https://catalogue.data.gov.bc.ca/"');
  });

  it.each([
    [true, "Avalanche warning"],
    [false, null],
  ])("GivenAnExpiredForecast_WhenItsWarningIs_%s_ThenTheRowSays_%s", async (warning, words) => {
    const expired = {
      ...glance.avalanche,
      status: "expired" as const,
      issuedDate: "2026-12-28",
      today: null,
      tomorrow: null,
    };
    const html = await streamed(
      <AreasTable
        areas={[area("a1", "Mesa Lakes")]}
        glances={{ a1: ok({ ...glance, avalanche: { ...expired, warning } }) }}
      />,
    );
    expect(html.match(/<strong class="glance-warning">([^<]*)/)?.[1] ?? null).toBe(words);
    expect(plain(html)).toContain("No new avalanche forecast since Mon, Dec 28.");
    expect(plain(html)).not.toMatch(/expired/i);
    expect(html).not.toContain("danger-swatch-");
  });
});

describe("the Weather and Wind columns (MEDI-641)", () => {
  const render = (g: ApiGlance) =>
    renderToStaticMarkup(
      <AreasTable
        areas={[area("a1", "Mesa Lakes")]}
        glances={{ a1: { ok: true, glance: g } }}
        allOpen
      />,
    );
  /** Each cell of a group in the first row: what shows and, where it differs, what is heard. */
  const cells = (html: string, group: string) => {
    const first = /<tbody[^>]*><tr.*?<\/tr>/.exec(html)![0];
    return [...first.matchAll(new RegExp(`<td role="cell" class="col-${group}">(.*?)</td>`, "g"))];
  };
  const shown = (cell: string) =>
    plain(cell.replace(/<span class="visually-hidden">.*?<\/span>/g, "|"));

  it("GivenThreeDays_WhenRendered_ThenAWeatherCellForEachAndOneFreezingLevel", () => {
    expect(cells(render(glance), "weather").map((m) => shown(m[1]!))).toEqual([
      "Partly cloudy21° / 9°|high likely 19–23°|",
      "Partly cloudy25° / 13°|high likely 23–27°|",
      "Partly cloudy28° / 16°|high likely 26–30°|",
      "9,400 ftlikely 9,000–9,800|",
    ]);
  });

  it("GivenThreeDays_WhenRendered_ThenAWindCellForEach", () => {
    expect(cells(render(glance), "wind").map((m) => shown(m[1]!))).toEqual([
      "gusts 32 mph W, 2 PM|likely 26–38|wind 12 mph",
      "gusts 41 mph W, 2 PM|likely 35–47|wind 12 mph",
      "gusts 18 mph W, 2 PM|likely 12–24|wind 12 mph",
    ]);
  });

  it("GivenARange_WhenRead_ThenTheScreenReaderHearsWordsAndNotTheMarks", () => {
    const [cell] = cells(render(glance), "weather")[0]!.slice(1);
    expect(cell).toContain('<span class="visually-hidden">high likely 19 to 23°F</span>');
    expect(cell).toMatch(/<span aria-hidden="true"><span class="cell-part">high likely/);
  });

  it("GivenARowHasLoaded_WhenRendered_ThenTheThirdDayIsNamedByItsWeekday", () => {
    const heads = [...render(glance).matchAll(/<th scope="col"[^>]*>(.*?)<\/th>/g)].map(
      (m) => m[1]!,
    );
    expect(heads.filter((h) => h.includes("heading-group")).map(plain)).toEqual([
      "Weather Today",
      "Weather Tomorrow",
      "Weather Fri",
      "Wind Today",
      "Wind Tomorrow",
      "Wind Fri",
    ]);
  });

  it("GivenAMissingValue_WhenRendered_ThenADashWithWordsAndTheOtherCellsKeepTheirs", () => {
    const [today, tomorrow, third] = days;
    const html = render({
      ...glance,
      weather: {
        ...glance.weather,
        days: [
          { ...today!, highF: null, lowF: null, sky: null },
          { ...tomorrow!, gust: null },
          third!,
        ],
      },
    });
    const weather = cells(html, "weather").map((m) => m[1]!);
    expect(shown(weather[0]!)).toBe("–|");
    expect(weather[0]).toContain('<span class="visually-hidden">no data</span>');
    expect(shown(weather[1]!)).toContain("25° / 13°");
    const wind = cells(html, "wind").map((m) => shown(m[1]!));
    expect(wind[0]).toContain("gusts 32 mph");
    expect(wind[1]).toBe("–|wind 12 mph");
    expect(plain(html)).toContain("likely 6–14″");
  });

  it("GivenAnyDay_WhenRendered_ThenNoDangerColourInAWeatherOrWindCell", () => {
    const html = render(glance);
    const both = [...cells(html, "weather"), ...cells(html, "wind")];
    expect(both).toHaveLength(7);
    for (const [cell] of both) expect(cell).not.toContain("danger");
  });

  it("GivenAnotherElevation_WhenRendered_ThenItsWeatherIsADashAndItsWindAndFreezingLevelTheSame", () => {
    const rows = render(three).match(/<tr role="row" class="area-elevation">.*?<\/tr>/g)!;
    const text = (group: string) =>
      [...rows[0]!.matchAll(new RegExp(`class="col-${group}">(.*?)</td>`, "g"))].map((m) =>
        shown(m[1]!),
      );
    expect(text("weather")).toEqual(["–|", "–|", "–|", "same"]);
    expect(text("wind")).toEqual(["same", "same", "same"]);
    expect(rows[0]).toContain("not worked out for this elevation");
  });
});

describe("SavedAreas with the table", () => {
  it("GivenAreas_WhenRendered_ThenTheTableRowsHaveNoRenameOrDeleteButtons", async () => {
    const html = await streamed(
      <SavedAreas
        result={{ ok: true, areas: [area("a1", "Mesa Lakes")] }}
        glances={{ a1: ok() }}
      />,
    );
    const table = /<table[^]*<\/table>/.exec(html)?.[0] ?? "";
    expect(table).toContain("Mesa Lakes");
    expect(table).not.toMatch(/Rename|Delete/);
    // Nor does the rest of the page: they are on each area's forecast page (MEDI-317).
    expect(html).not.toContain("<details");
    expect(plain(html)).not.toMatch(/Rename or delete/);
  });

  it("GivenNoAreas_WhenRendered_ThenNoTable", () => {
    const html = renderToStaticMarkup(<SavedAreas result={{ ok: true, areas: [] }} />);
    expect(html).not.toContain("<table");
  });
});

describe("the table and the map's pins (MEDI-322)", () => {
  const two = [area("a1", "Mesa Lakes"), area("a2", "Skyway")];
  const rows = (html: string) => html.match(/<tr(?: [^>]*)?>/g) ?? [];

  it("GivenAChosenArea_WhenRendered_ThenOnlyItsRowIsMarked", async () => {
    const html = await streamed(
      <AreaChoiceProvider first={{ id: "a2", by: "map" }}>
        <AreasTable areas={two} glances={{ a1: ok(), a2: ok() }} />
      </AreaChoiceProvider>,
    );
    expect(rows(html).filter((row) => row.includes('aria-current="true"'))).toHaveLength(1);
    expect(html).toMatch(/<tr role="row" aria-current="true"><th scope="row"[^>]*>.*?Skyway/);
  });

  it("GivenNoChoiceYet_WhenRendered_ThenNoRowIsMarkedAndEachHasAShowOnMapButton", async () => {
    const html = await streamed(<AreasTable areas={two} glances={{ a1: ok(), a2: ok() }} />);
    expect(html).not.toContain("aria-current");
    const buttons = html.match(/<button type="button" class="show-on-map">.*?<\/button>/g) ?? [];
    expect(buttons.map(plain)).toEqual(["Show Mesa Lakes on map", "Show Skyway on map"]);
  });

  it("GivenEveryGlanceIsAlreadyHere_WhenRendered_ThenTheRowsNeedNoScriptToShow", () => {
    // /areas-table waits for the glances on the server, so a plain render holds every number.
    const html = renderToStaticMarkup(
      <AreasTable areas={two} glances={{ a1: { ok: true, glance }, a2: { ok: false } }} />,
    );
    expect(plain(html)).toContain("likely 6–14″");
    expect(plain(html)).toContain("gets the most snow over 7 days");
    expect(html).toContain('<tr role="row" class="area-failed">');
    expect(html).not.toContain("skeleton");
  });

  it("GivenThePage_WhenRendered_ThenTheMapComesBeforeTheTableInTheSameGrid", async () => {
    const html = await streamed(
      <AreasView
        result={{ ok: true, areas: two }}
        glances={{ a1: ok(), a2: ok() }}
        fetchedAt={FETCHED}
        map={<p>the map</p>}
      />,
    );
    expect(html).toMatch(
      /<div class="areas-columns"><div class="areas-map-column"><p>the map<\/p><\/div><div class="areas-list">.*<table/,
    );
  });

  it("GivenAWideOrNarrowScreen_WhenStyled_ThenTheMapIsStickyBesideTheTableOr320PxTallAboveIt", () => {
    const css = readFileSync(join(__dirname, "..", "globals.css"), "utf8");
    const wide = [...css.matchAll(/@media \(min-width: 1001px\) \{([^]*?)\n\}/g)]
      .map((m) => m[1])
      .join("");
    expect(wide).toMatch(
      /\.areas-columns \{\s*display: grid;\s*grid-template-columns: 420px minmax\(0, 1fr\);/,
    );
    expect(wide).toMatch(/\.areas-columns > \.areas-map-column \{\s*position: sticky;/);
    expect(css).toMatch(/\n\.map-frame,\n\.map-frame-loading \{[^}]*height: 320px;/);
  });
});

describe("an area's other elevations as rows (MEDI-637)", () => {
  const areas = [area("a1", "Mesa Lakes"), area("a2", "Skyway")];
  const glances = { a1: { ok: true, glance: three }, a2: { ok: true, glance } } as const;
  const rowsOf = (html: string) =>
    [...html.matchAll(/<tr [^>]*>.*?<\/tr>/g)].map((m) => m[0]).slice(1);

  it("GivenAnAreaWithTwoMore_WhenRendered_ThenItsButtonIsClosedAndTheOtherAreaHasNone", () => {
    const html = renderToStaticMarkup(<AreasTable areas={areas} glances={glances} />);
    const buttons = html.match(/<button[^>]*aria-expanded[^]*?<\/button>/g) ?? [];
    expect(buttons).toHaveLength(1);
    expect(buttons[0]).toContain('aria-expanded="false"');
    expect(buttons[0]).toMatch(/<\/span>2 more elevations<\/button>$/);
    expect(rowsOf(html)).toHaveLength(2);
    // The main row is the area's own elevation, not a span.
    expect(plain(rowsOf(html)[0]!)).toContain("likely 6–14″");
  });

  it("GivenTheRowsAreOpen_WhenRendered_ThenEachSitsUnderItsAreaWithACellUnderEveryColumn", () => {
    const html = renderToStaticMarkup(<AreasTable areas={areas} glances={glances} allOpen />);
    const rows = rowsOf(html);
    expect(rows.map((r) => r.includes("area-elevation"))).toEqual([false, true, true, false]);
    const classes = (row: string) =>
      [...row.matchAll(/<t[hd][^>]*class="(\S+)"/g)].map((m) => m[1]);
    expect(classes(rows[1]!)).toEqual(classes(rows[0]!));
    const cells = [...rows[1]!.matchAll(/<td[^>]*>(.*?)<\/td>/g)].map((m) => plain(m[1]!));
    expect(cells.slice(0, 4)).toEqual(["same", "same", "same", "same"]);
    expect(cells[4]).toContain("3″");
    expect(cells[5]).toBe("–");
    expect(cells[6]).toContain("20″");
    expect(cells[7]).toBe("31″31 incheslikely 22–41″22 to 41 inches2 models");
    // The other elevation has no 14-day period.
    const lower = [...rows[2]!.matchAll(/<td[^>]*>(.*?)<\/td>/g)].map((m) => plain(m[1]!));
    expect(lower[7]).toBe("–");
    expect(rows[1]).not.toMatch(/danger-|good-snow|<button/);
    // The page for browsers without JavaScript opens every row, so there is nothing to press.
    expect(html).not.toContain("aria-expanded");
  });

  it("GivenASubRow_WhenRead_ThenItsHeaderNamesTheAreaAndTheElevation", () => {
    const html = renderToStaticMarkup(<AreasTable areas={areas} glances={glances} allOpen />);
    const headers = rowsOf(html)
      .filter((r) => r.includes("area-elevation"))
      .map((r) => plain(/<th scope="row"[^>]*>(.*?)<\/th>/.exec(r)?.[1] ?? ""));
    expect(headers).toEqual(["Mesa Lakes, Ski line, 12,500 ft", "Mesa Lakes, 9,500 ft"]);
  });

  it("GivenADefaultElevation_WhenRendered_ThenItIsTheMainRowAndTheOthersAreSubRows", () => {
    const [pass, line, low] = three.elevations!;
    const marked: ApiGlance = {
      ...three,
      weather: { ...three.weather, next7d: line!.next7d },
      elevations: [pass!, { ...line!, default: true }, low!],
    };
    const html = renderToStaticMarkup(
      <AreasTable areas={[areas[0]!]} glances={{ a1: { ok: true, glance: marked } }} allOpen />,
    );
    const rows = rowsOf(html).map(plain);
    expect(rows).toHaveLength(3);
    expect(rows[0]).toContain("Ski line, 12,500 ft, CAIC");
    expect(rows[0]).toContain("likely 14–28″");
    expect(rows[1]).toContain("Mesa Lakes, Pass, 10,318 ft");
    expect(rows[1]).toContain("likely 6–14″");
    expect(rows[2]).toContain("Mesa Lakes, 9,500 ft");
  });

  it("GivenABiggerSubRow_WhenRendered_ThenTheMainRowsBarIsOnTheSameScaleOpenOrClosed", () => {
    for (const allOpen of [true, false]) {
      const html = renderToStaticMarkup(
        <AreasTable areas={areas} glances={glances} allOpen={allOpen} />,
      );
      // 14″ of the 28″ the higher elevation may get: the bar ends half way.
      expect(rowsOf(html)[0]).toMatch(/style="left:22\.8\d*%;width:27\.1\d*%"/);
    }
  });

  it("GivenTheGlanceIsLoadingOrFailed_WhenRendered_ThenTheSavedElevationNoButtonAndNoSubRows", () => {
    const saved = { ...areas[0]!, elevations: three.elevations! };
    for (const result of [never(), { ok: false } as const]) {
      const html = renderToStaticMarkup(<AreasTable areas={[saved]} glances={{ a1: result }} />);
      expect(plain(html)).toContain("Pass, 10,318 ft");
      expect(html).not.toContain("aria-expanded");
      expect(html).not.toContain("area-elevation");
    }
  });
});

describe("the column groups by the table's width", () => {
  const css = readFileSync(join(__dirname, "..", "globals.css"), "utf8");
  const container = (query: string) =>
    css.split(`@container (${query}) {`)[1]?.split("\n}")[0] ?? "";

  it("GivenAnyWidth_WhenStyled_ThenTheButtonsShowAndChooseTheGroup", () => {
    expect(css).toMatch(/\n\.areas-groups \{\s*display: flex;/);
    for (const group of ["snow", "weather", "wind"]) {
      expect(css).toContain(`\n.areas-table:not([data-group="${group}"]) .col-${group},`);
    }
  });

  it("GivenANarrowTable_WhenStyled_ThenTheDangerIsUnderTheNameOrInTheSafetyGroupNeverBoth", () => {
    const narrow = container("max-width: 1040px");
    const notSafety = '.areas-table:not([data-group="safety"])';
    expect(narrow).toMatch(/\.area-danger \{\s*display: grid;/);
    expect(narrow).toContain(`${notSafety} .area-danger {`);
    expect(narrow).toContain(`${notSafety} .col-safety,`);
    expect(narrow).toContain('.areas-table:not([data-group="snowpack"]) .col-snowpack {');
    expect(css).toMatch(/\n\.area-danger \{\s*display: none;/);
  });

  it("GivenAnyWidth_WhenStyled_ThenRecentSlidesShowsOnlyWithSafetyChosen", () => {
    expect(css).toContain('\n.areas-table:not([data-group="safety"]) .col-slides,');
    expect(container("max-width: 728px")).toMatch(
      /\[data-group="safety"\] tr \{\s*grid-template-columns: minmax\(0, 2fr\) minmax\(0, 1fr\);/,
    );
  });

  it("GivenAPhone_WhenStyled_ThenTheAreaSpansTheRowOverColumnsThatShareTheWidth", () => {
    const phone = container("max-width: 728px");
    expect(phone).toMatch(
      /\.areas-table tr \{[^}]*grid-template-columns: repeat\(5, minmax\(0, 1fr\)\);/,
    );
    expect(phone).toMatch(/:is\(\.col-area, td\[colspan\]\) \{\s*grid-column: 1 \/ -1;/);
  });

  // MEDI-990: a wrap that may scroll is what the headings would stick to, not the page.
  it("GivenAPhone_WhenStyled_ThenTheHeadingsStickToThePageOverAnOpaqueGround", () => {
    const phone = container("max-width: 728px");
    expect(phone).toMatch(/\.areas-table-wrap \{\s*overflow: visible;/);
    expect(phone).toMatch(
      /\.areas-table thead \{\s*position: sticky;\s*top: calc\(env\(safe-area-inset-top\) - 44px\);\s*z-index: 2;[^}]*background: var\(--ground\);/,
    );
    // "Area" pinned above the screen would take keyboard focus unseen.
    expect(phone).toMatch(
      /\.areas-table thead:has\(\.col-area :focus-visible\) \{\s*top: env\(safe-area-inset-top\);/,
    );
    // A wider table keeps its own scroll box and headings that scroll away.
    expect(css).toMatch(/\n\.areas-table-wrap \{[^}]*overflow-x: auto;/);
    expect(css.match(/\.areas-table thead \{\s*position: sticky;/g)).toHaveLength(1);
  });

  it("GivenNoJavaScript_WhenStyled_ThenTheHeadingsScrollAwayAndTheWrapScrollsAsBefore", () => {
    const plainPage = css.split("@media (scripting: none) {\n  .show-on-map,")[1]!.split("\n}")[0];
    expect(plainPage).toMatch(/\.areas-table-wrap \{\s*overflow-x: auto;/);
    expect(plainPage).toMatch(/\.areas-table thead \{\s*position: static;/);
  });

  // MEDI-614: a line that may wrap lets the table narrow the column until the rating drops.
  it("GivenARatedDay_WhenStyled_ThenItsLabelAndRatingNeverWrapApart", () => {
    // The forecast page's .danger-day is a grid that stacks its parts. The table must not use it.
    const source = readFileSync(new URL("./areas-table.tsx", import.meta.url), "utf8");
    expect(source).not.toMatch(/className="danger-day"/);
    expect(css).toMatch(/\n\.danger-line \{[^}]*display: flex;[^}]*white-space: nowrap;/);
    // The page is wide enough for every column.
    expect(css).toMatch(/main\.areas \{[^}]*max-width: 76rem;/);
  });

  // MEDI-614: with the wider danger column, every column fits only with tighter cells.
  it("GivenTheSnowColumns_WhenStyled_ThenTheirSidesAreTighterAtEveryWidth", () => {
    expect(css).toMatch(/\n\.areas-table \.col-snow \{\s*padding-inline: var\(--space-1\);/);
  });

  it("GivenAWideTable_WhenStyled_ThenTheCellsSidesAreTighter", () => {
    expect(container("min-width: 1041px")).toMatch(
      /\.areas-table th,\s*\.areas-table td \{\s*padding-inline: var\(--space-1\);/,
    );
  });
});

// The forecast's band names once shared ".danger-band" with the row's strip, and each was placed 6 px
// wide at the page's left edge, one letter a line (MEDI-739).
describe("the row's danger strip has its own class", () => {
  const css = readFileSync(join(__dirname, "..", "globals.css"), "utf8").replace(
    /\/\*[^]*?\*\//g,
    "",
  );
  /** The bodies of the rules whose selector names the class, in or out of a media query. */
  const rules = (name: string) =>
    [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)]
      .filter(([, selector]) => new RegExp(`\\.${name}(?![\\w-])`).test(selector!))
      .map(([, , body]) => body!);

  // The forecast's names now have ".danger-band-name"; ".danger-band" stays free of the strip.
  it.each(["danger-band", "danger-band-name"])(
    "GivenTheStylesheet_WhenRead_ThenTheClassHasOneRuleAtMostAndIsNotAbsolute: %s",
    (name) => {
      expect(rules(name).length).toBeLessThanOrEqual(1);
      expect(rules(name).join()).not.toMatch(/position:\s*(absolute|fixed)/);
    },
  );

  it("GivenARatedRow_WhenRendered_ThenItsStripHasItsOwnClassOnTheLeadingEdge", async () => {
    const html = await streamed(
      <AreasTable
        areas={[area("a1", "Mesa Lakes")]}
        glances={{ a1: ok({ ...glance, rowDanger: 4 }) }}
      />,
    );
    expect(html).not.toMatch(/class="([^"]* )?danger-band[ "]/);
    expect(html).toContain('<span class="row-danger-band danger-swatch-4" aria-hidden="true"');
    const [strip, ...more] = rules("row-danger-band");
    expect(more).toEqual([]);
    expect(strip).toMatch(/position: absolute;[^}]*left: 0;\s*width: 6px;/);
  });
});

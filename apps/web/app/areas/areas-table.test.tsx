import { readFileSync } from "node:fs";
import { join } from "node:path";
import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { prerender } from "react-dom/static";
import { describe, expect, it, vi } from "vitest";
import { AreaChoiceProvider } from "./area-choice";
import type { ApiArea } from "./areas";
import { AreasTable, SnowpackCredit } from "./areas-table";
import { AreasView, SavedAreas } from "./areas-view";
import type { ApiGlance, GlanceResult } from "./glance";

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
    next24h: { low: 1, high: 3, models: 5 },
    next3d: { low: 2, high: 6, models: 5 },
    next7d: { low: 6, high: 14, models: 5 },
    freezingToday: { lowFt: 8240, highFt: 10360, models: 6 },
    freezingTomorrow: { lowFt: 6900, highFt: 8100, models: 6 },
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
};

const ok = (g: ApiGlance = glance): Promise<GlanceResult> =>
  Promise.resolve({ ok: true, glance: g });
const never = () => new Promise<GlanceResult>(() => {});

const streamed = async (node: ReactNode) => {
  const { prelude } = await prerender(node);
  return new Response(prelude).text();
};

describe("AreasTable", () => {
  it("GivenSavedAreas_WhenRendered_ThenOneTableWithTheEightColumnsInOrder", async () => {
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
      "Last 24 h",
      "Snowpack",
      "Next 24 h",
      "3 days",
      "7 days",
      "Freezing level",
    ]);
  });

  it("GivenNoChosenSort_WhenRendered_ThenEveryHeaderIsAButtonAndAreaCarriesAriaSortAscending", async () => {
    const html = await streamed(
      <AreasTable areas={[area("a1", "Mesa Lakes")]} glances={{ a1: ok() }} />,
    );
    expect(html.split('<button type="button" class="sort-button">').length - 1).toBe(8);
    expect(html.match(/aria-sort="[^"]*"/g)).toEqual(['aria-sort="ascending"']);
    expect(html).toMatch(
      /<th scope="col" class="col-area" aria-sort="ascending"><button[^>]*>Area/,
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
      "1.0–3.0″",
      "2.0–6.0″",
      "6.0–14.0″",
      "124% of normal",
      "11.8″ water",
      "Red Mountain Pass, 0.5 mi",
      "Today 8,200–10,400 ft",
      "Tomorrow 6,900–8,100 ft",
      "Crosses this area today",
    ]) {
      expect(text).toContain(part);
    }
    // Wind and temperature are on each area's own page, not here.
    expect(text).not.toMatch(/mph|High 24°/);
  });

  it("GivenAnEveningForecastThatStartsTomorrow_WhenRendered_ThenNoRatingTodayTomorrowsDangerAndTheProblems", async () => {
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
    const cell = plain(/<td class="col-safety">(.*?)<\/td>/.exec(html)?.[1] ?? "");
    expect(cell).toBe("Today No ratingTomorrow 4 HighPersistent Slab, Wind Slab");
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
    expect(html.split('<tr class="area-loading">').length - 1).toBe(2);
    // Seven placeholder cells a row, each with the cell's three-line box.
    expect(html.split('class="cell-lines skeletons"').length - 1).toBe(14);
    // The names show while the numbers load, and the lead sentence keeps its space.
    expect(plain(html)).toContain("Mesa Lakes");
    expect(html).toContain("areas-sentence skeletons");
  });

  it("GivenAnAreaWithNoGlanceComing_WhenRendered_ThenItsRowSaysItDidntLoadAndNothingWaitsOnIt", () => {
    const html = renderToStaticMarkup(
      <AreasTable areas={[area("a1", "Mesa Lakes")]} glances={{}} />,
    );
    expect(html).toContain('<tr class="area-failed">');
    expect(html).not.toContain("skeletons");
  });

  it("GivenOneAreaFailsAndAnotherLoads_WhenRendered_ThenTheFailedRowsCellsSaySoAndTheOtherFillsIn", async () => {
    const html = await streamed(
      <AreasTable
        areas={[area("a1", "Mesa Lakes"), area("a2", "Skyway")]}
        glances={{ a1: Promise.resolve({ ok: false }), a2: ok() }}
      />,
    );
    const failed = /<tr class="area-failed">.*?<\/tr>/.exec(html)?.[0] ?? "";
    expect(plain(failed)).toContain("Mesa Lakes");
    expect(failed.split("Didn&#x27;t load").length - 1).toBe(7);
    expect(plain(html)).toContain("6.0–14.0″");
  });

  it("GivenTheTable_WhenRendered_ThenTheColumnButtonsAreThereAndSnowIsChosen", async () => {
    const html = await streamed(
      <AreasTable areas={[area("a1", "Mesa Lakes")]} glances={{ a1: ok() }} />,
    );
    expect(html).toContain('role="group" aria-label="Columns to show"');
    expect(html).toContain('<button type="button" aria-pressed="true">Snow</button>');
    expect(html).toContain('<button type="button" aria-pressed="false">Safety</button>');
    expect(html).toContain('<button type="button" aria-pressed="false">Freezing level</button>');
    expect(html).toContain('<button type="button" aria-pressed="false">Snowpack</button>');
    expect(html).toContain('<table class="areas-table" data-group="snow">');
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

  it("GivenNoSnowpackOrAnOlderApiWithout_WhenRendered_ThenADashAndTheRowStillLoads", async () => {
    const older: ApiGlance = { ...glance };
    delete older.snowpack;
    for (const g of [{ ...glance, snowpack: null }, older]) {
      const html = await streamed(
        <AreasTable areas={[area("a1", "Mesa Lakes")]} glances={{ a1: ok(g) }} />,
      );
      const cell = /<td class="col-snowpack">(.*?)<\/td>/.exec(html)?.[1] ?? "";
      expect(plain(cell)).toBe("–");
      expect(plain(html)).toContain("Today 3 Considerable");
      expect(plain(html)).toContain("6.0–14.0″");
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
    const cells = html.match(/<td class="col-snowpack">.*?<\/td>/g) ?? [];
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
    expect(html).toMatch(/<tr aria-current="true"><th scope="row"[^>]*>.*?Skyway/);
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
    expect(plain(html)).toContain("6.0–14.0″");
    expect(plain(html)).toContain("gets the most snow over 7 days");
    expect(html).toContain('<tr class="area-failed">');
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

describe("table where eight columns don't fit", () => {
  const css = readFileSync(join(__dirname, "..", "globals.css"), "utf8");
  it("GivenANarrowTable_WhenStyled_ThenTheColumnButtonsShowAndOnlyTheChosenGroupDoes", () => {
    const narrow = /@container \(max-width: \d+px\) \{([^]*?)\n\}/.exec(css)?.[1] ?? "";
    expect(narrow).toMatch(/\.areas-groups \{\s*display: flex;/);
    for (const group of ["snow", "safety", "freezing", "snowpack"]) {
      expect(narrow).toContain(`.areas-table:not([data-group="${group}"]) .col-${group}`);
    }
    expect(css).toMatch(/\.areas-groups \{\s*display: none;/);
  });

  it("GivenARatedDay_WhenDrawn_ThenTheDayItsMarkAndItsRatingShareOneLine", () => {
    // The forecast page's .danger-day is a grid that stacks its parts. The table must not use it.
    const source = readFileSync(new URL("./areas-table.tsx", import.meta.url), "utf8");
    expect(source).not.toMatch(/className="danger-day"/);
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(css).toMatch(/\.danger-line \{[^}]*display: flex;/);
    expect(css).toMatch(/\.danger-rating \{[^}]*white-space: nowrap;/);
    // The page is wide enough for eight columns, and numbers stay whole.
    expect(css).toMatch(/main\.areas \{[^}]*max-width: 76rem;/);
    expect(css).toMatch(/\.areas-table \.freezing-feet \{[^}]*white-space: nowrap;/);
  });

  // MEDI-614: a line that may wrap lets the table narrow the column until the rating drops.
  it("GivenTheDangerColumn_WhenStyled_ThenADaysLabelAndRatingNeverWrapApart", () => {
    const rule =
      /\n\.areas-table td\.col-safety \.danger-line:not\(\.danger-line-words\) \{([^}]*)\}/.exec(
        css,
      )?.[1] ?? "";
    expect(rule).toContain("flex-wrap: nowrap;");
    expect(rule).toContain("white-space: nowrap;");
  });

  // MEDI-614: with the wider danger column, eight columns fit only with tighter cells.
  it("GivenAllEightColumns_WhenStyled_ThenTheCellsSidesAreTighter", () => {
    expect(css).toMatch(
      /@container \(min-width: 1041px\) \{\s*\.areas-table th,\s*\.areas-table td \{\s*padding-inline: var\(--space-1\);/,
    );
  });
});

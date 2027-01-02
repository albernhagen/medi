import { describe, expect, it } from "vitest";
import type { ApiArea } from "./areas";
import {
  areaFacts,
  bandLevel,
  COLUMN_GROUPS,
  columnLabel,
  columnOf,
  COLUMNS,
  dayCell,
  DEFAULT_SORT,
  freezingLines,
  goodSnowReason,
  GROUP_LABELS,
  leadSentence,
  mainSnowCell,
  measuredSnowText,
  moreElevationsText,
  nextSort,
  OPEN_STORAGE_KEY,
  otherElevations,
  pinSnowText,
  readOpenAreas,
  readSort,
  recentSlidesHelp,
  recentSlidesLines,
  recentSlidesSources,
  snowCell,
  snowpackCell,
  snowpackSources,
  sortedByText,
  sortRows,
  SORT_STORAGE_KEY,
  subRows,
  toggleOpen,
  weatherLines,
  weekScale,
  windLines,
  writeOpenAreas,
  writeSort,
  type CellLine,
  type CompareRow,
  type TableStore,
} from "./compare";
import type {
  ApiGlance,
  ApiGlanceAvalanche,
  ApiGlanceAvalanches,
  ApiGlanceDay,
  ApiGlanceSnowpack,
  ApiGlanceWeather,
  ApiLikelyRange,
  ApiSnowRange,
} from "./glance";

const area = (id: string, name: string): ApiArea => ({
  id,
  name,
  latitude: 39.1,
  longitude: -107.6,
  placeName: "",
  createdAt: "2026-12-26T09:00:00Z",
});

/** A window with an average, and a likely range unless it is left out. */
const snow = (average: number, low?: number, high?: number): ApiSnowRange => ({
  average,
  likely: low === undefined || high === undefined ? null : { low, high },
  modelsSplit: false,
});

function glance(
  weather: Partial<ApiGlanceWeather> = {},
  avalanche: Partial<ApiGlanceAvalanche> = {},
  more: Partial<ApiGlance> = {},
): ApiGlance {
  return {
    elevationFeet: 10318,
    station: null,
    ...more,
    weather: {
      status: "ok",
      snow: null,
      noSnow: false,
      modelsDisagree: false,
      gustMph: null,
      next24h: null,
      next3d: null,
      next7d: null,
      days: [],
      ...weather,
    },
    avalanche: {
      status: "rated",
      level: 3,
      day: "today",
      dayName: "",
      center: "Colorado Avalanche Information Center",
      warning: false,
      centerShortName: "CAIC",
      today: null,
      tomorrow: null,
      problems: [],
      issuedDate: "",
      ...avalanche,
    },
  };
}

const row = (name: string, g: ApiGlance | null | "failed"): CompareRow => ({
  area: area(name.toLowerCase(), name),
  result: g === null ? null : g === "failed" ? { ok: false } : { ok: true, glance: g },
});

const names = (rows: CompareRow[]) => rows.map((r) => r.area.name);

describe("sortRows", () => {
  const rows = [
    row("Mesa", glance({ next24h: snow(1), next7d: snow(4, 2, 30) })),
    row("Skyway", glance({ next24h: snow(2), next7d: snow(8, 4, 12) })),
    row("Loading", null),
    row("Broken", "failed"),
    row("Aspen", glance({ next24h: null, next7d: snow(3, 1, 6) })),
  ];

  it("GivenNoChoice_WhenSorted_ThenByNameAToZWhateverHasLoaded", () => {
    expect(DEFAULT_SORT).toEqual({ key: "area", direction: "ascending" });
    expect(names(sortRows(rows, DEFAULT_SORT))).toEqual([
      "Aspen",
      "Broken",
      "Loading",
      "Mesa",
      "Skyway",
    ]);
  });

  it("GivenThe7DayColumn_WhenSorted_ThenHighestAverageFirstWithLoadingAndFailedRowsLast", () => {
    expect(names(sortRows(rows, { key: "next7d", direction: "descending" }))).toEqual([
      "Skyway",
      "Mesa",
      "Aspen",
      "Loading",
      "Broken",
    ]);
  });

  it("GivenAscending_WhenSorted_ThenRowsWithNoValueStayLast", () => {
    expect(names(sortRows(rows, { key: "next24h", direction: "ascending" }))).toEqual([
      "Mesa",
      "Skyway",
      "Loading",
      "Broken",
      "Aspen",
    ]);
  });

  it("GivenTheAreaColumn_WhenSorted_ThenByNameIgnoringCase", () => {
    const named = [row("skyway", null), row("Aspen", null), row("Mesa", null)];
    expect(names(sortRows(named, { key: "area", direction: "ascending" }))).toEqual([
      "Aspen",
      "Mesa",
      "skyway",
    ]);
    expect(names(sortRows(named, { key: "area", direction: "descending" }))).toEqual([
      "skyway",
      "Mesa",
      "Aspen",
    ]);
  });

  it("GivenDanger_WhenSorted_ThenTodaysHighestBandFirstThenTomorrows", () => {
    const danger = [
      row("Two", glance({}, { today: { above: 2, near: 2, below: 1 } })),
      row(
        "ThreeThenTwo",
        glance(
          {},
          {
            today: { above: 3, near: 2, below: 1 },
            tomorrow: { above: 2, near: null, below: null },
          },
        ),
      ),
      row(
        "ThreeThenFour",
        glance(
          {},
          { today: { above: 1, near: 3, below: null }, tomorrow: { above: 4, near: 3, below: 2 } },
        ),
      ),
      row("Unrated", glance({}, { status: "expired", today: null })),
    ];
    expect(names(sortRows(danger, { key: "danger", direction: "descending" }))).toEqual([
      "ThreeThenFour",
      "ThreeThenTwo",
      "Two",
      "Unrated",
    ]);
  });

  it("GivenAnEveningForecastWithNoRatingToday_WhenSortedByDanger_ThenTomorrowsRatingCounts", () => {
    const danger = [
      row("Unrated", glance({}, { status: "expired", today: null, tomorrow: null })),
      row("ThreeToday", glance({}, { today: { above: 3, near: 2, below: 1 }, tomorrow: null })),
      row(
        "FourTomorrow",
        glance({}, { day: "tomorrow", today: null, tomorrow: { above: 4, near: 3, below: null } }),
      ),
    ];
    expect(names(sortRows(danger, { key: "danger", direction: "descending" }))).toEqual([
      "FourTomorrow",
      "ThreeToday",
      "Unrated",
    ]);
  });

  it("GivenTheDailyLimit_WhenSortedBySnow_ThenThoseRowsHaveNoValue", () => {
    const limited = [
      row("Limited", glance({ status: "daily_limit", next7d: snow(14, 9, 20) })),
      row("Mesa", glance({ next7d: snow(0.5, 0, 1) })),
    ];
    expect(names(sortRows(limited, { key: "next7d", direction: "descending" }))).toEqual([
      "Mesa",
      "Limited",
    ]);
  });

  it("GivenMeasuredSnow_WhenSortedByLast24Hours_ThenTheStationsNewSnow", () => {
    const station = (inches: number | null) => ({
      station: {
        name: "Mesa Lakes",
        distanceMiles: 2,
        date: "2026-12-30",
        newSnow24hInches: inches,
        depthInches: 30,
      },
    });
    const measured = [
      row("None", glance({}, {}, station(null))),
      row("Some", glance({}, {}, station(3))),
      row("More", glance({}, {}, station(7))),
    ];
    expect(names(sortRows(measured, { key: "last24h", direction: "descending" }))).toEqual([
      "More",
      "Some",
      "None",
    ]);
  });
});

describe("the Snowpack column (MEDI-475)", () => {
  const snowpack = (percent: number | null, more: Partial<ApiGlanceSnowpack> = {}) => ({
    snowpack: {
      percentOfNormal: percent,
      percentReason: percent === null ? "too_early" : null,
      waterInches: 11.8,
      normalInches: 9.5,
      percentOfPeak: 47,
      date: "2026-12-29",
      stationName: "Red Mountain Pass",
      distanceMiles: 0.5,
      source: { name: "USDA NRCS SNOTEL", url: "https://wcc.sc.egov.usda.gov/", attribution: "" },
      ...more,
    },
  });
  const rows = [
    row("Low", glance({}, {}, snowpack(62))),
    row("Early", glance({}, {}, snowpack(null))),
    row("NoStation", glance({}, {}, { snowpack: null })),
    row("High", glance({}, {}, snowpack(124))),
    row("OlderApi", glance()),
    row("Loading", null),
    row("Mid", glance({}, {}, snowpack(98))),
  ];

  it("GivenTheSnowpackHeader_WhenPressed_ThenHighestPercentFirstAndTurnsRoundOnASecondPress", () => {
    const first = nextSort(DEFAULT_SORT, "snowpack");
    expect(first).toEqual({ key: "snowpack", direction: "descending" });
    expect(names(sortRows(rows, first))).toEqual([
      "High",
      "Mid",
      "Low",
      "Early",
      "NoStation",
      "OlderApi",
      "Loading",
    ]);
    const second = nextSort(first, "snowpack");
    expect(second).toEqual({ key: "snowpack", direction: "ascending" });
    expect(names(sortRows(rows, second))).toEqual([
      "Low",
      "Mid",
      "High",
      "Early",
      "NoStation",
      "OlderApi",
      "Loading",
    ]);
  });

  it("GivenNoChoice_WhenSorted_ThenTheDefaultStaysByNameAToZ", () => {
    expect(DEFAULT_SORT).toEqual({ key: "area", direction: "ascending" });
  });

  it("GivenASnowpack_ThenThePercentTheWaterAndTheStation", () => {
    expect(snowpackCell(glance({}, {}, snowpack(124)))).toEqual({
      percent: "124% of normal",
      compared: true,
      water: "11.8″ water",
      station: "Red Mountain Pass, 0.5 mi",
    });
    expect(snowpackCell(glance({}, {}, snowpack(80, { distanceMiles: 23.46 })))).toMatchObject({
      station: "Red Mountain Pass, 23 mi",
    });
  });

  it("GivenTooEarlyOrNoStation_ThenTheWordsOrNoCell", () => {
    expect(snowpackCell(glance({}, {}, snowpack(null, { waterInches: 0.4 })))).toEqual({
      percent: "Too early to compare",
      compared: false,
      water: "0.4″ water",
      station: "Red Mountain Pass, 0.5 mi",
    });
    // An API before MEDI-816 doesn't say why.
    expect(snowpackCell(glance({}, {}, { snowpack: null }))).toBe("–");
    expect(snowpackCell(glance())).toBe("–");
  });

  it.each([
    ["failed", "Didn't load"],
    ["no_station", "No station within 50 miles"],
  ] as const)("GivenNoSnowpackBecause_%s_ThenTheCellSays_%s", (snowpackStatus, words) => {
    expect(snowpackCell(glance({}, {}, { snowpack: null, snowpackStatus }))).toBe(words);
  });

  it("GivenRowsFromTwoNetworks_ThenEachSourceOnceInOrder", () => {
    const bc = {
      name: "Province of British Columbia",
      url: "https://example.gov.bc.ca/",
      attribution: "OGL-BC",
    };
    const credited = snowpackSources([
      ...rows,
      row("Revelstoke", glance({}, {}, snowpack(70, { source: bc }))),
    ]);
    expect(credited.map((s) => s.name)).toEqual([
      "USDA NRCS SNOTEL",
      "Province of British Columbia",
    ]);
  });
});

describe("the Recent slides column (MEDI-694)", () => {
  const source = { name: "Invented Network", url: "https://example.invalid/min" };
  const slides = (count: number, largestSize: number | null, sources = [source]) =>
    glance({}, {}, { recentAvalanches: { count, largestSize, sources } });
  const cell = (recent: ApiGlanceAvalanches | null) =>
    recentSlidesLines(glance({}, {}, { recentAvalanches: recent })).map((l) => [
      l.parts.join(" "),
      l.spoken,
    ]);

  it("GivenReportedAvalanches_ThenTheCountAndTheLargestSize", () => {
    expect(cell({ count: 6, largestSize: 2.5, sources: [source] })).toEqual([
      ["6, up to 2.5", "6 reported, up to size 2.5"],
    ]);
    expect(cell({ count: 1, largestSize: null, sources: [source] })).toEqual([["1", "1 reported"]]);
  });

  it("GivenNoneReported_ThenADashNever0", () => {
    expect(cell({ count: 0, largestSize: null, sources: [source] })).toEqual([
      ["–", "none reported"],
    ]);
  });

  it("GivenTheApiCouldNotSay_ThenItSaysItDidntLoadAndNotThatNoneWereReported", () => {
    expect(cell(null)).toEqual([["Didn't load", "Didn't load"]]);
    // An API before MEDI-694 sends nothing.
    expect(recentSlidesLines(glance())[0]!.spoken).toBe("Didn't load");
  });

  it("GivenTheHeading_WhenPressed_ThenMostFirstThenNoneReportedWithUnknownLastEitherWay", () => {
    const rows = [
      row("Loading", null),
      row("None", slides(0, null)),
      row("Unknown", glance()),
      row("Two", slides(2, 4)),
      row("Ten", slides(10, 1)),
    ];
    const sort = nextSort(DEFAULT_SORT, "recentSlides");
    expect(names(sortRows(rows, sort))).toEqual(["Ten", "Two", "None", "Loading", "Unknown"]);
    const turned = nextSort(sort, "recentSlides");
    expect(names(sortRows(rows, turned))).toEqual(["None", "Two", "Ten", "Loading", "Unknown"]);
  });

  it("GivenTheHeading_ThenItsHelpSaysWhatIsCountedInTheReadersUnits", () => {
    expect(columnOf("recentSlides")).toMatchObject({ label: "Recent slides", group: "safety" });
    expect(recentSlidesHelp()).toBe(
      "Avalanches reported within 31 miles in the last 7 days. No reports does not mean none happened.",
    );
    expect(recentSlidesHelp("metric")).toContain("within 50 km in the last 7 days");
  });

  it("GivenRowsWithTheSameSource_ThenItIsCreditedOnceAlsoForACountOf0", () => {
    const other = { name: "Another", url: "https://example.invalid/other" };
    const rows = [row("A", slides(0, null)), row("B", slides(2, 1, [source, other]))];
    expect(recentSlidesSources([...rows, row("C", "failed")])).toEqual([source, other]);
    expect(recentSlidesSources([row("D", glance())])).toEqual([]);
  });
});

describe("nextSort", () => {
  it("GivenTheSortedColumn_WhenPressed_ThenItTurnsRound", () => {
    expect(nextSort(DEFAULT_SORT, "area")).toEqual({ key: "area", direction: "descending" });
  });

  it("GivenAnotherColumn_WhenPressed_ThenNamesStartAToZAndNumbersMostFirst", () => {
    expect(nextSort({ key: "next7d", direction: "descending" }, "area")).toEqual({
      key: "area",
      direction: "ascending",
    });
    expect(nextSort(DEFAULT_SORT, "danger")).toEqual({ key: "danger", direction: "descending" });
  });
});

describe("readSort and writeSort", () => {
  const store = (initial: string | null = null): TableStore & { value: string | null } => {
    const s = {
      value: initial,
      getItem: () => s.value,
      setItem: (_key: string, value: string) => {
        s.value = value;
      },
    };
    return s;
  };

  it("GivenAChosenSort_WhenWrittenAndReadBack_ThenItIsTheSame", () => {
    const device = store();
    writeSort(device, { key: "next3d", direction: "ascending" });
    expect(readSort(device)).toEqual({ key: "next3d", direction: "ascending" });
    writeSort(device, { key: "snowpack", direction: "descending" });
    expect(readSort(device)).toEqual({ key: "snowpack", direction: "descending" });
  });

  it("GivenASortSavedBeforeTheSnowpackColumn_WhenRead_ThenItStillWorks", () => {
    for (const key of ["area", "danger", "last24h", "next24h", "next3d", "next7d"]) {
      expect(readSort(store(`{"key":"${key}","direction":"ascending"}`))).toEqual({
        key,
        direction: "ascending",
      });
    }
  });

  it("GivenNothingOrSomethingElseSaved_WhenRead_ThenNoSort", () => {
    expect(readSort(store())).toBeNull();
    expect(readSort(null)).toBeNull();
    expect(readSort(store("not json"))).toBeNull();
    expect(readSort(store('{"key":"price","direction":"ascending"}'))).toBeNull();
    expect(readSort(store('{"key":"next7d","direction":"up"}'))).toBeNull();
    // A sort saved for a column the table no longer has: freezing level, and before it gusts.
    expect(readSort(store('{"key":"freezing","direction":"descending"}'))).toBeNull();
    expect(readSort(store('{"key":"wind","direction":"descending"}'))).toBeNull();
    expect(readSort(store("null"))).toBeNull();
  });

  it("GivenStorageThatThrows_WhenReadOrWritten_ThenNothingBreaks", () => {
    const broken: TableStore = {
      getItem: () => {
        throw new Error("blocked");
      },
      setItem: () => {
        throw new Error("full");
      },
    };
    expect(readSort(broken)).toBeNull();
    expect(() => writeSort(broken, DEFAULT_SORT)).not.toThrow();
    expect(SORT_STORAGE_KEY).toBe("medi.areasSort");
  });
});

describe("leadSentence", () => {
  it("GivenRowsStillLoading_ThenNoSentenceYet", () => {
    expect(
      leadSentence([row("Mesa", glance({ next7d: snow(1.5) })), row("Skyway", null)]),
    ).toBeNull();
  });

  it("GivenThreeSnowyAreas_ThenNamesTheTwoWithTheHighestAverages", () => {
    const rows = [
      row("Mesa", glance({ next7d: snow(4.2, 2, 6) })),
      row("Skyway", glance({ next7d: snow(8, 4, 12) })),
      row("Aspen", glance({ next7d: snow(1.6, 0.5, 30) })),
    ];
    expect(leadSentence(rows)).toBe("Skyway (8″) and Mesa (4″) get the most snow over 7 days.");
  });

  it("GivenOneSnowyAreaAndAWarning_ThenOneSentenceNamesBoth", () => {
    const rows = [
      row("Mesa", glance({ next7d: snow(4, 2, 6) })),
      row("Skyway", glance({ next7d: snow(0, 0, 0) }, { warning: true })),
    ];
    expect(leadSentence(rows)).toBe(
      "Mesa (4″) gets the most snow over 7 days, and Skyway is under an avalanche warning.",
    );
  });

  it("GivenNoSnowAndTwoWarnings_ThenSaysSoAndNamesBoth", () => {
    const rows = [
      row("Mesa", glance({ next7d: snow(0, 0, 0) }, { warning: true })),
      row("Skyway", glance({ next7d: snow(0.01, 0, 0.02) }, { warning: true })),
    ];
    expect(leadSentence(rows)).toBe(
      "No area has snow in the next 7 days, and Mesa and Skyway are under avalanche warnings.",
    );
  });

  it("GivenNoSnowNumbersAndNoWarning_ThenNoSentence", () => {
    expect(
      leadSentence([row("Mesa", glance({ status: "daily_limit" })), row("Skyway", "failed")]),
    ).toBeNull();
  });
});

describe("cell words", () => {
  it("GivenAWindow_ThenTheAverageOverTheLikelyRangeInWholeInchesFrom1InchUp", () => {
    expect(snowCell(snow(6.4, 3.6, 8.2))).toEqual({
      average: "6″",
      likely: "4–8″",
      modelsSplit: false,
    });
    expect(snowCell(snow(0.44, 0.21, 1.2))).toMatchObject({ average: "0.4″", likely: "0.2–1″" });
    expect(snowCell(snow(0, 0, 0))).toMatchObject({ average: "0″", likely: "0″" });
    expect(snowCell({ ...snow(6, 2, 9), modelsSplit: true })).toMatchObject({ modelsSplit: true });
  });

  it("GivenNoWindowOrNoLikelyRange_ThenADashNeverZeroOrTheAverageAlone", () => {
    expect(snowCell(null)).toBe("–");
    expect(snowCell(snow(6))).toEqual({ average: "6″", likely: null, modelsSplit: false });
  });

  it("GivenThe14DayPeriod_ThenItsCellSaysHowManyModels_AndADashWithoutIt", () => {
    const next14d = { ...snow(14.5, 9, 21), models: 3 };
    const cell = { average: "15″", likely: "9–21″", modelsSplit: false, models: "3 models" };
    expect(mainSnowCell(glance({ next14d }), "next14d")).toEqual(cell);
    expect(mainSnowCell(glance({ next14d: null, next7d: snow(6) }), "next14d")).toBe("–");
    // From an API before MEDI-766.
    expect(mainSnowCell(glance({ next7d: snow(6) }), "next14d")).toBe("–");
  });

  it("GivenThe14DayPeriods_WhenItsHeadingIsPressed_ThenTheMostSnowFirstAndNoPeriodLast", () => {
    const sort = nextSort({ key: "area", direction: "ascending" }, "next14d");
    expect(sort).toEqual({ key: "next14d", direction: "descending" });
    const two = (average: number) => ({ next14d: { ...snow(average), models: 3 } });
    const rows = [
      row("None", glance({ next7d: snow(30) })),
      row("Less", glance(two(4))),
      row("Most", glance(two(18))),
    ];
    expect(names(sortRows(rows, sort))).toEqual(["Most", "Less", "None"]);
    expect(names(sortRows(rows, nextSort(sort, "next14d")))).toEqual(["Less", "Most", "None"]);
  });

  it("GivenTheWeatherHasNoNumbers_ThenEachWeatherCellSaysWhy", () => {
    const week = { next7d: snow(6, 4, 8) };
    expect(mainSnowCell(glance(week), "next7d")).toMatchObject({ average: "6″" });
    expect(mainSnowCell(glance({ ...week, status: "failed" }), "next7d")).toBe("Didn't load");
    expect(mainSnowCell(glance({ ...week, status: "not_covered" }), "next7d")).toBe("No forecast");
    expect(mainSnowCell(glance({ ...week, status: "daily_limit" }), "next7d")).toBe("–");
  });

  it("GivenAStation_ThenItsMeasuredNewSnowOrADash", () => {
    const station = {
      name: "Mesa Lakes",
      distanceMiles: 2,
      date: "2026-12-30",
      newSnow24hInches: 4,
      depthInches: 30,
    };
    expect(measuredSnowText(glance({}, {}, { station }))).toBe("4.0″");
    expect(
      measuredSnowText(glance({}, {}, { station: { ...station, newSnow24hInches: null } })),
    ).toBe("–");
    expect(measuredSnowText(glance())).toBe("–");
  });
});

describe("the Weather and Wind columns (MEDI-641)", () => {
  const range = (average: number, low?: number, high?: number): ApiLikelyRange => ({
    average,
    likely: low === undefined || high === undefined ? null : { low, high },
  });
  const day = (over: Partial<ApiGlanceDay> = {}): ApiGlanceDay => ({
    date: "2026-12-26",
    highF: range(21.4, 18.6, 23.2),
    lowF: range(9.1, 6, 12),
    sky: "Partly cloudy",
    gust: { ...range(32.2, 26.4, 37.9), peakHour: 14, windFromDeg: 270 },
    windMph: range(12.4, 9, 15),
    freezingFt: range(9420, 8960, 9810),
    ...over,
  });
  const EMPTY: ApiGlanceDay = {
    date: "2026-12-26",
    highF: null,
    lowF: null,
    sky: null,
    gust: null,
    windMph: null,
    freezingFt: null,
  };
  const shown = (lines: CellLine[]) => lines.map((l) => l.parts.join(" "));
  const heard = (lines: CellLine[]) => lines.map((l) => l.spoken);

  it("GivenTheGroups_ThenTheButtonsOrderAndNoFreezingLevelGroup", () => {
    expect(COLUMN_GROUPS.map((g) => GROUP_LABELS[g])).toEqual([
      "Snow",
      "Safety",
      "Weather",
      "Wind",
      "Snowpack",
    ]);
    const labels = (group: string) =>
      COLUMNS.filter((c) => c.group === group).map((c) => columnLabel(c, []));
    expect(labels("weather")).toEqual(["Today", "Tomorrow", "In 2 days", "Freezing level"]);
    expect(labels("wind")).toEqual(["Today", "Tomorrow", "In 2 days"]);
  });

  it("GivenADay_ThenTheSkyTheHighAndLowAndTheHighsLikelyRange", () => {
    const lines = weatherLines(day());
    expect(shown(lines)).toEqual(["Partly cloudy", "21° / 9°", "high likely 19–23°"]);
    expect(heard(lines)).toEqual(["Partly cloudy", "high 21°F, low 9°F", "high likely 19 to 23°F"]);
    expect(lines.map((l) => l.look)).toEqual(["plain", "main", "quiet"]);
    // Below zero the range says "to": a dash would read as another minus sign.
    expect(shown(weatherLines(day({ highF: range(-1, -4.6, 3.1) })))[2]).toBe(
      "high likely -5 to 3°",
    );
  });

  it("GivenADay_ThenTheGustItsLikelyRangeAndTheAverageWind", () => {
    const lines = windLines(day());
    expect(shown(lines)).toEqual(["gusts 32 mph W, 2 PM", "likely 26–38", "wind 12 mph"]);
    expect(heard(lines)).toEqual([
      "gusts 32 mph from the west, 2 PM",
      "likely 26 to 38 mph",
      "wind 12 mph",
    ]);
    expect(lines.map((l) => l.look)).toEqual(["main", "quiet", "quiet"]);
  });

  it.each([
    [315, 0, "gusts 32 mph NW, 12 AM"],
    [360, 12, "gusts 32 mph N, 12 PM"],
    [null, 23, "gusts 32 mph 11 PM"],
    [135, null, "gusts 32 mph SE"],
    [null, null, "gusts 32 mph"],
  ])("GivenWindFrom_%s_PeakingAt_%s_Then_%s", (windFromDeg, peakHour, words) => {
    const gust = { ...range(32), peakHour, windFromDeg };
    expect(shown(windLines(day({ gust })))).toEqual([words, "wind 12 mph"]);
  });

  it("GivenAFreezingLevel_ThenTheNearest100FeetWithItsLikelyRange", () => {
    const lines = freezingLines(range(9420, 8960, 9810));
    expect(shown(lines)).toEqual(["9,400 ft", "likely 9,000–9,800"]);
    expect(heard(lines)).toEqual(["9,400 ft", "likely 9,000 to 9,800 ft"]);
    expect(shown(freezingLines(range(9420, 9380, 9440)))).toEqual(["9,400 ft", "likely 9,400"]);
    expect(shown(freezingLines(range(9420)))).toEqual(["9,400 ft"]);
  });

  it("GivenNoValues_ThenOneDashWithWordsForScreenReadersNeverZero", () => {
    for (const lines of [
      weatherLines(null),
      weatherLines(EMPTY),
      windLines(null),
      windLines(EMPTY),
      freezingLines(null),
    ]) {
      expect(lines).toEqual([{ parts: ["–"], spoken: "no data", look: "quiet" }]);
    }
  });

  it("GivenOneValueMissing_ThenADashThatSaysWhichAndTheRestStays", () => {
    const noSky = weatherLines(day({ sky: null }));
    expect(shown(noSky)).toEqual(["–", "21° / 9°", "high likely 19–23°"]);
    expect(heard(noSky)[0]).toBe("no sky data");
    const noHigh = weatherLines(day({ highF: null }));
    expect(shown(noHigh)).toEqual(["Partly cloudy", "– / 9°"]);
    expect(heard(noHigh)[1]).toBe("no high data, low 9°F");
    const skyOnly = weatherLines(day({ highF: null, lowF: null }));
    expect(heard(skyOnly)).toEqual(["Partly cloudy", "no high or low data"]);
    expect(shown(windLines(day({ gust: null })))).toEqual(["–", "wind 12 mph"]);
    expect(heard(windLines(day({ gust: null })))[0]).toBe("no gust data");
    expect(heard(windLines(day({ windMph: null })))[2]).toBe("no wind data");
  });

  it("GivenTheColumnsDay_ThenItsCellAndWhyWhenTheWeatherHasNoNumbers", () => {
    const days = [day(), day({ highF: range(30) }), EMPTY];
    const cell = (key: Parameters<typeof columnOf>[0], over: Partial<ApiGlanceWeather> = {}) =>
      dayCell(glance({ days, ...over }), columnOf(key));
    expect(shown(cell("highTomorrow"))).toContain("30° / 9°");
    expect(shown(cell("freezingToday"))).toContain("9,400 ft");
    expect(shown(cell("gustToday"))).toContain("wind 12 mph");
    expect(heard(cell("gustDayAfter"))).toEqual(["no data"]);
    expect(heard(cell("highToday", { days: [] }))).toEqual(["no data"]);
    expect(shown(cell("highToday", { status: "failed" }))).toEqual(["Didn't load"]);
    expect(shown(cell("gustToday", { status: "not_covered" }))).toEqual(["No forecast"]);
    expect(cell("gustToday", { status: "daily_limit" })).toEqual([
      { parts: ["–"], spoken: "no data", look: "quiet" },
    ]);
  });

  it("GivenLoadedRows_ThenTheThirdDayIsItsWeekdayUnlessTheAreasDatesDiffer", () => {
    const third = columnOf("highDayAfter");
    const on = (date: string) => row("Mesa", glance({ days: [day(), day(), day({ date })] }));
    expect(columnLabel(third, [on("2026-12-28"), row("Loading", null), row("Bad", "failed")])).toBe(
      "Mon",
    );
    expect(columnLabel(third, [on("2026-12-28"), on("2026-12-29")])).toBe("In 2 days");
    expect(columnLabel(third, [on("")])).toBe("In 2 days");
    expect(columnLabel(columnOf("gustToday"), [on("2026-12-28")])).toBe("Today");
    expect(sortedByText(third, [on("2026-12-28")])).toBe("High temperature, Mon");
    expect(sortedByText(columnOf("gustToday"), [])).toBe("Peak gust, Today");
    expect(sortedByText(columnOf("freezingToday"), [])).toBe("Freezing level");
  });

  it("GivenAColumn_WhenSorted_ThenByItsDaysAverageWithMissingLast", () => {
    const gust = (average: number) => ({ ...range(average), peakHour: 1, windFromDeg: 0 });
    const rows = [
      row("None", glance({ days: [EMPTY, day({ highF: range(50) })] })),
      row("Warm", glance({ days: [day({ highF: range(30, 0, 1), gust: gust(5) })] })),
      row("Cold", glance({ days: [day({ highF: range(-5, 40, 50), gust: gust(60) })] })),
      row("Limited", glance({ status: "daily_limit", days: [day({ highF: range(90) })] })),
    ];
    const sorted = (key: Parameters<typeof columnOf>[0]) =>
      names(sortRows(rows, { key, direction: columnOf(key).first }));
    expect(sorted("highToday")).toEqual(["Warm", "Cold", "None", "Limited"]);
    expect(sorted("gustToday")).toEqual(["Cold", "Warm", "None", "Limited"]);
    expect(sorted("highTomorrow")[0]).toBe("None");
    const levels = [
      row("Low", glance({ days: [day({ freezingFt: range(3000) })] })),
      row("High", glance({ days: [day({ freezingFt: range(9000) })] })),
    ];
    expect(names(sortRows(levels, { key: "freezingToday", direction: "descending" }))).toEqual([
      "High",
      "Low",
    ]);
  });
});

describe("the good-snow tag (MEDI-637)", () => {
  const goodSnow = { goodSnow: { averageInches: 9.2, lastDay: "Friday" as const } };
  const bands = (level: number) => ({ above: level, near: 1, below: null });

  it("GivenGoodSnowAndDangerBelowHigh_ThenTheSentence", () => {
    const g = glance({}, { today: bands(3), tomorrow: bands(2) }, { ...goodSnow, rowDanger: 3 });
    expect(goodSnowReason(g)).toBe("9″ of dry snow by Friday, light wind");
    expect(goodSnowReason(glance())).toBeNull();
  });

  it("GivenHighOrExtremeDangerOrAWarning_ThenNoTagEvenIfTheApiSendsGoodSnow", () => {
    for (const g of [
      glance({}, {}, { ...goodSnow, rowDanger: 4 }),
      glance({}, {}, { ...goodSnow, rowDanger: 5 }),
      glance({}, { today: bands(4) }, goodSnow),
      glance({}, { tomorrow: bands(5) }, goodSnow),
      glance({}, { level: 4 }, goodSnow),
      glance({}, { warning: true }, goodSnow),
    ]) {
      expect(goodSnowReason(g)).toBeNull();
    }
  });
});

describe("the table's words in metric (MEDI-899)", () => {
  const likely = (average: number, low: number, high: number) => ({
    average,
    likely: { low, high },
  });
  const day: ApiGlanceDay = {
    date: "2026-12-30",
    highF: likely(21, 18.6, 23.2),
    lowF: likely(9, 7, 11),
    sky: "Cloudy",
    gust: { ...likely(32, 26.4, 37.9), peakHour: 14, windFromDeg: 315 },
    windMph: likely(11.6, 9, 13),
    freezingFt: likely(9420, 8960, 9810),
  };
  const spoken = (lines: CellLine[]) => lines.map((l) => l.spoken);
  const shown = (lines: CellLine[]) => lines.map((l) => l.parts.join(" "));

  it("GivenSnow_ThenCentimetresInEveryCellPinAndSentence", () => {
    const g = glance(
      { next7d: snow(6, 4, 8) },
      { today: { above: 2, near: 2, below: 1 } },
      { goodSnow: { averageInches: 9.2, lastDay: "Friday" } },
    );
    expect(mainSnowCell(g, "next7d", "metric")).toMatchObject({
      average: "15 cm",
      likely: "10–20 cm",
    });
    expect(pinSnowText({ ok: true, glance: g }, "metric")).toBe("15 cm");
    expect(leadSentence([row("Mesa", g)], "metric")).toBe(
      "Mesa (15 cm) gets the most snow over 7 days.",
    );
    expect(goodSnowReason(g, "metric")).toBe("23 cm of dry snow by Friday, light wind");
  });

  it("GivenADaysWeather_ThenCelsiusHeardInWords", () => {
    const lines = weatherLines(day, "metric");
    expect(shown(lines)).toEqual(["Cloudy", "-6° / -13°", "high likely -7 to -5°"]);
    // Each may break where a phone's column is too narrow for two numbers below zero.
    expect(lines.map((l) => l.parts)).toEqual([
      ["Cloudy"],
      ["-6° /", "-13°"],
      ["high likely", "-7 to", "-5°"],
    ]);
    expect(spoken(lines)).toEqual([
      "Cloudy",
      "high -6 degrees Celsius, low -13 degrees Celsius",
      "high likely -7 to -5 degrees Celsius",
    ]);
  });

  it("GivenADaysWind_ThenKilometresAnHourHeardInWords", () => {
    const lines = windLines(day, "metric");
    expect(shown(lines)).toEqual(["gusts 51 km/h NW, 2 PM", "likely 42–61", "wind 19 km/h"]);
    expect(spoken(lines)).toEqual([
      "gusts 51 kilometres an hour from the northwest, 2 PM",
      "likely 42 to 61 kilometres an hour",
      "wind 19 kilometres an hour",
    ]);
  });

  it("GivenAFreezingLevel_ThenMetresToTheNearest50HeardInWords", () => {
    const lines = freezingLines(day.freezingFt, "metric");
    expect(shown(lines)).toEqual(["2,850 m", "likely 2,750–3,000"]);
    expect(spoken(lines)).toEqual(["2,850 metres", "likely 2,750 to 3,000 metres"]);
  });

  it("GivenElevationsAndAStation_ThenMetresMillimetresAndKilometres", () => {
    const week = { next24h: null, next3d: null, next7d: snow(20) };
    const snowpack: ApiGlanceSnowpack = {
      percentOfNormal: 124,
      percentReason: null,
      waterInches: 11.8,
      normalInches: 9.5,
      percentOfPeak: 47,
      date: "2026-12-29",
      stationName: "Red Mountain Pass",
      distanceMiles: 0.5,
      source: { name: "USDA NRCS SNOTEL", url: "", attribution: "" },
    };
    const station = {
      name: "Mesa Lakes",
      distanceMiles: 2,
      date: "2026-12-30",
      newSnow24hInches: 1.4,
      depthInches: 30,
    };
    const g = glance(
      {},
      {},
      {
        station,
        snowpack,
        elevations: [
          { label: "Pass", feet: 10318, default: true, ...week },
          // The API's own label for an elevation the user didn't name.
          { label: "12,500 ft", feet: 12500, ...week },
        ],
      },
    );
    expect(areaFacts(area("mesa", "Mesa"), g, "metric")).toBe("Pass, 3,145 m, CAIC");
    expect(subRows(g, "metric").map((r) => r.heading)).toEqual(["3,810 m"]);
    expect(measuredSnowText(g, "metric")).toBe("4 cm");
    expect(snowpackCell(g, "metric")).toMatchObject({
      water: "300 mm water",
      station: "Red Mountain Pass, 0.8 km",
    });
    const none = glance({}, {}, { snowpack: null, snowpackStatus: "no_station" });
    expect(snowpackCell(none, "metric")).toBe("No station within 80 km");
  });
});

describe("the row's danger band (MEDI-637)", () => {
  it("GivenTheRowsDanger_ThenItsLevelOnlyBesideARatedDay", () => {
    const tomorrow = { above: 3, near: null, below: null };
    expect(bandLevel(glance({}, { tomorrow }, { rowDanger: 3 }))).toBe(3);
    expect(bandLevel(glance({}, { tomorrow }))).toBeNull();
    expect(bandLevel(glance({}, { status: "expired" }, { rowDanger: 3 }))).toBeNull();
  });
});

describe("the elevation under each area's name (MEDI-637)", () => {
  const saved = (label: string, feet: number): ApiArea => ({
    ...area("a1", "Mesa"),
    elevations: [{ label, feet }],
  });
  const elevation = (label: string, feet: number) => ({
    label,
    feet,
    next24h: null,
    next3d: null,
    next7d: snow(1),
  });

  it("GivenALoadedGlance_ThenTheUsersNameTheFeetAndTheCenter", () => {
    const g = glance({}, {}, { elevationFeet: 11018, elevations: [elevation("Pass", 11018)] });
    expect(areaFacts(area("a1", "Mesa"), g)).toBe("Pass, 11,018 ft, CAIC");
    expect(areaFacts(area("a1", "Mesa"), glance())).toBe("10,318 ft, CAIC");
  });

  it("GivenTheAutomaticLabelOrOneThatRepeatsTheFeet_ThenItIsntAName", () => {
    for (const label of ["Place", "", "11,018 ft", "11018", "11018 FT", " 11,018 feet "]) {
      expect(areaFacts(saved(label, 11018), null)).toBe("11,018 ft");
    }
    expect(areaFacts(saved("1,500 ft up", 12518), null)).toBe("1,500 ft up, 12,518 ft");
  });

  it("GivenTheGlanceIsLoadingFailedOrHasNoElevation_ThenTheSavedElevation", () => {
    expect(areaFacts(saved("Pass", 11018), null)).toBe("Pass, 11,018 ft");
    expect(areaFacts(saved("Pass", 11018), glance({}, {}, { elevationFeet: null }))).toBe(
      "Pass, 11,018 ft, CAIC",
    );
  });

  it("GivenNoKnownElevation_ThenItIsLeftOutAndNever0Ft", () => {
    expect(areaFacts(area("a1", "Mesa"), null)).toBe("");
    expect(areaFacts(saved("Place", 0), null)).toBe("");
    expect(areaFacts(area("a1", "Mesa"), glance({}, {}, { elevationFeet: null }))).toBe("CAIC");
  });
});

describe("an area's default elevation (MEDI-652)", () => {
  const elevation = (label: string, feet: number, week: number) => ({
    label,
    feet,
    next24h: null,
    next3d: null,
    next7d: snow(week, week - 1, week + 1),
  });
  const elevations = [
    elevation("Pass", 11018, 5),
    { ...elevation("Ski line", 12500, 9), default: true },
    elevation("Trailhead", 9500, 2),
  ];
  // The API sends the default elevation's numbers as the glance's weather.
  const g = glance({ next7d: snow(9, 8, 10) }, {}, { elevationFeet: 11018, elevations });
  const saved: ApiArea = {
    ...area("a1", "Mesa"),
    elevations: elevations.map(({ label, feet }) => ({ label, feet })),
    defaultElevationFeet: 12500,
  };

  it("GivenADefault_ThenTheMainRowNamesItAndTheOthersAreSubRowsInOrder", () => {
    expect(areaFacts(saved, g)).toBe("Ski line, 12,500 ft, CAIC");
    expect(mainSnowCell(g, "next7d")).toMatchObject({ average: "9″" });
    expect(subRows(g).map((r) => [r.heading, r.week?.average])).toEqual([
      ["Pass, 11,018 ft", 5],
      ["Trailhead, 9,500 ft", 2],
    ]);
  });

  it("GivenADefault_WhenSortedBySnow_ThenItsNumberDecides", () => {
    const rows = [row("Single", glance({ next7d: snow(6) })), row("Mesa", g)];
    expect(names(sortRows(rows, { key: "next7d", direction: "descending" }))).toEqual([
      "Mesa",
      "Single",
    ]);
  });

  it("GivenTheGlanceIsLoading_ThenTheSavedDefault", () => {
    expect(areaFacts(saved, null)).toBe("Ski line, 12,500 ft");
    expect(areaFacts({ ...saved, defaultElevationFeet: 11018 }, null)).toBe("Pass, 11,018 ft");
    expect(areaFacts({ ...saved, defaultElevationFeet: 1 }, null)).toBe("Pass, 11,018 ft");
  });

  it("GivenTheGlanceMarksThePlacesOwn_ThenItWinsOverTheSavedDefault", () => {
    const own = elevations.map((e, i) => ({ ...e, default: i === 0 }));
    const outOfRange = glance({}, {}, { elevationFeet: 11018, elevations: own });
    expect(areaFacts(saved, outOfRange)).toBe("Pass, 11,018 ft, CAIC");
    expect(subRows(outOfRange).map((r) => r.heading)).toEqual([
      "Ski line, 12,500 ft",
      "Trailhead, 9,500 ft",
    ]);
  });
});

describe("an area's other elevations (MEDI-637)", () => {
  const elevation = (label: string, feet: number, week: ApiSnowRange | null) => ({
    label,
    feet,
    next24h: snow(3, 2, 4),
    next3d: null,
    next7d: week,
  });
  const own = { next24h: snow(1.5, 1, 2), next3d: snow(3, 2, 4), next7d: snow(5, 4, 6) };
  const three = glance(
    own,
    {},
    {
      elevations: [
        elevation("Pass", 11018, own.next7d),
        {
          ...elevation("Ski line", 12500, { ...snow(9, 7, 12), modelsSplit: true }),
          next14d: { ...snow(16, 11, 24), models: 2 },
        },
        elevation("9,500 ft", 9500, null),
      ],
    },
  );

  it("GivenOtherElevations_ThenTheMainRowThePinTheSortAndTheLeadUseTheGlancesWeather", () => {
    expect(mainSnowCell(three, "next7d")).toMatchObject({ average: "5″", likely: "4–6″" });
    expect(pinSnowText({ ok: true, glance: three })).toBe("5″");
    const rows = [row("Three", three), row("Single", glance({ next7d: snow(6, 5, 7) }))];
    expect(names(sortRows(rows, { key: "next7d", direction: "descending" }))).toEqual([
      "Single",
      "Three",
    ]);
    expect(leadSentence(rows)).toBe("Single (6″) and Three (5″) get the most snow over 7 days.");
  });

  it("GivenOtherElevations_ThenOneSubRowEachWithACellForEveryColumnAfterArea", () => {
    const rows = subRows(three);
    expect(rows.map((r) => r.heading)).toEqual(["Ski line, 12,500 ft", "9,500 ft"]);
    for (const r of rows) {
      expect(r.cells.map((c) => c.column)).toEqual(COLUMNS.slice(1));
    }
    const cells = Object.fromEntries(rows[0]!.cells.map((c) => [c.column.key, c.cell]));
    expect(cells).toEqual({
      danger: "same",
      recentSlides: "same",
      last24h: "same",
      snowpack: "same",
      next24h: { average: "3″", likely: "2–4″", modelsSplit: false },
      next3d: "–",
      next7d: { average: "9″", likely: "7–12″", modelsSplit: true },
      next14d: { average: "16″", likely: "11–24″", modelsSplit: false, models: "2 models" },
      // The API works the days' temperatures and sky out at the default elevation only.
      highToday: [{ parts: ["–"], spoken: "not worked out for this elevation", look: "quiet" }],
      highTomorrow: cells.highToday,
      highDayAfter: cells.highToday,
      freezingToday: "same",
      gustToday: "same",
      gustTomorrow: "same",
      gustDayAfter: "same",
    });
    for (const key of ["next7d", "next14d"]) {
      expect(rows[1]!.cells.find((c) => c.column.key === key)?.cell).toBe("–");
    }
    expect(rows[1]!.week).toBeNull();
  });

  it("GivenNoGlanceNoNumbersOrOneElevation_ThenNoSubRows", () => {
    const list = three.elevations!;
    const none = { next24h: null, next3d: null, next7d: null, next14d: null };
    const blank = list.map((e) => ({ ...e, ...none }));
    for (const g of [
      null,
      glance(),
      glance(own, {}, { elevations: list.slice(0, 1) }),
      glance({ ...own, status: "daily_limit" }, {}, { elevations: list }),
      glance({}, {}, { elevations: blank }),
    ]) {
      expect(otherElevations(g)).toEqual([]);
      expect(subRows(g)).toEqual([]);
    }
  });

  it("GivenOneOrTwoMore_ThenTheButtonsWords", () => {
    expect(moreElevationsText(1)).toBe("1 more elevation");
    expect(moreElevationsText(2)).toBe("2 more elevations");
  });

  it("GivenABiggerSubRow_ThenTheBarsShareItsScale", () => {
    const rows = [row("Three", three), row("Loading", null), row("Failed", "failed")];
    expect(weekScale(rows)).toBe(12);
    expect(weekScale([...rows, row("Big", glance({ next7d: snow(18, 10, 20) }))])).toBe(20);
    expect(weekScale([row("NoRange", glance({ next7d: snow(18) }))])).toBe(0);
  });
});

describe("which areas are open (MEDI-637)", () => {
  it("GivenAPress_ThenOnlyThatAreaOpensOrCloses", () => {
    expect(toggleOpen(["a1"], "a2")).toEqual(["a1", "a2"]);
    expect(toggleOpen(["a1", "a2"], "a1")).toEqual(["a2"]);
  });

  it("GivenOpenAreas_WhenWrittenAndReadBack_ThenTheSame", () => {
    const kept = new Map<string, string>();
    const tab: TableStore = {
      getItem: (key) => kept.get(key) ?? null,
      setItem: (key, value) => void kept.set(key, value),
    };
    expect(readOpenAreas(tab)).toEqual([]);
    writeOpenAreas(tab, ["a1", "a2"]);
    expect([...kept.keys()]).toEqual([OPEN_STORAGE_KEY]);
    expect(readOpenAreas(tab)).toEqual(["a1", "a2"]);
  });

  it("GivenOddOrBlockedStorage_ThenNoneAreOpenAndNothingBreaks", () => {
    const holding = (value: string): TableStore => ({ getItem: () => value, setItem: () => {} });
    expect(readOpenAreas(null)).toEqual([]);
    expect(readOpenAreas(holding("not json"))).toEqual([]);
    expect(readOpenAreas(holding('{"a1":true}'))).toEqual([]);
    expect(readOpenAreas(holding('["a1",3,null]'))).toEqual(["a1"]);
    const blocked: TableStore = {
      getItem: () => {
        throw new Error("blocked");
      },
      setItem: () => {
        throw new Error("blocked");
      },
    };
    expect(readOpenAreas(blocked)).toEqual([]);
    expect(() => writeOpenAreas(blocked, ["a1"])).not.toThrow();
  });
});

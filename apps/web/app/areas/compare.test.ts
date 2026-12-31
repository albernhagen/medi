import { describe, expect, it } from "vitest";
import type { ApiArea } from "./areas";
import {
  areaFacts,
  DEFAULT_SORT,
  elevationLines,
  freezingAgainstArea,
  freezingText,
  leadSentence,
  measuredSnowText,
  nextSort,
  readSort,
  snowCellText,
  snowpackCell,
  snowpackSources,
  sortRows,
  SORT_STORAGE_KEY,
  windowOf,
  writeSort,
  type CompareRow,
  type SortStore,
} from "./compare";
import type {
  ApiGlance,
  ApiGlanceAvalanche,
  ApiGlanceSnowpack,
  ApiGlanceWeather,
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

const range = (low: number, high: number): ApiSnowRange => ({ low, high, models: 5 });
const feet = (lowFt: number, highFt: number) => ({ lowFt, highFt, models: 6 });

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
      freezingToday: null,
      freezingTomorrow: null,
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
    row("Mesa", glance({ next7d: range(2, 6), freezingToday: feet(7000, 9000) })),
    row("Skyway", glance({ next7d: range(4, 12), freezingToday: feet(8000, 11000) })),
    row("Loading", null),
    row("Broken", "failed"),
    row("Aspen", glance({ next7d: range(1, 6), freezingToday: null })),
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

  it("GivenThe7DayColumn_WhenSorted_ThenMostSnowFirstWithLoadingAndFailedRowsLast", () => {
    expect(names(sortRows(rows, { key: "next7d", direction: "descending" }))).toEqual([
      "Skyway",
      "Mesa",
      "Aspen",
      "Loading",
      "Broken",
    ]);
  });

  it("GivenAscending_WhenSorted_ThenRowsWithNoValueStayLast", () => {
    expect(names(sortRows(rows, { key: "freezing", direction: "ascending" }))).toEqual([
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
      row("Limited", glance({ status: "daily_limit", next7d: range(9, 20) })),
      row("Mesa", glance({ next7d: range(0, 1) })),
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
    expect(snowpackCell(glance({}, {}, snowpack(80, { distanceMiles: 23.46 })))?.station).toBe(
      "Red Mountain Pass, 23 mi",
    );
  });

  it("GivenTooEarlyOrNoStation_ThenTheWordsOrNoCell", () => {
    expect(snowpackCell(glance({}, {}, snowpack(null, { waterInches: 0.4 })))).toEqual({
      percent: "Too early to compare",
      compared: false,
      water: "0.4″ water",
      station: "Red Mountain Pass, 0.5 mi",
    });
    expect(snowpackCell(glance({}, {}, { snowpack: null }))).toBeNull();
    expect(snowpackCell(glance())).toBeNull();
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
  const store = (initial: string | null = null): SortStore & { value: string | null } => {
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
    writeSort(device, { key: "freezing", direction: "ascending" });
    expect(readSort(device)).toEqual({ key: "freezing", direction: "ascending" });
    writeSort(device, { key: "snowpack", direction: "descending" });
    expect(readSort(device)).toEqual({ key: "snowpack", direction: "descending" });
  });

  it("GivenASortSavedBeforeTheSnowpackColumn_WhenRead_ThenItStillWorks", () => {
    for (const key of ["area", "danger", "last24h", "next24h", "next3d", "next7d", "freezing"]) {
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
    expect(readSort(store('{"key":"freezing","direction":"up"}'))).toBeNull();
    // A sort saved for the old gust column is no longer one this page knows.
    expect(readSort(store('{"key":"wind","direction":"descending"}'))).toBeNull();
    expect(readSort(store("null"))).toBeNull();
  });

  it("GivenStorageThatThrows_WhenReadOrWritten_ThenNothingBreaks", () => {
    const broken: SortStore = {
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
      leadSentence([row("Mesa", glance({ next7d: range(1, 2) })), row("Skyway", null)]),
    ).toBeNull();
  });

  it("GivenTwoSnowyAreas_ThenNamesTheTwoSnowiestWithTheirRanges", () => {
    const rows = [
      row("Mesa", glance({ next7d: range(2, 6) })),
      row("Skyway", glance({ next7d: range(4, 12) })),
      row("Aspen", glance({ next7d: range(0.5, 3) })),
    ];
    expect(leadSentence(rows)).toBe(
      "Skyway (4.0–12.0″) and Mesa (2.0–6.0″) get the most snow over 7 days.",
    );
  });

  it("GivenOneSnowyAreaAndAWarning_ThenOneSentenceNamesBoth", () => {
    const rows = [
      row("Mesa", glance({ next7d: range(2, 6) })),
      row("Skyway", glance({ next7d: range(0, 0) }, { warning: true })),
    ];
    expect(leadSentence(rows)).toBe(
      "Mesa (2.0–6.0″) gets the most snow over 7 days, and Skyway is under an avalanche warning.",
    );
  });

  it("GivenNoSnowAndTwoWarnings_ThenSaysSoAndNamesBoth", () => {
    const rows = [
      row("Mesa", glance({ next7d: range(0, 0) }, { warning: true })),
      row("Skyway", glance({ next7d: range(0, 0.01) }, { warning: true })),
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
  it("GivenWindows_ThenRangesOrOneNumberOrADash", () => {
    const g = glance({ next24h: range(0.24, 0.26), next3d: range(1, 3.25), next7d: null });
    expect(snowCellText(g, "next24h")).toBe("0.2–0.3″");
    expect(snowCellText(glance({ next24h: range(1, 1) }), "next24h")).toBe("1.0″");
    expect(snowCellText(g, "next3d")).toBe("1.0–3.3″");
    expect(snowCellText(g, "next7d")).toBe("–");
  });

  it("GivenTheWeatherHasNoNumbers_ThenEachWeatherCellSaysWhy", () => {
    expect(snowCellText(glance({ status: "failed" }), "next7d")).toBe("Didn't load");
    expect(freezingText(glance({ status: "not_covered" }), "freezingToday")).toBe("No forecast");
    expect(snowCellText(glance({ status: "daily_limit" }), "next3d")).toBe("–");
    expect(freezingAgainstArea(glance({ status: "failed", freezingToday: feet(1, 2) }))).toBe("");
  });

  it("GivenADaysFreezingLevel_ThenLowestToHighestToTheNearestHundredFeet", () => {
    const g = glance({ freezingToday: feet(8240, 10360), freezingTomorrow: feet(9010, 9040) });
    expect(freezingText(g, "freezingToday")).toBe("8,200–10,400 ft");
    expect(freezingText(g, "freezingTomorrow")).toBe("9,000 ft");
    expect(freezingText(glance(), "freezingTomorrow")).toBe("–");
  });

  it("GivenTodaysFreezingLevelAndTheAreasElevation_ThenWhereItSits", () => {
    // The area is at 10,318 ft.
    expect(freezingAgainstArea(glance({ freezingToday: feet(10400, 11800) }))).toBe(
      "Above this area all day",
    );
    expect(freezingAgainstArea(glance({ freezingToday: feet(7000, 9000) }))).toBe(
      "Below this area all day",
    );
    expect(freezingAgainstArea(glance({ freezingToday: feet(9000, 10318) }))).toBe(
      "Crosses this area today",
    );
    expect(freezingAgainstArea(glance())).toBe("");
    expect(
      freezingAgainstArea(glance({ freezingToday: feet(1, 2) }, {}, { elevationFeet: null })),
    ).toBe("");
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

  it("GivenElevationAndCenter_ThenTheAreaCellsQuietLine", () => {
    expect(areaFacts(glance())).toBe("10,318 ft, CAIC");
    expect(areaFacts(glance({}, { centerShortName: "" }, { elevationFeet: null }))).toBe("");
  });
});

describe("elevations on the Areas table (MEDI-350)", () => {
  const twoElevations = glance(
    { next24h: range(1, 2), next3d: range(2, 4), next7d: range(4, 6) },
    {},
    {
      elevations: [
        {
          label: "Pass",
          feet: 11018,
          next24h: range(1, 2),
          next3d: range(2, 4),
          next7d: range(4, 6),
        },
        {
          label: "Ski line",
          feet: 12500,
          next24h: range(1.5, 3),
          next3d: range(3, 5),
          next7d: range(5, 7),
        },
      ],
    },
  );

  it("GivenTwoElevations_WhenTheSnowCellsAreWritten_ThenEachIsTheLowestToHighestAcrossThem", () => {
    expect(windowOf(twoElevations, "next7d")).toEqual({ low: 4, high: 7, models: 5 });
    expect(snowCellText(twoElevations, "next7d")).toBe("4.0–7.0″");
    expect(snowCellText(twoElevations, "next24h")).toBe("1.0–3.0″");
  });

  it("GivenTwoElevations_WhenSorted_ThenTheRangeAcrossThemCounts", () => {
    const single = glance({ next7d: range(5, 6.5) });
    const sorted = sortRows([row("Single", single), row("Two", twoElevations)], {
      key: "next7d",
      direction: "descending",
    });
    expect(sorted.map((r) => r.area.name)).toEqual(["Two", "Single"]);
  });

  it("GivenTwoElevations_WhenTheDetailIsWritten_ThenALinePerElevation", () => {
    expect(elevationLines(twoElevations)).toEqual([
      "Pass, 11,018 ft: next 24 h 1.0–2.0″, 3 days 2.0–4.0″, 7 days 4.0–6.0″",
      "Ski line, 12,500 ft: next 24 h 1.5–3.0″, 3 days 3.0–5.0″, 7 days 5.0–7.0″",
    ]);
  });

  it("GivenOneElevationOrAnOlderApi_WhenWritten_ThenThePlacesOwnRangeAndNoDetail", () => {
    const one = glance(
      { next7d: range(4, 6) },
      {},
      {
        elevations: [
          { label: "Pass", feet: 11018, next24h: null, next3d: null, next7d: range(4, 6) },
        ],
      },
    );
    expect(snowCellText(one, "next7d")).toBe("4.0–6.0″");
    expect(elevationLines(one)).toEqual([]);
    expect(snowCellText(glance({ next7d: range(4, 6) }), "next7d")).toBe("4.0–6.0″");
  });
});

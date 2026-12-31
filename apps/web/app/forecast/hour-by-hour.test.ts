import { describe, expect, it } from "vitest";
import {
  CHART_IDS,
  CLOSED_KEY,
  OPENED_KEY,
  RANGE_KEY,
  clampHour,
  dayBandWords,
  chanceCellText,
  defaultRange,
  firstRange,
  isPhoneWidth,
  PHONE_MAX_WIDTH,
  PHONE_QUERY,
  rangeShowing,
  groupHeaders,
  nightSpans,
  nightsWithin,
  parseRange,
  rangeHours,
  readClosed,
  readRange,
  toggleClosed,
  writeRange,
  type ChoiceStore,
} from "./hour-by-hour";
import { sampleForecast } from "./sample";
import { readingsAt } from "./stake";
import { toHourly } from "./forecast";

/** A fake localStorage; `broken` makes every call throw, as a locked-down browser can. */
function store(initial: Record<string, string> = {}, broken = false) {
  const data = new Map(Object.entries(initial));
  const fake: ChoiceStore & { data: Map<string, string> } = {
    data,
    getItem: (k) => {
      if (broken) throw new Error("blocked");
      return data.get(k) ?? null;
    },
    setItem: (k, v) => {
      if (broken) throw new Error("blocked");
      data.set(k, v);
    },
  };
  return fake;
}

/** Local hours from 2026-12-28 00:00 MST for `days` days. */
const hoursFor = (days: number) =>
  Array.from({ length: days * 24 }, (_, i) => {
    const d = 28 + Math.floor(i / 24);
    const date = d <= 31 ? `2026-12-${d}` : `2027-01-0${d - 31}`;
    return `${date}T${String(i % 24).padStart(2, "0")}:00:00-07:00`;
  });

describe("range of days", () => {
  it("GivenTheWidth_WhenNothingIsSaved_ThenPhonesOpenOnThreeDaysAndWiderScreensOnSeven", () => {
    expect(defaultRange(true)).toBe(3);
    expect(defaultRange(false)).toBe(7);
  });

  it("GivenAScreenWidth_WhenNothingIsSaved_ThenSevenHundredPixelsAndNarrowerIsAPhone", () => {
    // The field listens to PHONE_QUERY, which is built from the same number as isPhoneWidth.
    expect(PHONE_QUERY).toBe(`(max-width: ${PHONE_MAX_WIDTH}px)`);
    expect(PHONE_MAX_WIDTH).toBe(700);
    expect(defaultRange(isPhoneWidth(360))).toBe(3);
    expect(defaultRange(isPhoneWidth(700))).toBe(3);
    expect(defaultRange(isPhoneWidth(701))).toBe(7);
    expect(defaultRange(isPhoneWidth(1280))).toBe(7);
  });

  it("GivenAPressedDay_WhenItIsPastTheRange_ThenTheSmallestRangeThatHoldsItIsShown", () => {
    const dates = Array.from(
      { length: 14 },
      (_, i) => `2026-12-${String(i + 10).padStart(2, "0")}`,
    );
    expect(rangeShowing(dates, 3, dates[2]!)).toBe(3);
    expect(rangeShowing(dates, 3, dates[3]!)).toBe(7);
    expect(rangeShowing(dates, 3, dates[7]!)).toBe(14);
    expect(rangeShowing(dates, 7, dates[13]!)).toBe(14);
    // A day already in view never narrows the range.
    expect(rangeShowing(dates, 14, dates[0]!)).toBe(14);
    expect(rangeShowing(dates, 3, "2027-01-05")).toBeNull();
  });

  it("GivenFourteenDays_WhenAChanceCellIsWritten_ThenThePercentSignIsLeftOff", () => {
    expect(chanceCellText("100%", true)).toBe("100");
    expect(chanceCellText("<1%", true)).toBe("<1");
    expect(chanceCellText("100%", false)).toBe("100%");
  });

  it("GivenAStoredValue_WhenRead_ThenOnlyThreeSevenOrFourteenCount", () => {
    expect(parseRange("3")).toBe(3);
    expect(parseRange("7")).toBe(7);
    expect(parseRange("14")).toBe(14);
    for (const bad of [null, "", "5", "16", "seven", "7.5"]) expect(parseRange(bad)).toBeNull();
  });

  it("GivenAChoice_WhenWrittenAndReadBack_ThenTheSameRangeComesBack", () => {
    const fake = store();
    writeRange(fake, 14);
    expect(fake.data.get(RANGE_KEY)).toBe("14");
    expect(readRange(fake)).toBe(14);
    expect(readRange(store())).toBeNull();
  });

  it("GivenStorageThatThrows_WhenUsed_ThenNothingBreaks", () => {
    const broken = store({}, true);
    expect(() => writeRange(broken, 3)).not.toThrow();
    expect(readRange(broken)).toBeNull();
    expect(readRange(null)).toBeNull();
  });

  it("GivenFourteenDaysOfHours_WhenARangeIsChosen_ThenItCoversThatManyDates", () => {
    const times = hoursFor(14);
    const dates = [...new Set(times.map((t) => t.slice(0, 10)))];
    expect(rangeHours(times, dates, 3)).toBe(72);
    expect(rangeHours(times, dates, 7)).toBe(168);
    expect(rangeHours(times, dates, 14)).toBe(336);
    // Fewer days than the range: every hour there is.
    expect(rangeHours(times.slice(0, 120), dates.slice(0, 5), 7)).toBe(120);
  });

  it("GivenAStakePastTheRange_WhenClamped_ThenItSitsOnTheRangesLastHour", () => {
    expect(clampHour(200, 72)).toBe(71);
    expect(clampHour(40, 72)).toBe(40);
    expect(clampHour(-3, 72)).toBe(0);
    expect(clampHour(5, 0)).toBe(0);
  });
});

describe("chart groups", () => {
  it("GivenNothingStored_WhenRead_ThenOnlySnowDepthIsClosed", () => {
    expect(CHART_IDS).toEqual([
      "snow",
      "snowfall",
      "temperature",
      "freezing",
      "wind",
      "sky",
      "depth",
    ]);
    for (const read of [
      readClosed(store()),
      readClosed(null),
      readClosed(store({}, true)),
      readClosed(store({ [CLOSED_KEY]: "not json" })),
      readClosed(store({ [CLOSED_KEY]: '{"snow":true}' })),
    ]) {
      expect(read).toEqual(["depth"]);
    }
  });

  it("GivenAHeaderPressedTwice_WhenKept_ThenTheGroupClosesThenOpensAgain", () => {
    const fake = store();
    const closed = toggleClosed(["depth"], "wind", fake);
    expect(closed).toEqual(["depth", "wind"]);
    expect(readClosed(fake)).toEqual(["wind", "depth"]);
    const open = toggleClosed(closed, "wind", fake);
    expect(open).toEqual(["depth"]);
    expect(readClosed(fake)).toEqual(["depth"]);
    expect(() => toggleClosed([], "snow", store({}, true))).not.toThrow();
  });

  it("GivenTheSkyClosed_WhenKept_ThenItStaysClosed", () => {
    const fake = store();
    toggleClosed(["depth"], "sky", fake);
    expect(readClosed(fake)).toEqual(["sky", "depth"]);
  });

  it("GivenDepthOpened_WhenKept_ThenItStaysOpen", () => {
    const fake = store();
    toggleClosed(["depth"], "depth", fake);
    expect(readClosed(fake)).toEqual([]);
  });

  it("GivenASavedListWithTheSkyClosed_WhenRead_ThenItStaysClosed", () => {
    // Saved while the sky started closed (before MEDI-621).
    expect(readClosed(store({ [CLOSED_KEY]: '["sky","depth"]', [OPENED_KEY]: "[]" }))).toEqual([
      "sky",
      "depth",
    ]);
  });

  it("GivenAValidClosedListAndACorruptOpenedList_WhenRead_ThenTheClosedListIsKept", () => {
    expect(
      readClosed(store({ [CLOSED_KEY]: '["temperature"]', [OPENED_KEY]: "not json" })),
    ).toEqual(["temperature", "depth"]);
  });

  it("GivenAListFromBeforeTheSky_WhenRead_ThenKnownIdsStayClosedAndTheSkyStartsOpen", () => {
    // "water" was a chart before MEDI-303; it is dropped.
    expect(readClosed(store({ [CLOSED_KEY]: '["water","temperature","snow"]' }))).toEqual([
      "snow",
      "temperature",
      "depth",
    ]);
  });

  it("GivenTheSampleAtTheStake_WhenHeadersAreWritten_ThenEachHasItsReadingAndANote", () => {
    const read = readingsAt(toHourly(sampleForecast()), 35);
    const headers = groupHeaders(read);
    expect(headers.snow).toEqual({ reading: read.snow.range, note: "Lowest to highest model" });
    expect(headers.depth.reading).toBe("9–25″");
    expect(headers.temperature.reading).toBe(`${read.temperature.range}°F`);
    expect(headers.snowfall).toEqual({
      reading: read.snowfall.range,
      note: "Lowest to highest model, per 6 hours",
    });
    expect(headers.freezing.reading).toBe(`${read.freezing.range} ft`);
    expect(headers.sky.reading).toBe(read.sky.word);
    expect(headers.wind.reading).toBe(`5 mph, ${read.wind.gust}`);
    for (const header of Object.values(headers)) expect(header.note.length).toBeGreaterThan(0);
  });

  it("GivenNoValuesAtTheStake_WhenHeadersAreWritten_ThenReadingsAreNullForADash", () => {
    const read = readingsAt(toHourly(sampleForecast()), 35);
    const headers = groupHeaders({
      ...read,
      snow: { ...read.snow, range: null },
      temperature: { ...read.temperature, range: null },
      depth: { models: read.depth!.models.map((m) => ({ ...m, value: null, text: null })) },
      snowfall: { ...read.snowfall, range: null },
      freezing: { models: [], range: null, sent: true },
      sky: { word: null, precipChance: null, humidity: null, visibility: null },
      wind: { speed: null, direction: null, gust: "gusts not given", gusts: [] },
    });
    expect(Object.values(headers).map((h) => h.reading)).toEqual([
      null,
      null,
      null,
      null,
      null,
      null,
      null,
    ]);
    expect(headers.freezing.note).toBe("Past these models' range");
    expect(headers.wind.note).toBe("Direction not given");
  });
});

describe("night", () => {
  const rise = (date: string) => `${date}T07:20:00-07:00`;
  const set = (date: string) => `${date}T16:50:00-07:00`;

  it("GivenThreeDays_WhenNightIsWorkedOut_ThenItRunsFromEachSunsetToTheNextSunrise", () => {
    const times = hoursFor(3);
    const dates = ["2026-12-28", "2026-12-29", "2026-12-30"];
    const spans = nightSpans(times, dates.map(rise), dates.map(set));
    expect(spans).toHaveLength(4);
    // Before the first sunrise, each night, and after the last sunset to the chart's end.
    expect(spans[0]).toEqual([0, 7 + 20 / 60]);
    expect(spans[1]![0]).toBeCloseTo(16 + 50 / 60);
    expect(spans[1]![1]).toBeCloseTo(24 + 7 + 20 / 60);
    expect(spans[3]![0]).toBeCloseTo(48 + 16 + 50 / 60);
    expect(spans[3]![1]).toBe(72);
  });

  it("GivenAMissingSunset_WhenNightIsWorkedOut_ThenThatNightIsLeftOutNotGuessed", () => {
    const times = hoursFor(3);
    const dates = ["2026-12-28", "2026-12-29", "2026-12-30"];
    const spans = nightSpans(times, dates.map(rise), [set(dates[0]!), null, set(dates[2]!)]);
    expect(spans).toHaveLength(3);
    expect(spans.some(([a]) => a > 40 && a < 48)).toBe(false);
  });

  it("GivenNoSunData_WhenNightIsWorkedOut_ThenThereAreNoColumns", () => {
    expect(nightSpans(hoursFor(2))).toEqual([]);
    expect(nightSpans([], ["2026-12-28T07:20:00-07:00"], [])).toEqual([]);
    expect(nightSpans(["not a time"], [rise("2026-12-28")], [set("2026-12-28")])).toEqual([]);
  });

  it("GivenADaylightSavingChange_WhenNightIsWorkedOut_ThenEachTimesOwnOffsetPlacesIt", () => {
    // Fall back on 2026-11-01 in Denver: 25 local hours, 1 AM twice.
    const times = [
      ...Array.from({ length: 2 }, (_, h) => `2026-11-01T0${h}:00:00-06:00`),
      ...Array.from(
        { length: 23 },
        (_, h) => `2026-11-01T${String(h + 1).padStart(2, "0")}:00:00-07:00`,
      ),
    ];
    const spans = nightSpans(times, ["2026-11-01T06:31:00-07:00"], ["2026-11-01T16:58:00-07:00"]);
    // Sunrise is 7.5 hours after the first hour, not 6.5, because the clock went back once.
    expect(spans[0]![1]).toBeCloseTo(7 + 31 / 60);
    expect(spans[1]![0]).toBeCloseTo(17 + 58 / 60);
  });

  it("GivenARange_WhenNightsAreCut_ThenOnlyThoseInsideItStayAndTheLastStopsAtItsEnd", () => {
    expect(
      nightsWithin(
        [
          [0, 7],
          [17, 31],
          [41, 55],
          [65, 79],
        ],
        48,
      ),
    ).toEqual([
      [0, 7],
      [17, 31],
      [41, 48],
    ]);
  });
});

describe("day band words", () => {
  it("GivenFourteenDays_WhenADayIsWritten_ThenItIsTwoLettersAndTheDayNumber", () => {
    expect(dayBandWords("2026-12-29", true)).toEqual(["Tu", "29"]);
    expect(dayBandWords("2027-01-03", true)).toEqual(["Su", "3"]);
  });

  it("GivenThreeOrSevenDays_WhenADayIsWritten_ThenItKeepsTheMonth", () => {
    expect(dayBandWords("2026-12-29", false)).toEqual(["Tue", "Dec 29"]);
  });
});

describe("the range the charts open with (MEDI-706)", () => {
  const dates = Array.from({ length: 14 }, (_, i) => `2026-02-${String(i + 1).padStart(2, "0")}`);

  it("GivenNoChosenDay_ThenTheSavedRange", () => {
    expect(firstRange(null, dates, null)).toBeNull();
    expect(firstRange(3, dates, null)).toBe(3);
  });

  it("GivenADayPastTheSavedRange_ThenTheSmallestRangeThatShowsIt", () => {
    expect(firstRange(3, dates, "2026-02-05")).toBe(7);
    expect(firstRange(7, dates, "2026-02-10")).toBe(14);
    expect(firstRange(14, dates, "2026-02-02")).toBe(14);
  });

  it("GivenNothingSaved_ThenTheWidthDecidesUnlessTheDayIsPastThreeDays", () => {
    expect(firstRange(null, dates, "2026-02-02")).toBeNull();
    expect(firstRange(null, dates, "2026-02-05")).toBe(7);
    expect(firstRange(null, dates, "2026-03-05")).toBeNull();
  });
});

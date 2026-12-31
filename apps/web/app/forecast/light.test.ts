import { describe, expect, it } from "vitest";
import { toDayCards } from "./day-strip";
import type { ApiForecast, ApiHourlyModel, Value } from "./forecast";
import {
  daytimeHours,
  forecastLight,
  hourLightWord,
  lightCells,
  lightDetail,
  lightOver,
  LONGEST_DAY_LIGHT,
  type HourLight,
  type LightValues,
} from "./light";
import { sampleForecast } from "./sample";

/** Ten daytime hours of a dry day at 50% cloud, with clear air: Mixed sun. Each test changes a part. */
const HOURS = 10;
const all = Array.from({ length: HOURS }, (_, i) => i);
const fill = (value: Value): Value[] => all.map(() => value);
/** `value` in the first `count` hours, `rest` in the others. */
const first = <T>(count: number, value: T, rest: T): T[] =>
  all.map((i) => (i < count ? value : rest));
const DRY: LightValues = {
  cloud: [fill(50)],
  wet: first(0, true, false),
  low: fill(0),
  mid: fill(0),
  humidity: fill(50),
  visibility: fill(50_000),
};
const NO_CONDITIONS = { low: [], mid: [], humidity: [], visibility: [] };
const day = (change: Partial<LightValues>) => lightOver({ ...DRY, ...change }, all);
const word = (change: Partial<LightValues>) => day(change)?.light;
/** Low cloud and humidity that make an hour socked in. */
const FOG = { low: fill(80), humidity: fill(95) };

describe("lightOver, a day", () => {
  it.each([
    ["low cloud 80%, humidity 95%", FOG, "socked-in"],
    ["low cloud 79%", { ...FOG, low: fill(79) }, "flat-light"],
    ["humidity 94%", { ...FOG, humidity: fill(94) }, "flat-light"],
    ["visibility 5,279 ft", { low: fill(80), visibility: fill(5279) }, "socked-in"],
    ["visibility 5,280 ft", { low: fill(80), visibility: fill(5280) }, "flat-light"],
    ["5 of 10 socked hours", { ...FOG, low: first(5, 80, 0) }, "socked-in"],
    ["4 of 10 socked hours", { ...FOG, low: first(4, 80, 0) }, "mixed-sun"],
    ["cloud 70%", { cloud: [fill(70)] }, "flat-light"],
    ["cloud 69%", { cloud: [fill(69)] }, "mixed-sun"],
    ["snow or rain in 5 of 10 hours", { wet: first(5, true, false) }, "flat-light"],
    ["snow or rain in 4 of 10 hours", { wet: first(4, true, false) }, "mixed-sun"],
    ["middle and low cloud of 60%", { mid: fill(35), low: fill(25) }, "flat-light"],
    ["middle and low cloud of 59%", { mid: fill(35), low: fill(24) }, "mixed-sun"],
    ["cloud 19%", { cloud: [fill(19)] }, "bluebird"],
    ["cloud 20%", { cloud: [fill(20)] }, "mixed-sun"],
    ["cloud 5% and one wet hour", { cloud: [fill(5)], wet: first(1, true, false) }, "mixed-sun"],
  ] as const)("Given_%s_ThenTheWordIsTheFirstThatFits", (_, change, expected) => {
    expect(word(change as Partial<LightValues>)).toBe(expected);
  });

  it("GivenADayThatFitsSeveralWords_WhenDecided_ThenSockedInWinsThenFlatLight", () => {
    expect(word({ ...FOG, cloud: [fill(5)] })).toBe("socked-in");
    expect(word({ cloud: [fill(5)], wet: first(5, true, false) })).toBe("flat-light");
  });

  it("GivenNoConditions_WhenDecided_ThenTheSockedInStepIsSkippedAndAWordStillShows", () => {
    expect(word({ ...NO_CONDITIONS, cloud: [fill(100)] })).toBe("flat-light");
    expect(word({ ...NO_CONDITIONS })).toBe("mixed-sun");
    expect(word({ ...NO_CONDITIONS, cloud: [fill(5)] })).toBe("bluebird");
    // Low cloud alone doesn't say whether you are in it.
    expect(word({ low: fill(100), humidity: [], visibility: [] })).toBe("flat-light");
  });

  it("GivenConditionsWithAGap_WhenDecided_ThenAnHourWithoutThemCountsAsNotSockedIn", () => {
    // Half the daytime is known to be socked in, whatever the other hours were.
    expect(word({ low: first(5, 80, null), humidity: fill(95) })).toBe("socked-in");
    expect(word({ low: fill(80), humidity: first(5, 95, null), visibility: [] })).toBe("socked-in");
    // Four of ten is short of half, though every hour with a value is socked in.
    expect(word({ low: first(4, 80, null), humidity: fill(95) })).toBe("mixed-sun");
  });

  it("GivenMiddleOrLowCloudWithAGap_WhenDecided_ThenTheirTestIsSkipped", () => {
    expect(word({ mid: first(9, 100, null) })).toBe("mixed-sun");
    expect(word({ low: first(9, 100, null) })).toBe("mixed-sun");
  });

  it("GivenSeveralModels_WhenDecided_ThenTheCloudIsTheMeanOfTheirMeansInWholePercent", () => {
    expect(day({ cloud: [first(5, 100, 50), fill(66)] })).toEqual({
      light: "flat-light",
      // (75 + 66) / 2 is 70.5.
      cloud: 71,
      split: false,
    });
    // 69.5% reads "70% cloud", so it is judged as 70 too: the word and the number agree.
    expect(day({ cloud: [fill(69), fill(70)] })).toMatchObject({ light: "flat-light", cloud: 70 });
  });

  it("GivenAModelWithAGap_WhenDecided_ThenItIsLeftOutAndWithNoModelLeftThereIsNoLight", () => {
    const gap = first(1, null, 100);
    expect(day({ cloud: [gap, fill(10)] })).toEqual({ light: "bluebird", cloud: 10, split: false });
    expect(day({ cloud: [gap] })).toBeNull();
    expect(day({ cloud: [] })).toBeNull();
    expect(lightOver(DRY, [])).toBeNull();
  });

  it("GivenTheHighestAndLowestModel_WhenTheyDifferBy40Points_ThenTheModelsAreSplit", () => {
    expect(day({ cloud: [fill(30), fill(50), fill(70)] })!.split).toBe(true);
    expect(day({ cloud: [fill(31), fill(50), fill(70)] })!.split).toBe(false);
  });
});

describe("lightOver, one hour", () => {
  it("GivenOneHour_WhenDecided_ThenTheSameCutPointsApplyToItAlone", () => {
    const values: LightValues = {
      cloud: [[19, 20, 69, 70, 5, 5, null]],
      wet: [false, false, false, false, true, false, false],
      low: [0, 0, 0, 0, 0, 80, 80],
      mid: [0, 0, 0, 0, 0, 0, 0],
      humidity: [50, 50, 50, 50, 50, 95, 95],
      visibility: [],
    };
    expect([0, 1, 2, 3, 4, 5, 6].map((i) => lightOver(values, [i])?.light ?? null)).toEqual([
      "bluebird",
      "mixed-sun",
      "mixed-sun",
      "flat-light",
      "flat-light",
      "socked-in",
      null,
    ]);
  });
});

const TIMES = Array.from(
  { length: 24 },
  (_, h) => `2026-03-01T${String(h).padStart(2, "0")}:00:00-07:00`,
);
const DATES = ["2026-03-01"];
const hoursWhere = (flags: boolean[]) => flags.flatMap((is, i) => (is ? [i] : []));

describe("daytimeHours", () => {
  it("GivenSunriseAndSunset_WhenAsked_ThenAnHourFromSunriseUpToSunsetIsDaytime", () => {
    const flags = daytimeHours(TIMES, {
      dates: DATES,
      sunrise: ["2026-03-01T07:00:00-07:00"],
      sunset: ["2026-03-01T17:00:00-07:00"],
    });
    expect(hoursWhere(flags)).toEqual([7, 8, 9, 10, 11, 12, 13, 14, 15, 16]);
  });

  it("GivenEitherIsMissing_WhenAsked_ThenDaytimeIs6AmTo6PmLocal", () => {
    const sixToSix = [6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17];
    const sunrise = ["2026-03-01T07:00:00-07:00"];
    for (const daily of [
      { dates: DATES },
      { dates: DATES, sunrise, sunset: [null] },
      { dates: [], sunrise, sunset: sunrise },
    ]) {
      expect(hoursWhere(daytimeHours(TIMES, daily))).toEqual(sixToSix);
    }
  });
});

/** One date with the given models, each at one cloud value all day, and no sunrise or conditions. */
function oneDay(clouds: Record<string, number>, change: Partial<ApiHourlyModel> = {}): ApiForecast {
  const series = (v: Value) => TIMES.map(() => v);
  const ids = Object.keys(clouds);
  const { conditions: _dropped, ...rest } = sampleForecast();
  void _dropped;
  return {
    ...rest,
    models: ids.map((id) => ({ id, name: id, primary: false, inConsensus: id !== "NcepAigfs025" })),
    hourly: {
      times: TIMES,
      models: ids.map((model) => ({
        model,
        temperature: series(20),
        precipitation: series(0),
        snowWater: series(0),
        rainWater: series(0),
        snowfall: series(0),
        windSpeed: series(5),
        windGust: series(9),
        windDirection: series(270),
        snowDepth: series(1),
        cloudCover: series(clouds[model]!),
        ...change,
      })),
    },
    daily: {
      dates: DATES,
      models: ids.map((model) => ({ model, partial: [false], snowfall: [0] })),
    },
  };
}

describe("forecastLight", () => {
  it("GivenAForecast_WhenBuilt_ThenDaytimeHoursHaveAWordAndNightHoursSayNight", () => {
    const { hours, days } = forecastLight(oneDay({ GfsSeamless: 10 }));
    expect(hours[5]).toBe("night");
    expect(hours[6]).toBe("bluebird");
    expect(hours[17]).toBe("bluebird");
    expect(hours[18]).toBe("night");
    expect(days).toEqual([
      { date: "2026-03-01", light: { light: "bluebird", cloud: 10, split: false } },
    ]);
  });

  it("GivenAigfs_WhenBuilt_ThenItIsLeftOutOfTheCloudAndTheSplit", () => {
    const { days } = forecastLight(oneDay({ GfsSeamless: 10, NcepAigfs025: 100 }));
    expect(days[0]!.light).toEqual({ light: "bluebird", cloud: 10, split: false });
  });

  it("GivenSnowOrRainFalling_WhenBuilt_ThenTheHourAndTheDayAreFlatLight", () => {
    const wet = (change: Partial<ApiHourlyModel>) =>
      forecastLight(oneDay({ GfsSeamless: 10 }, change));
    const falling = TIMES.map(() => 0.05);
    for (const { hours, days } of [wet({ snowfall: falling }), wet({ rainWater: falling })]) {
      expect(hours[12]).toBe("flat-light");
      expect(days[0]!.light!.light).toBe("flat-light");
    }
  });

  it("GivenNoCloudFromAnyModel_WhenBuilt_ThenDaytimeHasNoLightAndTheCardHasNone", () => {
    const forecast = oneDay({ GfsSeamless: 10 });
    for (const m of forecast.hourly.models) delete m.cloudCover;
    const { hours, days } = forecastLight(forecast);
    expect([hours[5], hours[12]]).toEqual(["night", null]);
    expect(days[0]!.light).toBeNull();
    expect(toDayCards(forecast)[0]!.light).toBeNull();
  });

  it("GivenTheSample_WhenBuilt_ThenEachCardHasItsOwnDatesLight", () => {
    const forecast = sampleForecast();
    const { days } = forecastLight(forecast);
    const cards = toDayCards(forecast);
    expect(cards.map(({ date, light }) => ({ date, light }))).toEqual(days);
    expect(new Set(days.map((d) => d.light!.light)).size).toBeGreaterThan(1);
  });
});

describe("lightCells", () => {
  const N: HourLight = "night";
  const [B, M, F, S] = ["bluebird", "mixed-sun", "flat-light", "socked-in"] as const;
  const cell = (...hours: HourLight[]) => lightCells([{ from: 0, to: hours.length }], hours)[0]!;

  it("GivenThreeHours_WhenOneLightIsMostCommon_ThenTheCellTakesIt", () => {
    expect(cell(B, B, S)).toEqual({ from: 0, to: 3, light: B });
    // Night hours and hours with no data have no say.
    expect(cell(N, N, M).light).toBe(M);
    expect(cell(null, null, F).light).toBe(F);
  });

  it("GivenATie_WhenCounted_ThenTheWorseLightWins", () => {
    expect(cell(B, M, F).light).toBe(F);
    expect(cell(S, S, B, B).light).toBe(S);
    expect(cell(M, B).light).toBe(M);
  });

  it("GivenOnlyNightHours_WhenCounted_ThenItIsANightCell", () => {
    expect(cell(N, N, N).light).toBe("night");
  });

  it("GivenDaytimeWithNoData_WhenCounted_ThenTheCellIsEmptyAndNotNight", () => {
    expect(cell(N, null, null).light).toBeNull();
    expect(lightCells([{ from: 0, to: 3 }], [])[0]!.light).toBeNull();
  });

  it("GivenA12HourCell_WhenHalfOfItIsNight_ThenOnlyItsDaytimeHoursCount", () => {
    const hours: HourLight[] = [
      N,
      N,
      N,
      N,
      N,
      N,
      N,
      F,
      B,
      B,
      B,
      F,
      M,
      M,
      M,
      M,
      M,
      N,
      N,
      N,
      N,
      N,
      N,
      N,
    ];
    const cells = lightCells(
      [
        { from: 0, to: 12 },
        { from: 12, to: 24 },
      ],
      hours,
    );
    expect(cells.map((c) => c.light)).toEqual([B, M]);
  });
});

describe("the words", () => {
  it("GivenADaysLight_WhenWritten_ThenItHasTheCloudAndSaysWhenTheModelsAreSplit", () => {
    expect(lightDetail({ cloud: 80, split: false })).toBe(", 80% cloud");
    expect(lightDetail({ cloud: 80, split: true })).toBe(", 80% cloud, models split");
    expect(LONGEST_DAY_LIGHT).toContain("Socked in, 100% cloud, models split");
  });

  it("GivenAnHoursLight_WhenRead_ThenItIsTheWordNightOrADash", () => {
    expect(hourLightWord("flat-light")).toBe("Flat light");
    expect(hourLightWord("night")).toBe("night");
    expect(hourLightWord(null)).toBeNull();
    expect(hourLightWord(undefined)).toBeNull();
  });
});

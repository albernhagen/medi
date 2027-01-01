import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import {
  barNote,
  barTop,
  clockTime,
  daySky,
  localDate,
  skyOf,
  snowBar,
  snowRangeText,
  sunTimes,
  toDayCards,
  STRIP_DAYS,
} from "./day-strip";
import type { ApiForecast, Value } from "./forecast";
import { sampleForecast, withRunEnding } from "./sample";
import { stakeHourOn } from "./stake";

const sample = sampleForecast();
const NOW = new Date("2026-02-20T00:30:00Z");

/** Two models over three days; each test changes what it needs. */
function twoModels(): ApiForecast {
  const dates = ["2026-03-01", "2026-03-02", "2026-03-03"];
  const times = dates.flatMap((d) =>
    Array.from({ length: 24 }, (_, h) => `${d}T${String(h).padStart(2, "0")}:00:00-07:00`),
  );
  const daily = (model: string, snowfall: Value[], partial = [false, false, false]) => ({
    model,
    partial,
    snowfall,
    high: [30, 28, 26],
    low: [10, 12, 14],
    maxWindGust: [20, 30, 40],
  });
  const { conditions: _codes, ...rest } = sample;
  void _codes;
  return {
    ...rest,
    models: [
      { id: "NcepNbmConus", name: "NBM", primary: true, kind: "blend", inConsensus: true },
      { id: "GfsSeamless", name: "GFS", primary: false, kind: "conventional", inConsensus: true },
    ],
    hourly: { times, models: [] },
    daily: {
      dates,
      models: [daily("NcepNbmConus", [5, 0, 2]), daily("GfsSeamless", [9, 0.1, 4])],
    },
  };
}

describe("toDayCards", () => {
  it("GivenTheSample_WhenBuilt_ThenOneCardPerFullyCoveredDayWithEveryValue", () => {
    const cards = toDayCards(sample);
    expect(cards.map((c) => c.date)).toEqual(sample.daily.dates);
    const friday = cards.find((c) => c.date === "2026-02-20")!;
    expect(friday.weekday).toBe("Fri");
    expect(friday.dateText).toBe("Feb 20");
    expect(friday.dayWords).toBe("Friday, February 20");
    expect(friday.snowText).toMatch(/^\d+(\.\d)?–\d+″$/);
    expect(friday.bar).not.toBeNull();
    expect(friday.sky).toBe("Snow");
    expect(friday.highF).not.toBeNull();
    expect(friday.lowF).not.toBeNull();
    expect(friday.gustMph).not.toBeNull();
    expect(friday.of).toBe(sample.models.filter((m) => m.inConsensus !== false).length);
  });

  it("GivenASnowyDay_WhenBuilt_ThenItsCardHasOneSnowTypeAndADayWithTooLittleSnowHasNone", () => {
    const cards = toDayCards(sample);
    const type = (date: string) => cards.find((c) => c.date === date)!.type;
    // 4.2″ of snow from 0.47″ of water, and one model of five with rain.
    expect(type("2026-02-20")).toEqual({
      word: "Dense",
      line: "0.47″ of water at about 9 to 1 makes 4.2″ of snow",
      ratio: 9,
    });
    expect(type("2026-02-19")).toBeNull();
    expect(type("2026-02-21")).toBeNull();
  });

  it("GivenRainInEveryModel_WhenBuilt_ThenTheCardSaysRainAndSnowOrRain", () => {
    const models = sample.hourly.models.map((m) => ({
      ...m,
      rainWater: m.rainWater.map((v) => (v === null ? null : v + 0.02)),
    }));
    const cards = toDayCards({ ...sample, hourly: { ...sample.hourly, models } });
    expect(cards.find((c) => c.date === "2026-02-20")!.type!.word).toBe("Rain and snow");
    const dry = cards.find((c) => c.date === "2026-02-22")!;
    expect(dry.snowText).toBe("No snow");
    expect(dry.type).toEqual({ word: "Rain", line: "0.48″ of rain and no snow" });
  });

  it("GivenFourteenSnowyDays_WhenBuilt_ThenDaysEightToFourteenShowSnowBarAndTypeLikeDaysOneToSeven", () => {
    const friday = toDayCards(sample).find((c) => c.date === "2026-02-20")!;
    const from = sample.daily.dates.indexOf("2026-02-20");
    const hours = sample.hourly.times.flatMap((t, i) => (t.startsWith("2026-02-20") ? [i] : []));
    const dates = Array.from({ length: 14 }, (_, d) => `2026-03-${String(d + 1).padStart(2, "0")}`);
    // The sample's snowy Friday, 14 times over.
    const repeat = <T extends object>(part: T, at: number[]): T =>
      Object.fromEntries(
        Object.entries(part).map(([key, value]) => [
          key,
          Array.isArray(value) ? dates.flatMap(() => at.map((i) => value[i])) : value,
        ]),
      ) as T;
    const cards = toDayCards({
      ...sample,
      hourly: {
        ...sample.hourly,
        times: dates.flatMap((date) =>
          hours.map((i) => sample.hourly.times[i]!.replace("2026-02-20", date)),
        ),
        models: sample.hourly.models.map((m) => repeat(m, hours)),
      },
      daily: { dates, models: sample.daily.models.map((m) => repeat(m, [from])) },
    });
    expect(cards.map((c) => c.date)).toEqual(dates);
    for (const card of cards) {
      expect(card.snowText).toBe(friday.snowText);
      expect(card.bar).toEqual(friday.bar);
      expect(card.type).toEqual(friday.type);
      expect(card.models).toBe(friday.models);
    }
  });

  it("GivenSkewedModelSnow_WhenBuilt_ThenTheCardsMiddleIsTheAverageNotTheMedian", () => {
    const f = twoModels();
    f.models.push({
      id: "EcmwIfs",
      name: "ECMWF",
      primary: false,
      kind: "conventional",
      inConsensus: true,
    });
    f.daily.models.push({ ...f.daily.models[0]!, model: "EcmwIfs", snowfall: [1, 0, 0] });
    f.daily.models[0]!.snowfall = [2, 0, 0];
    f.daily.models[1]!.snowfall = [9, 0, 0];
    const [first] = toDayCards(f);
    // 1, 2 and 9 in: the average is 4 and the median 2.
    expect(first!.snow).toEqual({ low: 1, middle: 4, high: 9 });
  });

  it("GivenAModelsPartialDay_WhenBuilt_ThenThatDayLeavesItOutOfTheRangeValuesAndCount", () => {
    const f = twoModels();
    f.daily.models[1]!.partial = [false, false, true];
    f.daily.models[1]!.high = [30, 28, 99];
    const third = toDayCards(f)[2]!;
    expect(third.models).toBe(1);
    expect(third.of).toBe(2);
    expect(third.snow).toEqual({ low: 2, middle: 2, high: 2 });
    expect(third.snowText).toBe("2″");
    expect(third.highF).toBe(26);
    // Both models reach the first day.
    const first = toDayCards(f)[0]!;
    expect(first.models).toBe(2);
    expect(first.snowText).toBe("5–9″");
    expect(first.highF).toBe(30);
    expect(first.gustMph).toBe(20);
  });

  it("GivenADayNoModelFullyCovers_WhenBuilt_ThenItHasNoCard", () => {
    const f = twoModels();
    for (const m of f.daily.models) m.partial = [false, false, true];
    expect(toDayCards(f).map((c) => c.date)).toEqual(["2026-03-01", "2026-03-02"]);
    // A day with no snow value is no cover either.
    const g = twoModels();
    for (const m of g.daily.models) m.snowfall[1] = null;
    expect(toDayCards(g).map((c) => c.date)).toEqual(["2026-03-01", "2026-03-03"]);
  });

  it("GivenAModelOutOfConsensus_WhenBuilt_ThenItIsNotCountedOrInTheRange", () => {
    const f = twoModels();
    f.models[1]!.inConsensus = false;
    const first = toDayCards(f)[0]!;
    expect(first.models).toBe(1);
    expect(first.of).toBe(1);
    expect(first.snowText).toBe("5″");
  });

  it("GivenSixteenDates_WhenBuilt_ThenAtMostFourteenCards", () => {
    const f = twoModels();
    const dates = Array.from({ length: 16 }, (_, i) => `2026-03-${String(i + 1).padStart(2, "0")}`);
    f.daily = {
      dates,
      models: f.daily.models.map((m) => ({
        model: m.model,
        partial: dates.map(() => false),
        snowfall: dates.map(() => 1),
      })),
    };
    const cards = toDayCards(f);
    expect(cards).toHaveLength(STRIP_DAYS);
    // An API from before MEDI-275 sends no high, low or gust: a dash, not 0.
    expect(cards[0]!.highF).toBeNull();
    expect(cards[0]!.gustMph).toBeNull();
    expect(cards[0]!.sky).toBeNull();
  });

  it("GivenAModelWhoseRunEnds_WhenBuilt_ThenItsLastDaysCountOneModelFewer", () => {
    const ended = withRunEnding(sample, "GfsSeamless", 30);
    const cards = toDayCards(ended);
    const all = toDayCards(sample);
    expect(cards[0]!.models).toBe(all[0]!.models);
    expect(cards[1]!.models).toBe(all[1]!.models - 1);
    expect(cards.at(-1)!.models).toBe(all.at(-1)!.models - 1);
  });
});

describe("snow range and bar", () => {
  it("GivenEachRange_WhenWritten_ThenLowestToHighestOrNoSnow", () => {
    expect(snowRangeText({ low: 5.2, middle: 7, high: 8.6 })).toBe("5–9″");
    expect(snowRangeText({ low: 0.4, middle: 1, high: 1.6 })).toBe("0.4–2″");
    expect(snowRangeText({ low: 6.1, middle: 6.2, high: 6.4 })).toBe("6″");
    expect(snowRangeText({ low: 0, middle: 0.1, high: 0.29 })).toBe("No snow");
    expect(snowRangeText({ low: 0, middle: 0.1, high: 0.3 })).toBe("0–0.3″");
  });

  it("GivenARange_WhenDrawn_ThenItGrowsFromZeroToTheLowAndHighEndsOfTheScale", () => {
    expect(snowBar({ low: 2, middle: 3, high: 5 }, 10)).toEqual({ low: 20, high: 50 });
    expect(snowBar({ low: 16, middle: 30, high: 40 }, 40)).toEqual({ low: 40, high: 100 });
    expect(snowBar({ low: 0, middle: 1, high: 3 }, 10)).toEqual({ low: 0, high: 30 });
    expect(snowBar({ low: 0, middle: 0, high: 0.2 }, 10)).toBeNull();
  });

  it("GivenTheDaysRanges_WhenScaled_ThenTheTopIsTheLargestHighRoundedUpTo5AndAtLeast10", () => {
    const top = (...highs: number[]) => barTop(highs.map((high) => ({ low: 0, middle: 0, high })));
    expect(top(0, 0)).toBe(10);
    expect(top(3, 6)).toBe(10);
    expect(top(10)).toBe(10);
    expect(top(10.2, 4)).toBe(15);
    expect(top(15, 12)).toBe(15);
    expect(top(5, 40, 7)).toBe(40);
    expect(top(41)).toBe(45);
    expect(barNote(15)).toBe(
      "The bar is that day's snow: solid to the lowest model, lighter to the highest. " +
        "Every day is on the same scale, 0 to 15″.",
    );
  });

  it("GivenABiggestHighOnAStepOf5_WhenBuilt_ThenEveryBarIsOnOneScaleAndTheBiggestFillsIt", () => {
    const f = twoModels();
    f.daily.models[0]!.snowfall = [2, 3, 16];
    f.daily.models[1]!.snowfall = [6, 7, 40];
    expect(toDayCards(f).map((c) => c.bar)).toEqual([
      { low: 5, high: 15 },
      { low: 7.5, high: 17.5 },
      { low: 40, high: 100 },
    ]);
  });

  it("GivenABiggestHighBetweenStepsOf5_WhenBuilt_ThenItsBarIsTheLongestAndInProportionToTheTop", () => {
    const f = twoModels();
    f.daily.models[0]!.snowfall = [2, 3, 16];
    f.daily.models[1]!.snowfall = [6, 7, 12];
    // The top is 20″, so 16″ fills 80% of the track.
    expect(toDayCards(f).map((c) => c.bar)).toEqual([
      { low: 10, high: 30 },
      { low: 15, high: 35 },
      { low: 60, high: 80 },
    ]);
  });
});

describe("sky word", () => {
  const hours = (codes: Value[]) =>
    codes.map((code, h) => ({ time: `2026-03-01T${String(h).padStart(2, "0")}:00`, code }));

  it("GivenEachWeatherCode_WhenRead_ThenGivesItsWord", () => {
    expect([0, 1, 2, 3, 45, 71, 75, 86, 61, 81, 95].map(skyOf)).toEqual([
      "Sunny",
      "Sunny",
      "Partly cloudy",
      "Cloudy",
      "Cloudy",
      "Snow",
      "Snow",
      "Snow",
      "Rain",
      "Rain",
      "Rain",
    ]);
    expect(skyOf(42)).toBeNull();
  });

  it("GivenThreeSnowHours_WhenJudged_ThenTheDayIsSnow", () => {
    expect(daySky(hours([...Array(21).fill(0), 73, 73, 73]))).toBe("Snow");
    expect(daySky(hours([...Array(21).fill(0), 61, 61, 61]))).toBe("Rain");
  });

  it("GivenTwoSnowHours_WhenJudged_ThenTheDaytimeSkyWins", () => {
    // Clear nights, a cloudy day with two snow showers at 10 and 11 AM.
    const codes: Value[] = Array.from({ length: 24 }, (_, h) => (h >= 6 && h < 18 ? 3 : 0));
    codes[10] = 71;
    codes[11] = 71;
    expect(daySky(hours(codes))).toBe("Cloudy");
    expect(daySky(hours(Array(24).fill(1)))).toBe("Sunny");
  });

  // The API picks the same word for Claude's get_forecast, in apps/api/internal/weather/daily_consensus.go.
  // Its test reads the same file.
  it("GivenTheDaysTheApisTestHas_WhenJudged_ThenTheWordsAreTheSame", () => {
    const { days, codes } = JSON.parse(
      readFileSync(
        new URL("../../../api/internal/weather/testdata/day_card_sky.json", import.meta.url),
        "utf8",
      ),
    ) as {
      days: { name: string; codes: Value[]; sky: string | null }[];
      codes: Record<string, string | null>;
    };
    expect(days.length).toBeGreaterThan(0);
    for (const day of days) expect(daySky(hours(day.codes)), day.name).toBe(day.sky);
    for (const [code, sky] of Object.entries(codes)) expect(skyOf(Number(code)), code).toBe(sky);
  });

  it("GivenNoCodes_WhenJudged_ThenThereIsNoWord", () => {
    expect(daySky(hours(Array(24).fill(null)))).toBeNull();
    expect(daySky([])).toBeNull();
  });
});

describe("today's sun", () => {
  it("GivenTodaysSunriseAndSunset_WhenWritten_ThenTheyAreOneSentence", () => {
    expect(sunTimes(sample, NOW, "America/Denver")).toBe(
      "Today the sun rises at 7:02 AM and sets at 5:48 PM.",
    );
  });

  it("GivenNoSunTimesForToday_WhenWritten_ThenThereIsNoSentence", () => {
    const later = new Date("2026-03-30T12:00:00Z");
    expect(sunTimes(sample, later, "America/Denver")).toBeNull();
    const { sunrise: _rise, ...daily } = sample.daily;
    void _rise;
    expect(sunTimes({ ...sample, daily }, NOW, "America/Denver")).toBeNull();
  });

  it("GivenATimeAndAZone_WhenRead_ThenItIsLocal", () => {
    expect(clockTime("2026-02-19T06:58:00-07:00")).toBe("6:58 AM");
    expect(clockTime("2026-02-19T12:05:00-07:00")).toBe("12:05 PM");
    // 00:30 UTC on Feb 20 is still Feb 19 in Denver.
    expect(localDate(NOW, "America/Denver")).toBe("2026-02-19");
  });
});

describe("stakeHourOn", () => {
  const times = sample.hourly.times;

  it("GivenADayInTheCharts_WhenPressed_ThenTheStakeGoesTo3Pm", () => {
    expect(times[stakeHourOn(times, "2026-02-21")!]).toBe("2026-02-21T15:00:00-07:00");
  });

  it("GivenADayPastTheCharts_WhenPressed_ThenTheStakeStays", () => {
    expect(stakeHourOn(times, "2026-03-05")).toBeNull();
  });

  it("GivenADayWithout3Pm_WhenPressed_ThenItsNearestHour", () => {
    const short = [
      "2026-03-01T22:00:00-07:00",
      "2026-03-01T23:00:00-07:00",
      "2026-03-02T00:00:00-07:00",
    ];
    expect(stakeHourOn(short, "2026-03-01")).toBe(0);
  });
});

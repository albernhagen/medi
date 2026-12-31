import { describe, expect, it } from "vitest";
import { toHourly, type HourlyForecast } from "./forecast";
import {
  blockAt,
  blockSum,
  elevationLabel,
  feelsLikeText,
  feetText,
  freezingModels,
  gustModels,
  hourBlocks,
  isZeroReading,
  noGustNote,
  skyCells,
  skyDetails,
  skyReading,
  skyWord,
  snowBlocks,
  snowBlockWords,
  visibilityText,
} from "./hourly-charts";
import { sampleForecast } from "./sample";
import { readingsAt } from "./stake";

/** Local times from `startHour` on 2026-12-28, one an hour. */
const hoursFrom = (startHour: number, count: number) =>
  Array.from({ length: count }, (_, i) => {
    const h = startHour + i;
    const day = 28 + Math.floor(h / 24);
    return `2026-12-${day}T${String(h % 24).padStart(2, "0")}:00:00-07:00`;
  });

const hourly = toHourly(sampleForecast());

describe("hour blocks", () => {
  it("GivenAForecastStartingMidBlock_WhenCut_ThenBlocksStartAtLocalHoursDivisibleBySix", () => {
    expect(hourBlocks(hoursFrom(3, 12), 6)).toEqual([
      { from: 0, to: 3 },
      { from: 3, to: 9 },
      { from: 9, to: 12 },
    ]);
    expect(hourBlocks([], 6)).toEqual([]);
  });

  it("GivenAnHour_WhenItsBlockIsFound_ThenTheBlockHoldingItComesBack", () => {
    const blocks = hourBlocks(hoursFrom(0, 12), 6);
    expect(blockAt(blocks, 7)).toEqual({ from: 6, to: 12 });
    expect(blockAt(blocks, 40)).toBeNull();
  });

  it("GivenAGap_WhenSummed_ThenTheBlockIsNullNeverZero", () => {
    expect(blockSum([0.1, 0.2, 0.3], { from: 0, to: 3 })).toBeCloseTo(0.6);
    expect(blockSum([0.1, null, 0.3], { from: 0, to: 3 })).toBeNull();
  });
});

describe("snowfall per 6 hours", () => {
  it("GivenTheSample_WhenBlocked_ThenEachBlockHasTheLowestAndHighestModelInConsensus", () => {
    const blocks = snowBlocks(hourly);
    expect(blocks[0]).toMatchObject({ from: 0, to: 6 });
    for (const block of blocks) {
      if (block.low === null) continue;
      const snows = block.models.filter((m) => m.model.inConsensus).map((m) => m.snow);
      expect(block.low).toBe(Math.min(...snows));
      expect(block.high).toBe(Math.max(...snows));
    }
  });

  it("GivenAModelWithAGapInABlock_WhenBlocked_ThenItIsLeftOutOfThatBlockNotCountedAsZero", () => {
    const gappy: HourlyForecast = {
      ...hourly,
      models: hourly.models.map((m, k) =>
        k === 0
          ? { ...m, hours: m.hours.map((h, i) => (i === 2 ? { ...h, snowfall: null } : h)) }
          : m,
      ),
    };
    const first = snowBlocks(gappy)[0]!;
    expect(first.models.map((m) => m.model.id)).not.toContain(hourly.models[0]!.id);
    expect(first.models).toHaveLength(hourly.models.length - 1);
  });

  it("GivenAnEndHour_WhenBlocked_ThenNoBlockReachesPastIt", () => {
    const blocks = snowBlocks(hourly, 9);
    expect(blocks.map(({ from, to }) => ({ from, to }))).toEqual([
      { from: 0, to: 6 },
      { from: 6, to: 9 },
    ]);
    expect(snowBlocks(hourly, hourly.times.length)).toEqual(snowBlocks(hourly));
  });

  it("GivenAnEndHour_WhenReadPastIt_ThenTheSnowfallReadingIsEmpty", () => {
    const after = readingsAt(hourly, 12, 12).snowfall;
    expect(after).toEqual({ range: null, water: null, rain: null, models: [] });
    expect(readingsAt(hourly, 11, 12).snowfall.models.length).toBeGreaterThan(0);
  });

  it("GivenABlockWithWaterRatioAndRain_WhenRead_ThenItSaysTheRangeWaterRatioAndRain", () => {
    const words = snowBlockWords({
      from: 0,
      to: 6,
      models: [],
      low: 1.5,
      high: 3,
      water: 0.2,
      ratio: 11.6,
      rain: 0.05,
    });
    expect(words).toEqual({
      range: "1.5–3.0″",
      water: "Water in it: about 0.20″, at 12 to 1",
      rain: "rain up to 0.05″",
    });
  });

  it("GivenADryOrUnknownBlock_WhenRead_ThenNoWaterOrRainAndADashForNoModels", () => {
    expect(snowBlockWords(null)).toEqual({ range: null, water: null, rain: null });
    const dry = snowBlockWords({
      from: 0,
      to: 6,
      models: [],
      low: 0,
      high: 0,
      water: 0.001,
      ratio: null,
      rain: 0,
    });
    expect(dry).toEqual({ range: "0.0″", water: null, rain: null });
    const noRatio = snowBlockWords({
      from: 0,
      to: 6,
      models: [],
      low: null,
      high: null,
      water: 0.1,
      ratio: null,
      rain: null,
    });
    expect(noRatio).toEqual({ range: null, water: "Water in it: about 0.10″", rain: null });
  });
});

describe("feels-like, freezing level and gusts", () => {
  it("GivenAFeelsLikeValue_WhenWritten_ThenItReadsInWholeDegrees", () => {
    expect(feelsLikeText(15.6)).toBe("feels like 16°");
    expect(feelsLikeText(null)).toBeNull();
  });

  it("GivenTheSample_WhenModelsAreChosen_ThenOnlyModelsWithValuesHaveALine", () => {
    // The sample's made-up freezing level is GFS's only; AIFS sends no gusts.
    expect(freezingModels(hourly).map((m) => m.name)).toEqual(["GFS"]);
    expect(gustModels(hourly).map((m) => m.name)).toEqual(["NBM", "ECMWF", "GEM", "GFS"]);
    expect(noGustNote(hourly)).toBe("AIFS sends no gusts, so it has no line.");
  });

  it("GivenTwoModelsWithoutGusts_WhenNoted_ThenBothAreNamed", () => {
    const noGusts = (ids: string[]): HourlyForecast => ({
      ...hourly,
      models: hourly.models.map((m) =>
        ids.includes(m.name) ? { ...m, hours: m.hours.map((h) => ({ ...h, gust: null })) } : m,
      ),
    });
    expect(noGustNote(noGusts(["AIFS", "GEM"]))).toBe(
      "GEM and AIFS send no gusts, so they have no line.",
    );
    const all = noGusts([]);
    expect(noGustNote({ ...all, models: all.models.filter((m) => m.name !== "AIFS") })).toBeNull();
  });

  it("GivenFeet_WhenWritten_ThenRoundedToTheNearestHundredWithAComma", () => {
    expect(feetText(9849)).toBe("9,800 ft");
    expect(feetText(10551)).toBe("10,600 ft");
    expect(elevationLabel(11122.4)).toBe("This point, 11,122 ft");
  });
});

describe("sky", () => {
  it("GivenCloudAtThreeLevels_WhenWorded_ThenTheCloudiestLevelSetsTheWord", () => {
    expect(skyWord(10, 20, 25)).toBe("Mostly clear");
    expect(skyWord(40, null, null)).toBe("Partly cloudy");
    expect(skyWord(null, 80, 10)).toBe("Mostly cloudy");
    expect(skyWord(100, 50, 0)).toBe("Overcast");
    expect(skyWord(null, null, null)).toBeNull();
  });

  it("GivenThreeHourCells_WhenAveraged_ThenAMissingHourIsSkippedAndAnEmptyCellIsNull", () => {
    const times = hoursFrom(0, 6);
    expect(skyCells(times, [0, 30, 60, null, null, null])).toEqual([
      { from: 0, to: 3, cover: 30 },
      { from: 3, to: 6, cover: null },
    ]);
  });

  it("GivenVisibilityInFeet_WhenWritten_ThenItReadsInMiles", () => {
    expect(visibilityText(60000)).toBe("10 mi or more");
    expect(visibilityText(31680)).toBe("6 mi");
    expect(visibilityText(2000)).toBe("0.4 mi");
    expect(visibilityText(null)).toBeNull();
  });

  it("GivenTheSampleWhileItSnows_WhenRead_ThenTheWordAndTextLineSayIt", () => {
    const snowing = hourly.models[0]!.hours.findIndex((h) => (h.snowfall ?? 0) >= 0.1);
    const read = skyReading(hourly, snowing);
    expect(read).toEqual({
      word: "Mostly cloudy",
      precipChance: "80%",
      humidity: "95%",
      visibility: "0.4 mi",
    });
    expect(skyDetails(read)).toBe("Chance of precipitation 80%, humidity 95%, visibility 0.4 mi");
  });

  it("GivenNoPointValues_WhenRead_ThenEachPartIsNullAndThereIsNoTextLine", () => {
    const blank = {
      ...hourly,
      cloudLow: hourly.cloudLow.map(() => null),
      cloudMid: hourly.cloudMid.map(() => null),
      cloudHigh: hourly.cloudHigh.map(() => null),
      precipChance: hourly.precipChance.map(() => null),
      humidity: hourly.humidity.map(() => null),
      visibility: hourly.visibility.map(() => null),
    };
    const read = skyReading(blank, 0);
    expect(read).toEqual({ word: null, precipChance: null, humidity: null, visibility: null });
    expect(skyDetails(read)).toBeNull();
    expect(skyDetails({ ...read, humidity: "60%" })).toBe("Humidity 60%");
  });
});

describe("zero readouts", () => {
  it("GivenAReadout_WhenEveryDigitIsZero_ThenItIsAZeroReading", () => {
    expect(isZeroReading("0.00″")).toBe(true);
    expect(isZeroReading("0.0–0.0″")).toBe(true);
    expect(isZeroReading("0")).toBe(true);
    expect(isZeroReading("0.1–2.0″")).toBe(false);
    expect(isZeroReading("10")).toBe(false);
    expect(isZeroReading("Overcast")).toBe(false);
    expect(isZeroReading(null)).toBe(false);
  });
});

describe("the API's point values", () => {
  it("GivenAnAnswerWithoutConditions_WhenRead_ThenEverySkySeriesIsNullNeverZero", () => {
    const forecast = sampleForecast();
    delete forecast.conditions;
    const bare = toHourly(forecast);
    for (const series of [bare.feelsLike, bare.cloudLow, bare.humidity, bare.visibility]) {
      expect(series.every((v) => v === null)).toBe(true);
    }
  });
});

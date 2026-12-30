import { describe, expect, it } from "vitest";
import {
  firstHours,
  toHourly,
  type HourlyForecast,
  type ModelSeries,
  type Value,
} from "./forecast";
import { sampleForecast } from "./sample";
import {
  isNightBlock,
  joinShortEnds,
  weatherCellHours,
  weatherCellName,
  weatherCells,
  weatherOver,
  weatherReading,
  weatherWord,
} from "./weather-row";

const HOURS = 6;
/** The sample's first six hours, with every model and point value blank: nothing to go on. */
const base = firstHours(toHourly(sampleForecast()), HOURS);
const blank = <T>(values: T[]) => values.map(() => null);
const BLANK: HourlyForecast = {
  ...base,
  models: base.models.map((m) => ({
    ...m,
    hours: m.hours.map((h) => ({ ...h, snowfall: null, rainWater: null })),
  })),
  cloudLow: blank(base.cloudLow),
  cloudMid: blank(base.cloudMid),
  cloudHigh: blank(base.cloudHigh),
  visibility: blank(base.visibility),
  weatherCode: blank(base.weatherCode),
  precipChance: blank(base.precipChance),
};
const ALL = { from: 0, to: 3 };

/**
 * Four models in consensus and one left out, each with the given snow and rain per hour. A model
 * past the list gets null.
 */
function withModels(
  snow: Value[][],
  rain: Value[][] = [],
  extra: Partial<HourlyForecast> = {},
): HourlyForecast {
  const models: ModelSeries[] = snow.map((perHour, k) => {
    const model = base.models[k % base.models.length]!;
    return {
      ...model,
      id: `m${k}`,
      inConsensus: true,
      hours: model.hours.map((h, i) => ({
        ...h,
        snowfall: perHour[i] ?? null,
        rainWater: rain[k]?.[i] ?? null,
      })),
    };
  });
  return { ...BLANK, models, ...extra };
}

const hours = (v: Value) => Array.from({ length: HOURS }, () => v);

describe("weather row: snow", () => {
  it("GivenMoreThanHalfTheModelsWithSnowInAnHour_WhenRead_ThenTheCellIsSnow", () => {
    // Three of four models have 0.05 in at hour 1: a snowy hour.
    const hourly = withModels([
      [0, 0.05, 0],
      [0, 0.1, 0],
      [0, 0.06, 0],
      [0, 0, 0],
    ]);
    expect(weatherOver(hourly, ALL)).toBe("light-snow");
  });

  it("GivenHalfTheModelsOrFewerWithSnow_WhenRead_ThenTheCellIsNotSnow", () => {
    const hourly = withModels([
      [0, 0.5, 0],
      [0, 0.5, 0],
      [0, 0, 0],
      [0, 0, 0],
    ]);
    expect(["light-snow", "snow", "heavy-snow"]).not.toContain(weatherOver(hourly, ALL));
  });

  it("GivenAModelLeftOutOfConsensus_WhenRead_ThenItDoesNotCount", () => {
    const hourly = withModels([hours(0.1), hours(0), hours(0)]);
    hourly.models[1] = { ...hourly.models[1]!, inConsensus: false };
    hourly.models[2] = { ...hourly.models[2]!, inConsensus: false };
    // Only the first model is in consensus, and it has snow.
    expect(weatherOver(hourly, ALL)).toBe("light-snow");
  });

  it("GivenTheMiddleSnowfallPerHour_WhenRead_ThenItSetsLightSnowSnowOrHeavySnow", () => {
    expect(weatherOver(withModels([hours(0.1), hours(0.2), hours(0.2)]), ALL)).toBe("light-snow");
    expect(weatherOver(withModels([hours(0.3), hours(0.5), hours(0.9)]), ALL)).toBe("snow");
    expect(weatherOver(withModels([hours(0.8), hours(1.2), hours(2)]), ALL)).toBe("heavy-snow");
  });

  it("GivenSnowAndRainInTheCell_WhenRead_ThenItIsRainAndSnow", () => {
    const hourly = withModels(
      [hours(0.1), hours(0.1), hours(0.1)],
      [hours(0.02), hours(0.03), hours(0)],
    );
    expect(weatherOver(hourly, ALL)).toBe("rain-and-snow");
  });
});

describe("weather row: rain, thunder, fog and cloud", () => {
  it("GivenTheMiddleModelWithRain_WhenRead_ThenItIsRain", () => {
    const hourly = withModels([hours(0), hours(0), hours(0)], [hours(0.05), hours(0.02), hours(0)]);
    expect(weatherOver(hourly, ALL)).toBe("rain");
  });

  it("GivenAThunderstormCode_WhenRead_ThenThunderWinsOverSnow", () => {
    const hourly = withModels([hours(0.5), hours(0.5)], [], {
      weatherCode: [3, 95, 3, 3, 3, 3],
    });
    expect(weatherOver(hourly, ALL)).toBe("thunder");
  });

  it("GivenLowVisibilityOrAFogCode_WhenDry_ThenItIsFog", () => {
    const fogByCode = withModels([hours(0)], [], { weatherCode: [45, 48, 3, 3, 3, 3] });
    expect(weatherOver(fogByCode, ALL)).toBe("fog");
    const fogBySight = withModels([hours(0)], [], { visibility: hours(1000) });
    expect(weatherOver(fogBySight, ALL)).toBe("fog");
    const clearSight = withModels([hours(0)], [], { visibility: hours(30000) });
    expect(weatherOver(clearSight, ALL)).toBeNull();
  });

  it("GivenCloudInEighths_WhenDry_ThenItIsClearPartlyCloudyOrCloudy", () => {
    const sky = (cover: number) =>
      weatherOver(withModels([hours(0)], [], { cloudLow: hours(cover) }), ALL);
    expect(sky(10)).toBe("clear");
    expect(sky(50)).toBe("partly-cloudy");
    expect(sky(90)).toBe("cloudy");
    // The cloudiest level counts.
    expect(
      weatherOver(withModels([hours(0)], [], { cloudLow: hours(0), cloudHigh: hours(100) }), ALL),
    ).toBe("cloudy");
  });

  it("GivenNothingToGoOn_WhenRead_ThenTheCellHasNoConditionNotClear", () => {
    expect(weatherOver(BLANK, ALL)).toBeNull();
    expect(weatherWord(null)).toBe("No data");
  });
});

describe("weather row: cells", () => {
  it("GivenRoomForA3HourSymbol_WhenSized_ThenCellsAre3HoursElse6Or12Or24", () => {
    // 360 px phone, 3 days: 328 px over 72 hours.
    expect(weatherCellHours(328 / 72)).toBe(3);
    // A 450 px plot over 7 days, then a 360 px phone over 7 and 14 days.
    expect(weatherCellHours(450 / 168)).toBe(6);
    expect(weatherCellHours(328 / 168)).toBe(12);
    expect(weatherCellHours(328 / 336)).toBe(24);
  });

  it("GivenTheHours_WhenCut_ThenEachCellStartsAtALocalHourDivisibleByThree", () => {
    const cells = weatherCells(BLANK, []);
    expect(cells.map((c) => [c.from, c.to])).toEqual([
      [0, 3],
      [3, 6],
    ]);
  });

  it("GivenANightColumn_WhenACellsMiddleIsInIt_ThenTheCellIsNight", () => {
    expect(isNightBlock([[0, 2]], { from: 0, to: 3 })).toBe(true);
    expect(isNightBlock([[0, 1]], { from: 0, to: 3 })).toBe(false);
    const cells = weatherCells(BLANK, [[0, 2]]);
    expect(cells.map((c) => c.night)).toEqual([true, false]);
  });

  it("GivenACell_WhenNamed_ThenItSaysTheDayHoursAndConditionInWords", () => {
    const times = ["2026-12-30T21:00:00-07:00", "2026-12-30T22:00:00-07:00"];
    expect(weatherCellName(times, { from: 0, to: 3, kind: "heavy-snow", night: true })).toBe(
      "Wed 9 PM to 12 AM: Heavy snow",
    );
    expect(weatherCellName(times, { from: 0, to: 3, kind: null, night: true })).toBe(
      "Wed 9 PM to 12 AM: No data",
    );
  });

  it("GivenA24HourCell_WhenNamed_ThenItNamesTheEndDayToo", () => {
    const times = ["2026-12-25T00:00:00-07:00"];
    expect(weatherCellName(times, { from: 0, to: 24, kind: "snow", night: true })).toBe(
      "Fri 12 AM to Sat 12 AM: Snow",
    );
  });

  it("GivenAForecastStartingAndEndingMidBlock_WhenCut_ThenAShortEndCellJoinsItsNeighbour", () => {
    // Data from 11 AM: the first 3-hour cell is 1 hour (11 AM to noon), the last is 2 hours.
    const blocks = [
      { from: 0, to: 1 },
      { from: 1, to: 4 },
      { from: 4, to: 7 },
      { from: 7, to: 9 },
    ];
    // At 4.5 px per hour a symbol needs 3 hours: both short ends join their neighbour.
    expect(joinShortEnds(blocks, Math.ceil(12 / 4.5))).toEqual([
      { from: 0, to: 4 },
      { from: 4, to: 9 },
    ]);
    // When a 1-hour cell is wide enough, nothing joins; a lone cell always stays.
    expect(joinShortEnds(blocks, 1)).toEqual(blocks);
    expect(joinShortEnds([{ from: 0, to: 1 }], 3)).toEqual([{ from: 0, to: 1 }]);
  });

  it("GivenTheRowStartingMidBlock_WhenCutWithAMinimum_ThenTheShortFirstCellJoinsTheNext", () => {
    // The sample's hours from 2 AM: the first cell (2 AM) is 1 hour, then 3 AM to 6 AM.
    const hourly = { ...BLANK, times: BLANK.times.slice(2) };
    expect(weatherCells(hourly, [], 3, 1).map((c) => [c.from, c.to])).toEqual([
      [0, 1],
      [1, 4],
    ]);
    expect(weatherCells(hourly, [], 3, 2).map((c) => [c.from, c.to])).toEqual([[0, 4]]);
  });

  it("GivenTheStakeOnACell_WhenRead_ThenTheReadingSaysTheConditionAndTheChance", () => {
    const cells = [
      { from: 0, to: 3, kind: "snow" as const, night: false },
      { from: 3, to: 6, kind: null, night: false },
    ];
    expect(weatherReading(cells, [null, 80.4, null], 1)).toEqual({
      word: "Snow",
      chance: "Chance of precipitation 80%",
    });
    expect(weatherReading(cells, [], 4)).toEqual({ word: null, chance: null });
  });
});

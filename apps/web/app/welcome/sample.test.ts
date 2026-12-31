import { describe, expect, it } from "vitest";
import {
  readingAt,
  SAMPLE_AREAS,
  SAMPLE_MODELS,
  SNOW_TOP,
  spreadAt,
  START_STEP,
  STEPS,
} from "./sample";

/** The step at a day (0 is Thursday) and hour. */
const at = (day: number, hour: number) => day * 4 + hour / 6;

describe("the sample chart's data", () => {
  it("GivenTuesday6AM_WhenRead_ThenTheHourTheRangeAndEveryModelAreTheTicketsValues", () => {
    expect(START_STEP).toBe(at(5, 6));
    const reading = readingAt(START_STEP);
    expect(reading.hour).toBe("Tue 6 AM");
    expect(reading.hourWords).toBe("Tuesday, 6 AM");
    expect(reading.range).toBe("11–22″");
    expect(reading.models.map((m) => `${m.name} ${m.text}`)).toEqual([
      "NBM 14″",
      "ECMWF 18″",
      "GEM 11″",
      "GFS 22″",
      "ICON 16″",
      "AIFS 13″",
    ]);
  });

  it("GivenTheFirstAndLastSteps_WhenRead_ThenTheyAreThursdayMidnightAndWednesdayEvening", () => {
    expect(readingAt(0)).toMatchObject({ hour: "Thu 12 AM", range: "0″" });
    expect(readingAt(STEPS - 1)).toMatchObject({ hour: "Wed 6 PM", range: "12–22″" });
  });

  it("GivenTwoStorms_WhenReadAfterEach_ThenTheTotalsAre4To8BySundayAnd12To22ByWednesday", () => {
    expect(spreadAt(at(1, 12))).toEqual({ low: 0, high: 0 });
    expect(spreadAt(at(3, 0))).toEqual({ low: 4, high: 8 });
    expect(spreadAt(at(4, 0))).toEqual({ low: 4, high: 8 });
    expect(spreadAt(at(6, 0))).toEqual({ low: 12, high: 22 });
  });

  it("GivenEveryModel_WhenItsTotalsAreRead_ThenThereIsOnePerStepAndSnowNeverMelts", () => {
    for (const { totals } of SAMPLE_MODELS) {
      expect(totals).toHaveLength(STEPS);
      expect(totals).toEqual([...totals].sort((a, b) => a - b));
      expect(totals.at(-1)!).toBeLessThan(SNOW_TOP);
    }
  });

  it("GivenTheSampleAreas_WhenListed_ThenTheMostSnowIsFirstAndOnlyTellerCreekIsQuiet", () => {
    const highs = SAMPLE_AREAS.map((area) => area.snow[1]);
    expect(highs).toEqual([...highs].sort((a, b) => b - a));
    expect(SAMPLE_AREAS.filter((area) => area.quiet).map((area) => area.name)).toEqual([
      "Teller Creek",
    ]);
  });
});

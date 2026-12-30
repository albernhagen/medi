// Days 8 to 14 as chances and ranges, not single snow totals (MEDI-342).
import { describe, expect, it } from "vitest";
import { longRangeSnow, modelCountText, toDayCards } from "./day-strip";
import { toHourly, type ApiForecast } from "./forecast";
import {
  addDays,
  endSnowTotals,
  isPastSkill,
  lastSkillDate,
  lateSnowWords,
  skillHours,
  spanRange,
} from "./long-range";
import type { ChanceDay } from "./probabilities";
import { sampleForecast } from "./sample";

/** Hours over `days` dates from 2026-12-28, an hour apart, in the point's -07:00 offset. */
function hoursFrom(days: number): { dates: string[]; times: string[] } {
  const dates = Array.from({ length: days }, (_, d) => addDays("2026-12-28", d));
  const times = dates.flatMap((date) =>
    Array.from({ length: 24 }, (_, h) => `${date}T${String(h).padStart(2, "0")}:00:00-07:00`),
  );
  return { dates, times };
}

/** A forecast of 14 days in which every model covers every day with 2.4″, like the sample's. */
function fourteenDays(covered = true): ApiForecast {
  const base = sampleForecast();
  const { dates, times } = hoursFrom(14);
  return {
    ...base,
    models: base.models.slice(0, 2),
    hourly: {
      times,
      models: base.models.slice(0, 2).map((m) => ({
        model: m.id,
        temperature: times.map(() => 20),
        precipitation: times.map(() => 0.01),
        snowWater: times.map(() => 0.01),
        rainWater: times.map(() => 0),
        snowfall: times.map(() => 0.1),
        windSpeed: times.map(() => 5),
        windGust: times.map(() => 10),
        windDirection: times.map(() => 270),
        snowDepth: times.map(() => 2),
      })),
    },
    daily: {
      dates,
      models: base.models.slice(0, 2).map((m) => ({
        model: m.id,
        // A model that stops after day 7 leaves days 8 to 14 with no covering model.
        partial: dates.map((_, d) => !covered && d >= 7),
        snowfall: dates.map((_, d) => (!covered && d >= 7 ? null : 2.4)),
      })),
    },
  };
}

const chanceDay = (over: Partial<ChanceDay> = {}): ChanceDay => ({
  date: "2027-01-05",
  dayName: "Tuesday",
  chances: [42.4, 10, 1],
  members: 82,
  snowfall: { low: 0.4, high: 6.2 },
  ...over,
});

describe("days 1 to 7", () => {
  it("GivenToday_WhenCounted_ThenDaySevenIsSixDatesLaterAndDayEightIsPastIt", () => {
    expect(lastSkillDate("2026-12-28")).toBe("2027-01-03");
    expect(isPastSkill("2027-01-03", "2026-12-28")).toBe(false);
    expect(isPastSkill("2027-01-04", "2026-12-28")).toBe(true);
    expect(isPastSkill("2026-12-27", "2026-12-28")).toBe(false);
  });

  it("GivenNoDateForToday_WhenCounted_ThenNoDayIsPastDaySeven", () => {
    expect(lastSkillDate("")).toBeNull();
    expect(isPastSkill("2027-01-10", "")).toBe(false);
    expect(skillHours(hoursFrom(14).times, "")).toBe(14 * 24);
  });

  it("GivenFourteenDaysOfHours_WhenCounted_ThenDaySevenEndsAtLocalMidnightAfterTheSeventhDate", () => {
    const { times } = hoursFrom(14);
    const end = skillHours(times, "2026-12-28");
    expect(end).toBe(7 * 24);
    expect(times[end - 1]).toBe("2027-01-03T23:00:00-07:00");
    expect(times[end]).toBe("2027-01-04T00:00:00-07:00");
    // Fewer days than seven: every hour is inside.
    expect(skillHours(hoursFrom(3).times, "2026-12-28")).toBe(3 * 24);
  });
});

describe("endSnowTotals", () => {
  const hourly = toHourly(fourteenDays());
  const cut = endSnowTotals(hourly, 7 * 24);

  it("GivenFourteenDays_WhenCutAtDaySeven_ThenEverySnowTotalEndsThere", () => {
    for (const model of cut.models) {
      expect(model.snowTotal[7 * 24 - 1]).not.toBeNull();
      expect(model.snowTotal.slice(7 * 24).every((v) => v === null)).toBe(true);
    }
    expect(cut.snowTotal[7 * 24 - 1]).not.toBeNull();
    expect(cut.snowTotal.slice(7 * 24).every((v) => v === null)).toBe(true);
    expect(cut.times).toHaveLength(14 * 24);
  });

  it("GivenFourteenDays_WhenCutAtDaySeven_ThenTemperatureWaterWindAndEachModelsHoursRunOn", () => {
    expect(cut.temperature).toEqual(hourly.temperature);
    expect(cut.water).toEqual(hourly.water);
    expect(cut.wind).toEqual(hourly.wind);
    expect(cut.snowDepth).toEqual(hourly.snowDepth);
    expect(cut.models.map((m) => m.hours)).toEqual(hourly.models.map((m) => m.hours));
  });

  it("GivenACutPastTheLastHour_WhenCut_ThenNothingChanges", () => {
    expect(endSnowTotals(hourly, 14 * 24)).toBe(hourly);
  });
});

describe("ranges past day 7", () => {
  it("GivenTwoEndsThatRoundAlike_WhenWritten_ThenItIsStillALowToHighRange", () => {
    expect(spanRange(3, 9.4)).toBe("3–9″");
    expect(spanRange(4.6, 5.2)).toBe("4.6–5.2″");
    expect(spanRange(5, 5)).toBe("5.0–5.0″");
  });

  it("GivenABandPastDaySeven_WhenWritten_ThenEachSpanIsARange", () => {
    const band = { outerLow: 1, innerLow: 2, middle: 2, innerHigh: 2, outerHigh: 4, members: 82 };
    expect(lateSnowWords(band)).toMatchObject({ likely: "2.0–2.0″", possible: "1.0–4.0″" });
    expect(lateSnowWords(null)).toBeNull();
  });
});

describe("long-range day cards", () => {
  const today = "2026-12-28";

  it("GivenToday_WhenCardsAreBuilt_ThenDaysOneToSevenKeepTheirSnowAndDaysEightToFourteenHaveNone", () => {
    const cards = toDayCards(fourteenDays(), today);
    expect(cards).toHaveLength(14);
    for (const card of cards.slice(0, 7)) {
      expect(card.longRange).toBe(false);
      expect(card.snowText).toBe("2″");
      expect(card.bar).not.toBeNull();
    }
    for (const card of cards.slice(7)) {
      expect(card.longRange).toBe(true);
      expect(card.snow).toBeNull();
      expect(card.snowText).toBe("");
      expect(card.bar).toBeNull();
    }
  });

  it("GivenNoModelCoversDaysEightToFourteen_WhenCardsAreBuilt_ThenThoseDaysStillHaveCards", () => {
    const cards = toDayCards(fourteenDays(false), today);
    expect(cards).toHaveLength(14);
    expect(cards[7]).toMatchObject({ longRange: true, models: 0 });
  });

  it("GivenNoToday_WhenCardsAreBuilt_ThenNoDayIsLongRange", () => {
    expect(toDayCards(fourteenDays()).some((c) => c.longRange)).toBe(false);
  });

  it("GivenTheEnsemblesDay_WhenShown_ThenItIsTheChanceOfAnInchAndTheTenthToNinetiethRange", () => {
    expect(longRangeSnow(chanceDay())).toEqual({
      status: "ready",
      range: "0.4–6″",
      bar: { from: 4, to: 62 },
      chance: "42%",
    });
    // Both ends alike still read as a range, never one total.
    expect(longRangeSnow(chanceDay({ snowfall: { low: 3, high: 3 } }))).toMatchObject({
      range: "3.0–3.0″",
    });
    expect(longRangeSnow(chanceDay({ snowfall: { low: 0, high: 0.1 } }))).toMatchObject({
      range: "No snow",
      bar: null,
    });
  });

  it("GivenTheEnsemblesHaveNoDataForTheDay_WhenShown_ThenTheChanceIsUnavailable", () => {
    expect(longRangeSnow(undefined)).toEqual({ status: "unavailable" });
    expect(longRangeSnow(chanceDay({ chances: [null, null, null] }))).toEqual({
      status: "unavailable",
    });
    expect(longRangeSnow(chanceDay({ snowfall: null }))).toEqual({ status: "unavailable" });
  });
});

describe("the model count under a day card", () => {
  it("GivenADayInTheFirstWeek_ThenItCountsTheModelsBehindTheCard", () => {
    expect(modelCountText({ models: 5, of: 7, longRange: false })).toBe("5 of 7 models");
  });

  it("GivenADayPastDaySeven_ThenItNamesWhatTheModelsStillGive", () => {
    expect(modelCountText({ models: 2, of: 7, longRange: true })).toBe(
      "Sky, temps, gusts: 2 of 7 models",
    );
  });

  it("GivenADayPastDaySevenNoModelReaches_ThenItSaysSoAndNeverZeroOfN", () => {
    const text = modelCountText({ models: 0, of: 7, longRange: true });
    expect(text).toBe("No model reaches this day");
    expect(text).not.toMatch(/0 of/);
  });
});

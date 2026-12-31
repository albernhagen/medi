import { describe, expect, it } from "vitest";
import { toHourly, type ApiForecast, type Value } from "./forecast";
import { sampleForecast } from "./sample";
import { findStorms, isSnowyHour, partOfDay, stormHeadline } from "./storm";

// Sixteen days of hours from Thursday, Jan 7, 2027, in Mountain time. Day 0 is Thursday, day 1
// Friday, day 2 Saturday, day 3 Sunday, day 4 Monday.
const HOUR = 60 * 60 * 1000;
const START = Date.parse("2027-01-07T00:00:00-07:00");
const HOURS = 16 * 24;
const times = Array.from(
  { length: HOURS },
  (_, i) => `${new Date(START + i * HOUR - 7 * HOUR).toISOString().slice(0, 19)}-07:00`,
);
const at = (day: number, hour: number) => day * 24 + hour;
/** The UTC instant of a local hour, for `now`. */
const nowAt = (day: number, hour: number, minute = 30) =>
  new Date(START + at(day, hour) * HOUR + minute * 60 * 1000);

const ELEVATION = 9500;
const IDS = ["NcepNbmConus", "EcmwIfs", "GfsSeamless", "GemSeamless", "IconSeamless"];

interface Model {
  /** Inches of snow in hour i, or null past the model's run. */
  snow: (i: number) => Value;
  /** Inches of water in hour i; 0.05 an hour while snowing by default, so only the ratio differs. */
  water?: (i: number) => Value;
  freezing?: (i: number) => Value;
  gust?: (i: number) => Value;
  temperature?: (i: number) => Value;
}

function forecast(models: Model[]): ApiForecast {
  const base = sampleForecast();
  const each = (f: (i: number) => Value) => times.map((_, i) => f(i));
  const ids = IDS.slice(0, models.length);
  return {
    ...base,
    point: { ...base.point, elevation: ELEVATION, timeZone: "America/Denver" },
    models: ids.map((id) => ({ id, name: id, primary: false })),
    hourly: {
      times,
      models: models.map((m, k) => {
        const snow = each(m.snow);
        const ended = (i: number) => snow[i] === null;
        const or = (f: ((i: number) => Value) | undefined, fallback: (i: number) => Value) =>
          each((i) => (ended(i) ? null : (f ?? fallback)(i)));
        return {
          model: ids[k]!,
          temperature: or(m.temperature, () => 20),
          precipitation: or(m.water, (i) => (snow[i]! > 0 ? 0.05 : 0)),
          snowWater: or(m.water, (i) => (snow[i]! > 0 ? 0.05 : 0)),
          rainWater: or(undefined, () => 0),
          snowfall: snow,
          windSpeed: or(undefined, () => 10),
          windGust: or(m.gust, () => 20),
          windDirection: or(undefined, () => 225),
          snowDepth: or(undefined, () => 3),
          freezingLevel: or(m.freezing, () => null),
        };
      }),
    },
    daily: { dates: [], models: [] },
  };
}

const between = (from: number, to: number) => (i: number) => i >= from && i <= to;

/** Friday 6 PM to Sunday 9 AM, 40 hours, with Saturday 1 to 6 PM 0.3 in an hour heavier. */
const weekend = between(at(1, 18), at(3, 9));
const saturdayAfternoon = between(at(2, 13), at(2, 18));
const weekendSnow = (rate: number) => (i: number) =>
  weekend(i) ? rate + (saturdayAfternoon(i) ? 0.3 : 0) : 0;
/** Totals of 6.0, 7.0, 7.8, 9.0 and 11.0 in. */
const RATES = [0.105, 0.13, 0.15, 0.18, 0.23];

function weekendStorm(extra: Partial<Model> = {}): Model[] {
  return RATES.map((rate) => ({
    snow: weekendSnow(rate),
    freezing: () => 7600,
    gust: (i) => (i === at(2, 15) ? 45 : 20),
    temperature: (i) => (i === at(4, 5) ? 2 : 20),
    ...extra,
  }));
}

const headlineOf = (models: Model[], now = nowAt(0, 12)) =>
  stormHeadline(toHourly(forecast(models)), ELEVATION, now);

describe("stormHeadline", () => {
  it("GivenOneStormAcrossTwoDays_WhenWritten_ThenGivesItsRangeTimingAndHeaviestPeriod", () => {
    const storm = headlineOf(weekendStorm());
    expect(storm.headline).toBe(
      "6–11″ from Friday evening to Sunday morning, heaviest Saturday afternoon.",
    );
    expect(storm.detail).toBe(
      "Freezing level stays below 8,000 ft, gusts reach 45 mph from the southwest and the low after it is 2°F.",
    );
    expect(storm.more).toBeNull();
  });

  it("GivenOnlyTheSnowRatioDiffers_WhenWritten_ThenTheModelsDoNotDisagree", () => {
    // Every model has the same water; their snow differs only by the ratio.
    expect(headlineOf(weekendStorm()).headline).not.toContain("disagree");
  });

  it("GivenWaterThatDiffersByMoreThanHalfTheAverage_WhenWritten_ThenSaysTheModelsDisagree", () => {
    const models = RATES.map((rate) => ({
      snow: weekendSnow(rate),
      water: (i: number) => (weekend(i) ? rate / 10 : 0),
    }));
    expect(headlineOf(models).headline).toBe(
      "6–11″ from Friday evening to Sunday morning, heaviest Saturday afternoon, but the models disagree on how much.",
    );
  });

  it("GivenWaterWithinHalfTheAverage_WhenWritten_ThenTheModelsDoNotDisagree", () => {
    const water = [0.04, 0.045, 0.05, 0.055, 0.06];
    const models = RATES.map((rate, k) => ({
      snow: weekendSnow(rate),
      water: (i: number) => (weekend(i) ? water[k]! : 0),
    }));
    expect(headlineOf(models).headline).not.toContain("disagree");
  });

  it("GivenOneWetModel_WhenWaterIsWithinHalfTheAverageButNotHalfTheMedian_ThenTheModelsDoNotDisagree", () => {
    // Water an hour of 0.05 four times and 0.0765 once: the spread, 0.0265, is more than half the
    // median (0.025) and less than half the average (0.0277). The total is the average, so this is too.
    const water = [0.05, 0.05, 0.05, 0.05, 0.0765];
    const models = RATES.map((rate, k) => ({
      snow: weekendSnow(rate),
      water: (i: number) => (weekend(i) ? water[k]! : 0),
    }));
    expect(headlineOf(models).headline).not.toContain("disagree");
  });

  it("GivenAStormUnderWay_WhenWritten_ThenStartsWithSnowingNow", () => {
    const storm = headlineOf(weekendStorm(), nowAt(1, 20));
    // Only the 38 hours still to come count: 5.8 to 10.5 in.
    expect(storm.headline).toBe(
      "Snowing now: 6–11″ through Sunday morning, heaviest Saturday afternoon.",
    );
  });

  it("GivenTwoStormsAndSmallerSnowBefore_WhenWritten_ThenTheQuietLineNamesThem", () => {
    const thursdayNight = between(at(0, 23), at(1, 1));
    const tuesdayNight = between(at(5, 18), at(6, 8));
    const models = RATES.map((rate) => ({
      snow: (i: number) => (thursdayNight(i) ? 0.1 : tuesdayNight(i) ? 0.2 : weekendSnow(rate)(i)),
    }));
    const storm = headlineOf(models);
    expect(storm.headline).toMatch(/^6–11″ from Friday evening to Sunday morning/);
    expect(storm.more).toBe(
      "Before it: about 0.3″ Thursday overnight. Next storm: about 3″ from Tuesday evening to Wednesday morning.",
    );
  });

  it("GivenAStorm_WhenWritten_ThenSaysWhatKindOfSnowFromTheModelsAverages", () => {
    // 40 hours at 0.05″ of water: 2.0″, making the models' average of 8.2″.
    expect(headlineOf(weekendStorm()).type).toEqual({
      word: "Wet",
      line: "2.0″ of water at about 4 to 1 makes 8.2″ of snow",
      ratio: 4,
    });
  });

  it("GivenAStormThatRunsPastDaySeven_WhenWritten_ThenHasNoSnowTypeSinceItHasNoSingleTotal", () => {
    const late = between(at(8, 0), at(8, 20));
    const storm = headlineOf(RATES.map((rate) => ({ snow: (i) => (late(i) ? rate : 0) })));
    expect(storm.headline).not.toContain("No storm");
    expect(storm.type).toBeNull();
  });

  it("GivenNoStormOfAnInch_WhenWritten_ThenSaysNoStormAndTheNextSmallerSnow", () => {
    const thursdayNight = between(at(0, 23), at(1, 1));
    const storm = headlineOf(RATES.map(() => ({ snow: (i) => (thursdayNight(i) ? 0.1 : 0) })));
    expect(storm).toEqual({
      headline: "No storm in the next 14 days.",
      detail: null,
      type: null,
      more: "Next snow: about 0.3″ Thursday overnight.",
    });
  });

  it("GivenNoSnowAtAll_WhenWritten_ThenSaysNoStormAndNothingElse", () => {
    expect(headlineOf(RATES.map(() => ({ snow: () => 0 })))).toEqual({
      headline: "No storm in the next 14 days.",
      detail: null,
      type: null,
      more: null,
    });
  });

  it("GivenAModelThatEndsMidStorm_WhenWritten_ThenTheStormGoesOnAndItsShortTotalIsLeftOut", () => {
    // The 11 in model ends at Saturday midnight: its 4.6 in so far would be the low if it counted.
    const ends = at(2, 0);
    const models = weekendStorm();
    models[4] = { snow: (i) => (i > ends ? null : weekendSnow(0.23)(i)) };
    const hourly = toHourly(forecast(models));
    const storms = findStorms(hourly, nowAt(0, 12));
    expect(storms).toHaveLength(1);
    expect(storms[0]).toMatchObject({ reached: 4, models: 5 });
    expect(stormHeadline(hourly, ELEVATION, nowAt(0, 12)).headline).toBe(
      "6–9″ from Friday evening to Sunday morning, heaviest Saturday afternoon.",
    );
  });

  it("GivenALaterStormFewerModelsReachPastDaySeven_WhenWritten_ThenSaysHowManyReachItAsARange", () => {
    const tenthDay = between(at(10, 6), at(10, 20));
    const models = RATES.map((rate, k) => ({
      snow: (i: number) =>
        k < 3 && i > at(7, 0) ? null : tenthDay(i) ? 0.2 : weekendSnow(rate)(i),
    }));
    expect(headlineOf(models).more).toBe(
      // Past day 7 a total is always low to high, never "about 3″" (MEDI-342).
      "Next storm: 3.0–3.0″ Sunday morning to evening (Jan 17), 2 of 5 models reach it.",
    );
  });

  it("GivenAStormThatRunsFromDaySevenIntoDayEight_WhenWritten_ThenItsTotalIsALowToHighRange", () => {
    // Every model agrees, so inside the week this would read "about 5″" (MEDI-342).
    const models = RATES.map(() => ({
      snow: (i: number) => (between(at(6, 12), at(7, 11))(i) ? 0.2 : 0),
    }));
    expect(headlineOf(models, nowAt(0, 12)).headline).toMatch(/^4\.8–4\.8″ from Wednesday/);
    const inWeek = RATES.map(() => ({
      snow: (i: number) => (between(at(5, 12), at(6, 11))(i) ? 0.2 : 0),
    }));
    expect(headlineOf(inWeek, nowAt(0, 12)).headline).toMatch(/^About 5″ from Tuesday/);
  });

  it("GivenAFreezingLevelAboveThePoint_WhenWritten_ThenSaysWhenItRisesAboveIt", () => {
    const storm = headlineOf(weekendStorm({ freezing: (i) => (i >= at(2, 14) ? 10000 : 7000) }));
    expect(storm.detail).toMatch(
      /^Freezing level rises above this elevation on Saturday afternoon, gusts/,
    );
  });

  it("GivenAFreezingLevelJustAboveThePoint_WhenWritten_ThenNamesTheFreezingLevelNotRain", () => {
    const storm = headlineOf(weekendStorm({ freezing: () => ELEVATION + 100 }));
    expect(storm.detail).toMatch(/^Freezing level rises above this elevation on Friday evening,/);
    expect(storm.detail).not.toMatch(/rain|snow level/i);
  });

  it("GivenAFreezingLevelBelowThePoint_WhenWritten_ThenSaysItStaysBelow", () => {
    expect(headlineOf(weekendStorm()).detail).toMatch(/^Freezing level stays below 8,000 ft,/);
  });

  it("GivenAStormStillGoingWhenTheFourteenDaysEnd_WhenWritten_ThenGivesNoEnd", () => {
    // Snow from day 13 at noon to day 15: the 14 days from Thursday noon end partway through it.
    const models = RATES.map(() => ({ snow: (i: number) => (i >= at(13, 12) ? 0.2 : 0) }));
    const storm = headlineOf(models, nowAt(0, 12));
    expect(storm.headline).toMatch(
      /^5\.0–5\.0″ from Wednesday afternoon \(Jan 20\), still snowing when the 14 days end/,
    );
  });

  it("GivenAStormThatEndsAtTheFourteenDayLimit_WhenFound_ThenItDoesNotGoOn", () => {
    const models = RATES.map(() => ({
      snow: (i: number) => (between(at(13, 12), at(14, 11))(i) ? 0.2 : 0),
    }));
    const [storm] = findStorms(toHourly(forecast(models)), nowAt(0, 12));
    expect(storm?.goesOn).toBe(false);
  });

  it("GivenNoModelWithAFreezingLevel_WhenWritten_ThenTheDetailLeavesItOut", () => {
    const storm = headlineOf(weekendStorm({ freezing: () => null }));
    expect(storm.detail).toBe("Gusts reach 45 mph from the southwest and the low after it is 2°F.");
  });
});

describe("findStorms", () => {
  const snowAt = (wet: (i: number) => boolean) =>
    toHourly(forecast(RATES.map(() => ({ snow: (i: number) => (wet(i) ? 0.2 : 0) }))));

  it("GivenADryGapOfSixHours_WhenFound_ThenItIsOneStorm", () => {
    const wet = (i: number) => between(at(1, 0), at(1, 5))(i) || between(at(1, 12), at(1, 17))(i);
    expect(findStorms(snowAt(wet), nowAt(0, 0))).toHaveLength(1);
  });

  it("GivenADryGapOfSevenHours_WhenFound_ThenItIsTwoStorms", () => {
    const wet = (i: number) => between(at(1, 0), at(1, 5))(i) || between(at(1, 13), at(1, 18))(i);
    expect(findStorms(snowAt(wet), nowAt(0, 0))).toHaveLength(2);
  });

  it("GivenSnowPastFourteenDays_WhenFound_ThenItIsLeftOut", () => {
    expect(findStorms(snowAt(between(at(15, 0), at(15, 10))), nowAt(0, 0))).toEqual([]);
  });

  it("GivenAStormThatHasEnded_WhenFound_ThenItIsLeftOut", () => {
    expect(findStorms(snowAt(between(at(0, 2), at(0, 6))), nowAt(0, 12))).toEqual([]);
  });

  it("GivenSkewedModelTotals_WhenFound_ThenTheMiddleIsTheirAverageNotTheirMedian", () => {
    // Totals of 6.0, 7.0, 7.8, 9.0 and 11.0 in: the average is 8.16 and the median 7.8.
    const [storm] = findStorms(toHourly(forecast(weekendStorm())), nowAt(0, 12));
    expect(storm!.middle).toBeCloseTo(8.16, 2);
    expect(storm!.low).toBeCloseTo(6, 2);
    expect(storm!.high).toBeCloseTo(11, 2);
  });

  it("GivenOneModelWithAHeavyBurst_WhenFound_ThenTheHeaviestHoursAreByTheAverage", () => {
    // Friday midnight to 6 PM. First six hours: every model 0.2 in an hour (average and median 0.2).
    // Noon to 6 PM: 0.1, 0.1 and 1.0 (median 0.1, average 0.4). By the average the burst is heaviest.
    const storm = between(at(1, 0), at(1, 17));
    const early = between(at(1, 0), at(1, 5));
    const late = between(at(1, 12), at(1, 17));
    const rate = (burst: number) => (i: number) =>
      !storm(i) ? 0 : early(i) ? 0.2 : late(i) ? burst : 0.1;
    const hourly = toHourly(
      forecast([{ snow: rate(0.1) }, { snow: rate(0.1) }, { snow: rate(1) }]),
    );
    const [found] = findStorms(hourly, nowAt(0, 12));
    expect(found!.heaviest).toBe(at(1, 14));
  });

  it("GivenOnlyTwoOfFiveModelsSnowing_WhenChecked_ThenTheHourIsNotSnowy", () => {
    const hourly = toHourly(forecast(RATES.map((_, k) => ({ snow: () => (k < 2 ? 0.2 : 0.01) }))));
    expect(isSnowyHour(hourly.models, 0)).toBe(false);
  });
});

describe("partOfDay", () => {
  it("GivenTwoInTheMorning_WhenNamed_ThenItIsTheEveningBeforesOvernight", () => {
    expect(partOfDay("2027-01-09T02:00:00-07:00", "2027-01-07")).toBe("Friday overnight");
    expect(partOfDay("2027-01-08T23:00:00-07:00", "2027-01-07")).toBe("Friday overnight");
    expect(partOfDay("2027-01-08T05:00:00-07:00", "2027-01-07")).toBe("Friday morning");
    expect(partOfDay("2027-01-08T12:00:00-07:00", "2027-01-07")).toBe("Friday afternoon");
    expect(partOfDay("2027-01-08T17:00:00-07:00", "2027-01-07")).toBe("Friday evening");
  });

  it("GivenADayAWeekAway_WhenNamed_ThenAddsItsDate", () => {
    expect(partOfDay("2027-01-14T09:00:00-07:00", "2027-01-07")).toBe("Thursday morning (Jan 14)");
    expect(partOfDay("2027-01-13T09:00:00-07:00", "2027-01-07")).toBe("Wednesday morning");
  });
});

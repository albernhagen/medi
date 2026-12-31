import { describe, expect, it } from "vitest";
import type { ElevationOption } from "../areas/elevations";
import { byElevation, notLoadedText, windowFrom, windToday } from "./by-elevation";
import type { ApiForecast, Value } from "./forecast";
import { sampleForecast } from "./sample";

/** Thursday 2026-12-31, 1 PM at the point (MST). */
const NOW = new Date("2026-12-31T20:20:00Z");
const DATES = Array.from({ length: 9 }, (_, d) =>
  new Date(Date.UTC(2026, 11, 31 + d)).toISOString().slice(0, 10),
);
const TIMES = DATES.flatMap((date) =>
  Array.from({ length: 24 }, (_, h) => `${date}T${String(h).padStart(2, "0")}:00:00-07:00`),
);
/** The current hour's place in TIMES. */
const FROM = 13;

type Hour = (i: number) => Value;
interface Made {
  snow?: Hour;
  water?: Hour;
  rain?: Hour;
  gust?: Hour;
  wind?: Hour;
  level?: Hour;
  low?: number;
  high?: number;
  /** The hours the model has. */
  hours?: number;
}

/** A forecast of nine days from today, one model per entry: ECMWF, GFS, GEM, then AIGFS apart. */
function forecastOf(...models: Made[]): ApiForecast {
  const ids = ["EcmwIfs", "GfsSeamless", "GemSeamless", "NcepAigfs025"];
  return {
    ...sampleForecast(),
    models: models.map((_, k) => ({
      id: ids[k]!,
      name: ids[k]!,
      primary: k === 0,
      inConsensus: k < 3,
    })),
    hourly: {
      times: TIMES,
      models: models.map((made, k) => {
        const each = (of: Hour) =>
          TIMES.map((_, i) => (i < (made.hours ?? TIMES.length) ? of(i) : null));
        return {
          model: ids[k]!,
          temperature: each(() => 20),
          precipitation: each((i) => (made.water?.(i) ?? 0) + (made.rain?.(i) ?? 0)),
          snowWater: each(made.water ?? (() => 0)),
          rainWater: each(made.rain ?? (() => 0)),
          snowfall: each(made.snow ?? (() => 0)),
          windSpeed: each(made.wind ?? (() => 10)),
          windGust: each(made.gust ?? (() => 20)),
          windDirection: each(() => 270),
          snowDepth: each(() => 2),
          freezingLevel: each(made.level ?? (() => 5000)),
        };
      }),
    },
    daily: {
      dates: DATES,
      models: models.map((made, k) => ({
        model: ids[k]!,
        partial: DATES.map((_, d) => (d + 1) * 24 > (made.hours ?? TIMES.length)),
        snowfall: DATES.map(() => 1),
        low: DATES.map(() => made.low ?? 9),
        high: DATES.map(() => made.high ?? 21),
        maxWindGust: DATES.map((_, d) =>
          Math.max(...Array.from({ length: 24 }, (_, h) => made.gust?.(d * 24 + h) ?? 20)),
        ),
      })),
    },
  };
}

const option = (feet: number): ElevationOption => ({
  feet,
  text: `${feet} ft`,
  name: "",
  own: feet === 11018,
  isDefault: feet === 11018,
});
const at = (feet: number, forecast: ApiForecast | null) => ({ option: option(feet), forecast });
const rowOf = (forecast: ApiForecast, feet = 11018, now = NOW) =>
  byElevation([at(feet, forecast)], now).rows[0]!;

describe("snow by elevation", () => {
  it("GivenSnowEachHour_ThenTheModelsAverageFromTheCurrentHour_ForEachWindow", () => {
    // Snow before the current hour doesn't count.
    const snow = (perHour: number) => (i: number) => (i < FROM ? 5 : perHour);
    const row = rowOf(forecastOf({ snow: snow(0.1) }, { snow: snow(0.3) }));
    expect([row.next24h, row.next3d, row.next7d]).toEqual(["5″", "14″", "34″"]);
  });

  it("GivenAModelOutOfConsensusOrOneThatStops_ThenItIsLeftOutOfTheWindowsItDoesntCover", () => {
    const row = rowOf(
      forecastOf(
        { snow: () => 0.1 },
        // Reaches the 24 hours, not the 3 days.
        { snow: () => 0.3, hours: 48 },
        { snow: () => 0.1 },
        { snow: () => 9 },
      ),
    );
    expect([row.next24h, row.next3d, row.next7d]).toEqual(["4″", "7″", "17″"]);
  });

  it("GivenAForecastThatEndsBeforeTheWindow_ThenADashNeverAShortSum", () => {
    const short = forecastOf({ snow: () => 0.1 });
    const cut = {
      ...short,
      hourly: { ...short.hourly, times: TIMES.slice(0, 48) },
    };
    const row = rowOf(cut);
    expect([row.next24h, row.next3d, row.next7d]).toEqual(["2″", null, null]);
    expect([row.type, row.freezing]).toEqual([null, null]);
  });

  it("GivenAnOldForecastWithNoHourForNow_ThenEveryValueIsADash", () => {
    const row = rowOf(forecastOf({ snow: () => 1 }), 11018, new Date("2027-02-01T00:00:00Z"));
    const { feet, loaded, ...cells } = row;
    expect([feet, loaded]).toEqual([11018, true]);
    expect(new Set(Object.values(cells))).toEqual(new Set([null]));
  });
});

describe("windowFrom", () => {
  it("GivenTheNightTheClocksGoForward_ThenOneHourShortIsEnough", () => {
    const times = [...TIMES.slice(0, 5), ...TIMES.slice(6, 30)];
    expect(windowFrom(times, 0, 24)).toHaveLength(23);
    expect(windowFrom([...TIMES.slice(0, 5), ...TIMES.slice(7, 30)], 0, 24)).toEqual([]);
  });
});

describe("snow type by elevation", () => {
  it.each([
    ["LightSnow", { snow: () => 0.17, water: () => 0.01 }, "Light, 17 to 1"],
    ["Rain", { rain: () => 0.02 }, "Rain"],
    ["AlmostNothing", { snow: () => 0.001, water: () => 0.0001 }, "Too little snow"],
  ])("Given%s_ThenItsWordAndRatio", (_name, made, words) => {
    expect(rowOf(forecastOf(made)).type).toBe(words);
  });
});

describe("today's temperatures", () => {
  it("GivenTheDayCard_ThenTheSameLowAndHigh", () => {
    expect(rowOf(forecastOf({ low: 9.4, high: 20.6 })).temperatures).toBe("9° / 21°");
    expect(rowOf(forecastOf({ low: -5, high: 3 })).temperatures).toBe("-5° / 3°");
  });
});

describe("the freezing level in words", () => {
  const words = (level: Hour, feet = 11018) => rowOf(forecastOf({ level }), feet).freezing;

  it("GivenItStaysFarBelow_ThenBelowFreezingAllWeek", () => {
    expect(words(() => 8000)).toBe("Below freezing all week");
  });

  it("GivenItComesNear_ThenWhenItIsNearest", () => {
    // Friday 2 PM.
    expect(words((i) => (i === 24 + 14 ? 10500 : 8000))).toBe("Near freezing Fri afternoon");
    expect(words((i) => (i === 24 + 14 ? 10500 : 8000), 12518)).toBe("Below freezing all week");
  });

  it("GivenItRisesAbove_ThenTheFirstTimeItDoes", () => {
    const level = (i: number) => (i === 24 + 3 || i === 60 ? 11100 : 10900);
    expect(words(level)).toBe("Above freezing early Fri");
    // Higher up the same air only comes near it.
    expect(words(level, 12000)).toBe("Near freezing early Fri");
  });

  it("GivenToday_ThenThisAfternoonNotTheWeekday", () => {
    // Next Thursday morning is in the same 7 days.
    expect(words((i) => (i === FROM + 1 ? 11100 : 8000))).toBe("Above freezing this afternoon");
    expect(words((i) => (i === 7 * 24 + 8 ? 11100 : 8000))).toBe("Above freezing Thu morning");
    expect(words((i) => (i === FROM + 6 ? 11100 : 8000))).toBe("Above freezing this evening");
  });

  it("GivenItIsAboveTheWholeTime_ThenAllWeek", () => {
    expect(words(() => 12000)).toBe("Above freezing all week");
  });

  it("GivenNoLevelOrGaps_ThenNeverAllWeek", () => {
    expect(words(() => null)).toBeNull();
    expect(words((i) => (i === 30 ? null : 8000))).toBeNull();
    expect(words((i) => (i === 30 ? null : 10500))).toBe("Near freezing this afternoon");
  });
});

describe("wind today", () => {
  const gusty = { wind: () => 12, gust: (i: number) => (i === 14 ? 40 : 20) };

  it("GivenGusts_ThenThePeakAndItsHour", () => {
    expect(windToday(forecastOf(gusty, gusty), NOW)).toEqual({
      speed: "12 mph",
      gusts: "gusts 40 mph at 2 PM",
    });
  });

  it("GivenNoGusts_ThenOnlyTheWind_AndNothingWithNeither", () => {
    const calm = forecastOf({ gust: () => null });
    calm.daily.models[0]!.maxWindGust = DATES.map(() => null);
    expect(windToday(calm, NOW)).toEqual({ speed: "10 mph", gusts: null });
    const none = forecastOf({ gust: () => null, wind: () => null });
    none.daily.models[0]!.maxWindGust = DATES.map(() => null);
    expect(windToday(none, NOW)).toBeNull();
  });
});

describe("the table", () => {
  const good = forecastOf({ snow: () => 0.1 });

  it("GivenOneForecastDidntLoad_ThenItsCellsAreDashesAndTheOthersAndTheWindShow", () => {
    const view = byElevation([at(12518, null), at(11018, good)], NOW);
    expect(view.rows.map((r) => [r.feet, r.next24h])).toEqual([
      [12518, null],
      [11018, "2″"],
    ]);
    expect(view.wind).toEqual({ speed: "10 mph", gusts: "gusts 20 mph at 12 AM" });
    expect(notLoadedText(view)).toBe(
      "The forecast for 12,518 ft didn't load. Try again in a few minutes.",
    );
  });

  it("GivenEveryForecastLoaded_ThenNoSentence_AndGivenNone_ThenNoWind", () => {
    expect(notLoadedText(byElevation([at(11018, good)], NOW))).toBeNull();
    const none = byElevation([at(12518, null), at(11018, null)], NOW);
    expect(none.wind).toBeNull();
    expect(notLoadedText(none)).toContain("12,518 ft and 11,018 ft didn't load");
  });

  it("GivenTheRequestLimitHeldForecastsBack_ThenItSaysWhyAndTheWaitNeverThatTheyDidntLoad", () => {
    const limited = (feet: number, retryAfterSeconds: number | null) => ({
      ...at(feet, null),
      limited: { retryAfterSeconds },
    });
    const words = (...list: Parameters<typeof byElevation>[0]) =>
      notLoadedText(byElevation(list, NOW));
    const many = "Medi has had too many requests from your account in the last minute.";
    expect(words(limited(12518, 39), limited(9518, 40), at(11018, good))).toBe(
      `No forecast for 12,518 ft and 9,518 ft yet. ${many} Try again in 40 seconds.`,
    );
    expect(words(limited(12518, null), at(11018, good))).toBe(
      `No forecast for 12,518 ft yet. ${many} Try again in a minute.`,
    );
    // Two causes, each with its own elevation.
    expect(words(at(12518, null), limited(9518, 40), at(11018, good))).toBe(
      `The forecast for 12,518 ft didn't load. Try again in a few minutes. No forecast for 9,518 ft yet. ${many} Try again in 40 seconds.`,
    );
  });
});

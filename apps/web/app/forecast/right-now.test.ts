import { describe, expect, it, vi } from "vitest";
import type { ApiForecast, ForecastState } from "./forecast";
import {
  compassWord,
  conditionsNow,
  currentHour,
  lookUpStationReading,
  rightNowText,
  skyNow,
  isCurrentReading,
  stationSentence,
  weatherSentences,
  type ApiStationReading,
  type Conditions,
  type SnowStationsSource,
} from "./right-now";
import { sampleForecast } from "./sample";

const sample = sampleForecast();
const times = sample.hourly.times;
const HOUR = 3_600_000;
const at = (i: number, minutes = 10) => new Date(Date.parse(times[i]!) + minutes * 60_000);

const full: Conditions = {
  temperatureF: 19.2,
  feelsLikeF: 8.4,
  windMph: 12.3,
  windFrom: 225,
  gustMph: 23.6,
  code: 3,
};

describe("weatherSentences", () => {
  it("GivenEveryValue_ThenWritesTemperatureWindGustsAndSky", () => {
    expect(weatherSentences(full)).toEqual([
      "19°F, feels like 8°",
      "Wind 12 mph from the southwest, gusts 24",
      "Cloudy",
    ]);
  });

  it("GivenOneMissingValue_ThenDropsOnlyThatPhrase", () => {
    expect(weatherSentences({ ...full, feelsLikeF: null })[0]).toBe("19°F");
    expect(weatherSentences({ ...full, temperatureF: null })[0]).toBe("Feels like 8°");
    expect(weatherSentences({ ...full, gustMph: null })[1]).toBe("Wind 12 mph from the southwest");
    expect(weatherSentences({ ...full, windFrom: null })[1]).toBe("Wind 12 mph, gusts 24");
    expect(weatherSentences({ ...full, windMph: null })[1]).toBe("Gusts 24 mph");
    expect(weatherSentences({ ...full, code: null })).toHaveLength(2);
    expect(weatherSentences({ ...full, code: 1234 })).toHaveLength(2);
  });

  it("GivenCalmWind_ThenNamesNoDirection", () => {
    expect(weatherSentences({ ...full, windMph: 0.2 })[1]).toBe("Wind 0 mph, gusts 24");
  });

  it("GivenNothingKnown_ThenNoSentences", () => {
    const none: Conditions = {
      temperatureF: null,
      feelsLikeF: null,
      windMph: null,
      windFrom: null,
      gustMph: null,
      code: null,
    };
    expect(weatherSentences(none)).toEqual([]);
  });
});

describe("compassWord and skyNow", () => {
  it("GivenDegrees_ThenNamesTheNearestOfEightPoints", () => {
    expect([0, 359, 44, 90, 225, 315, -45].map(compassWord)).toEqual([
      "north",
      "north",
      "northeast",
      "east",
      "southwest",
      "northwest",
      "northwest",
    ]);
  });

  it("GivenWeatherCodes_ThenNamesTheSky", () => {
    expect([0, 2, 3, 45, 61, 73, 85, 95].map(skyNow)).toEqual([
      "Clear",
      "Partly cloudy",
      "Cloudy",
      "Foggy",
      "Rain",
      "Snow",
      "Snow showers",
      "Thunderstorms",
    ]);
    expect(skyNow(4)).toBeNull();
  });
});

describe("currentHour", () => {
  it("GivenANowInsideAnHour_ThenIsThatHour", () => {
    expect(currentHour(times, at(5))).toBe(5);
    expect(currentHour(times, new Date(Date.parse(times[5]!)))).toBe(5);
  });

  it("GivenANowBeforeOrAfterTheHours_ThenIsNull", () => {
    expect(currentHour(times, new Date(Date.parse(times[0]!) - 1))).toBeNull();
    expect(currentHour(times, new Date(Date.parse(times.at(-1)!) + HOUR))).toBeNull();
  });
});

describe("conditionsNow and rightNowText", () => {
  const withFeels = (feels: (number | null)[] | undefined): ApiForecast => ({
    ...sample,
    conditions: {
      weatherCode: sample.conditions!.weatherCode,
      ...(feels ? { apparentTemperature: feels } : {}),
    },
  });

  it("GivenAnHourWithData_ThenTakesTheMiddleOfTheModelsAndThePointSeries", () => {
    const feels = times.map(() => 8.4);
    const c = conditionsNow(withFeels(feels), at(12))!;
    expect(c.feelsLikeF).toBe(8.4);
    expect(c.code).toBe(sample.conditions!.weatherCode[12]);
    expect(c.temperatureF).not.toBeNull();
    expect(c.windMph).not.toBeNull();
    const text = rightNowText(withFeels(feels), at(12))!;
    expect(text).toMatch(/^Right now: -?\d+°F, feels like 8°\. Wind \d+ mph/);
    expect(text.endsWith(".")).toBe(true);
  });

  it("GivenNoFeelsLikeSeries_ThenDropsThatPhraseOnly", () => {
    const text = rightNowText(withFeels(undefined), at(12))!;
    expect(text).not.toContain("feels like");
    expect(text).toMatch(/^Right now: -?\d+°F\. Wind/);
  });

  it("GivenNoHourForNow_ThenNoLine", () => {
    expect(rightNowText(sample, new Date(Date.parse(times[0]!) - HOUR))).toBeNull();
    expect(conditionsNow(sample, new Date(Date.parse(times.at(-1)!) + 2 * HOUR))).toBeNull();
  });

  it("GivenNoValueForTheHour_ThenNoLine", () => {
    const { conditions: _conditions, ...rest } = sample;
    void _conditions;
    const blank: ApiForecast = {
      ...rest,
      hourly: {
        ...sample.hourly,
        models: sample.hourly.models.map((m) => ({
          ...m,
          temperature: m.temperature.map(() => null),
          windSpeed: m.windSpeed.map(() => null),
          windGust: m.windGust.map(() => null),
          windDirection: m.windDirection.map(() => null),
        })),
      },
    };
    expect(rightNowText(blank, at(12))).toBeNull();
  });
});

describe("stationSentence", () => {
  const station: ApiStationReading = {
    name: "Red Mountain Pass",
    date: "2026-12-28",
    depthInches: 43.2,
    newSnow24hInches: 0.6,
  };
  const zone = "America/Denver";
  // Noon on the reading's day at the point.
  const now = new Date("2026-12-28T19:00:00Z");
  const say = (change: Partial<ApiStationReading> = {}, when = now) =>
    stationSentence({ ...station, ...change }, when, zone);

  it("GivenBothReadings_ThenNamesDepthAndNewSnow", () => {
    expect(say()).toBe("43 in on the ground at Red Mountain Pass SNOTEL, 1 in new in 24 hours.");
  });

  it("GivenOneReading_ThenDropsTheOther", () => {
    expect(say({ newSnow24hInches: null })).toBe(
      "43 in on the ground at Red Mountain Pass SNOTEL.",
    );
    expect(say({ depthInches: null })).toBe("1 in new in 24 hours at Red Mountain Pass SNOTEL.");
  });

  it("GivenZeroDepth_ThenStillSaysIt", () => {
    expect(say({ depthInches: 0 })).toMatch(/^0 in on the ground/);
  });

  it("GivenNoReadings_ThenNothing", () => {
    expect(say({ depthInches: null, newSnow24hInches: null })).toBeNull();
  });

  it("GivenAReadingFromYesterday_ThenStillSaysIt", () => {
    expect(say({}, new Date("2026-12-29T19:00:00Z"))).toMatch(/^43 in on the ground/);
  });

  it("GivenAReadingTwoOrMoreDaysOld_ThenNothing", () => {
    expect(say({}, new Date("2026-12-30T19:00:00Z"))).toBeNull();
    expect(say({}, new Date("2026-12-31T19:00:00Z"))).toBeNull();
  });

  it("GivenAReadingDatedAfterToday_ThenNothing", () => {
    expect(say({ date: "2026-12-30" })).toBeNull();
  });

  it("GivenLateEveningAtThePoint_ThenCountsDaysOnThePointsCalendar", () => {
    // 05:00 UTC on Dec 31 is still 10 PM on Dec 30 in Denver: Dec 29 is yesterday there.
    expect(isCurrentReading("2026-12-29", new Date("2026-12-31T05:00:00Z"), zone)).toBe(true);
    expect(isCurrentReading("2026-12-29", new Date("2026-12-31T08:00:00Z"), zone)).toBe(false);
  });
});

describe("lookUpStationReading", () => {
  const input = { latitude: "37.8989", longitude: "-107.7128" };
  const stateIn = (countryCode: string): ForecastState => ({
    status: "ready",
    input,
    forecast: { ...sample, point: { ...sample.point, countryCode } },
  });
  const source = () => {
    const getStationReading = vi.fn<SnowStationsSource["getStationReading"]>(async () => ({
      ok: true,
      station: null,
    }));
    return { getStationReading };
  };

  it("GivenAUsPoint_ThenAsksWithItsCoordinates", async () => {
    const api = source();
    expect(await lookUpStationReading(stateIn("US"), api)).toEqual({ ok: true, station: null });
    expect(api.getStationReading).toHaveBeenCalledWith({ latitude: 37.8989, longitude: -107.7128 });
  });

  it("GivenACanadianPointOrAFailedForecast_ThenMakesNoCall", async () => {
    const api = source();
    expect(await lookUpStationReading(stateIn("CA"), api)).toBeNull();
    expect(await lookUpStationReading({ status: "form", input, errors: {} }, api)).toBeNull();
    expect(api.getStationReading).not.toHaveBeenCalled();
  });
});

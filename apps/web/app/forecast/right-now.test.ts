import { describe, expect, it } from "vitest";
import type { ApiForecast } from "./forecast";
import type { NearbyStation } from "./nearby";
import {
  compassWord,
  conditionsNow,
  currentHour,
  nearestReading,
  rightNowReadings,
  skyNow,
  isCurrentReading,
  snowReading,
  weatherReadings,
  type ApiStationReading,
  type Conditions,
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
  visibilityFeet: 10_000,
};

describe("weatherReadings", () => {
  const reading = (change: Partial<Conditions>, i: number) =>
    weatherReadings({ ...full, ...change })[i];

  it("GivenEveryValue_ThenTemperatureWindAndSkyEachWithAQuietLine", () => {
    expect(weatherReadings(full)).toEqual([
      { label: "Temperature", value: "19°F", note: "Feels like 8°" },
      { label: "Wind", value: "12 mph", note: "From the southwest, gusts 24 mph" },
      { label: "Sky", value: "Cloudy", note: "Visibility 2 mi" },
    ]);
  });

  it("GivenOneMissingValue_ThenDropsOnlyThatPartAndNeverWritesADash", () => {
    expect(reading({ feelsLikeF: null }, 0)?.note).toBeNull();
    expect(reading({ temperatureF: null }, 0)).toEqual({
      label: "Feels like",
      value: "8°F",
      note: null,
    });
    expect(reading({ gustMph: null }, 1)?.note).toBe("From the southwest");
    expect(reading({ windFrom: null }, 1)?.note).toBe("Gusts 24 mph");
    expect(reading({ gustMph: null, windFrom: null }, 1)?.note).toBeNull();
    expect(reading({ windMph: null }, 1)).toEqual({ label: "Gusts", value: "24 mph", note: null });
    expect(reading({ visibilityFeet: null }, 2)?.note).toBeNull();
    expect(weatherReadings({ ...full, code: null })).toHaveLength(2);
    expect(weatherReadings({ ...full, code: 1234 })).toHaveLength(2);
  });

  it("GivenCalmWind_ThenNamesNoDirection", () => {
    expect(reading({ windMph: 0.2 }, 1)).toMatchObject({ value: "0 mph", note: "Gusts 24 mph" });
  });

  it("GivenNothingKnown_ThenNoReadings", () => {
    const none: Conditions = {
      temperatureF: null,
      feelsLikeF: null,
      windMph: null,
      windFrom: null,
      gustMph: null,
      code: null,
      visibilityFeet: null,
    };
    expect(weatherReadings(none)).toEqual([]);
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

describe("conditionsNow and rightNowReadings", () => {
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
    expect(rightNowReadings(withFeels(feels), at(12)).map((r) => r.label)).toEqual([
      "Temperature",
      "Wind",
      "Sky",
    ]);
  });

  it("GivenNoFeelsLikeSeries_ThenDropsThatPhraseOnly", () => {
    const [temperature] = rightNowReadings(withFeels(undefined), at(12));
    expect(temperature?.value).toMatch(/^-?\d+°F$/);
    expect(temperature?.note).toBeNull();
  });

  it("GivenNoHourForNow_ThenNoReadings", () => {
    expect(rightNowReadings(sample, new Date(Date.parse(times[0]!) - HOUR))).toEqual([]);
    expect(conditionsNow(sample, new Date(Date.parse(times.at(-1)!) + 2 * HOUR))).toBeNull();
  });

  it("GivenNoValueForTheHour_ThenNoReadings", () => {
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
    expect(rightNowReadings(blank, at(12))).toEqual([]);
  });
});

describe("snowReading", () => {
  const station: ApiStationReading = {
    date: "2026-12-28",
    readingAt: "2026-12-29T08:00:00Z",
    depthInches: 43.2,
    newSnow24hInches: 0.6,
  };
  const zone = "America/Denver";
  // Noon on the reading's day at the point.
  const now = new Date("2026-12-28T19:00:00Z");
  const say = (change: Partial<ApiStationReading> = {}, percent: number | null = 124, when = now) =>
    snowReading({ ...station, ...change }, percent, when, zone);

  it("GivenEveryValue_ThenTheDepthWithNewSnowAndPercentOfNormal", () => {
    expect(say()).toEqual({
      label: "Snow on the ground",
      value: "43″",
      note: "1″ new in 24 hours, snowpack 124% of normal",
    });
  });

  it("GivenAMissingValue_ThenDropsOnlyIt", () => {
    expect(say({}, null)?.note).toBe("1″ new in 24 hours");
    expect(say({ newSnow24hInches: null })?.note).toBe("Snowpack 124% of normal");
    expect(say({ newSnow24hInches: null }, null)?.note).toBeNull();
    expect(say({ depthInches: null })).toEqual({
      label: "New snow in 24 hours",
      value: "1″",
      note: "Snowpack 124% of normal",
    });
  });

  it("GivenZeroDepth_ThenStillSaysIt", () => {
    expect(say({ depthInches: 0 })?.value).toBe("0″");
  });

  it("GivenNoReadings_ThenNothing", () => {
    expect(say({ depthInches: null, newSnow24hInches: null })).toBeNull();
  });

  it("GivenAReadingFromYesterday_ThenStillSaysIt", () => {
    expect(say({}, null, new Date("2026-12-29T19:00:00Z"))?.value).toBe("43″");
  });

  it("GivenAReadingTwoOrMoreDaysOld_ThenNothing", () => {
    expect(say({}, 124, new Date("2026-12-30T19:00:00Z"))).toBeNull();
    expect(say({}, 124, new Date("2026-12-31T19:00:00Z"))).toBeNull();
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

describe("nearestReading", () => {
  const stations = { unavailable: [], sourceFailed: false, attributions: [] };

  it("GivenStations_ThenTheFirstSnotelOne", () => {
    const nearest = { name: "Red Mountain Pass", network: "SNOTEL" } as NearbyStation;
    const bc = { name: "St. Leon Creek", network: "BC snow station" } as NearbyStation;
    const answer = {
      ok: true as const,
      ...stations,
      stations: [bc, nearest, { ...nearest, name: "Idarado" }],
    };
    expect(nearestReading(answer)).toEqual({ ok: true, station: nearest });
  });

  it("GivenNoneInRangeOrAFailure_ThenNoStationOrNotOk", () => {
    expect(nearestReading({ ok: true, ...stations, stations: [] })).toEqual({
      ok: true,
      station: null,
    });
    expect(nearestReading({ ok: false })).toEqual({ ok: false });
  });
});

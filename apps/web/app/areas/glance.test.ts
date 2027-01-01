import { describe, expect, it } from "vitest";
import {
  dangerLine,
  endedAtText,
  reachedDailyLimit,
  type ApiGlanceAvalanche,
  type ApiGlanceWeather,
  type GlanceResult,
} from "./glance";

const weather = (over: Partial<ApiGlanceWeather> = {}): ApiGlanceWeather => ({
  status: "ok",
  snow: { low: 1.2, middle: 1.4, high: 1.9 },
  noSnow: false,
  modelsDisagree: false,
  gustMph: 34.4,
  next24h: null,
  next3d: null,
  next7d: null,
  days: [],
  ...over,
});

const avalanche = (over: Partial<ApiGlanceAvalanche> = {}): ApiGlanceAvalanche => ({
  status: "rated",
  level: 3,
  day: "today",
  dayName: "",
  center: "CAIC",
  warning: false,
  centerShortName: "CAIC",
  today: null,
  tomorrow: null,
  problems: [],
  issuedDate: "",
  ...over,
});

describe("endedAtText", () => {
  it("GivenALocalTimeWithItsOffset_WhenWorded_ThenTheAreasOwnClockTime", () => {
    expect(endedAtText("2026-12-31T16:30:00-07:00")).toBe("4:30 PM");
    expect(endedAtText("2026-12-31T00:05:00-07:00")).toBe("12:05 AM");
    expect(endedAtText("2026-12-31T12:00:00-07:00")).toBe("12:00 PM");
  });
});

describe("dangerLine", () => {
  it("GivenARatingToday_ThenTheLevelNumberAndWord", () => {
    expect(dangerLine(avalanche())).toEqual({
      level: 3,
      lead: "Danger on the forecast day",
      rating: "3 Considerable",
      tail: "",
    });
  });

  it("GivenAnEveningCanadianForecast_ThenNamesTheDay", () => {
    expect(dangerLine(avalanche({ day: "tomorrow", dayName: "Saturday", level: 4 }))).toMatchObject(
      { level: 4, lead: "Danger for Saturday", rating: "4 High" },
    );
    expect(dangerLine(avalanche({ day: "tomorrow" })).lead).toBe("Danger on the next forecast day");
  });

  it.each([
    ["expired", "No new avalanche forecast yet."],
    ["off_season", "The avalanche center is off-season."],
    ["no_zone", "No avalanche forecast covers this area."],
    ["no_forecast", "No avalanche forecast is published here today."],
    ["no_rating", "Avalanche danger: No rating"],
    ["early_season", "Avalanche danger: Early season"],
    ["summary", "The avalanche center published a summary with no danger rating."],
    ["failed", "The avalanche forecast didn't load."],
  ] as const)("Given %s_ThenSaysSoWithNoLevel", (status, words) => {
    expect(dangerLine(avalanche({ status, level: 3 }))).toEqual({
      level: null,
      lead: words,
      rating: "",
      tail: "",
    });
  });

  it("GivenLinkOnly_ThenTheZonesRatingOrJustTheLink", () => {
    expect(dangerLine(avalanche({ status: "link_only", level: 2 }))).toMatchObject({
      level: 2,
      lead: "Whole zone",
      rating: "2 Moderate",
    });
    expect(dangerLine(avalanche({ status: "link_only", level: null })).level).toBeNull();
  });

  it("GivenRatedWithALevelOffTheScale_ThenNoRating", () => {
    expect(dangerLine(avalanche({ level: 0 }))).toMatchObject({ level: null, rating: "" });
  });
});

describe("reachedDailyLimit", () => {
  const ok = (status: ApiGlanceWeather["status"]): GlanceResult => ({
    ok: true,
    glance: {
      elevationFeet: null,
      weather: weather({ status }),
      avalanche: avalanche(),
      station: null,
    },
  });

  it("GivenAnyAreaAtTheLimit_ThenTrue", () => {
    expect(reachedDailyLimit([ok("ok"), { ok: false }, ok("daily_limit")])).toBe(true);
    expect(reachedDailyLimit([ok("ok"), { ok: false }])).toBe(false);
  });
});

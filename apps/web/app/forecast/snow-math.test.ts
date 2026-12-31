import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { toHourly, type ApiForecast } from "./forecast";
import { sampleForecast } from "./sample";
import {
  daysSpan,
  NO_SNOW_BELOW,
  RAIN_MIN_INCHES,
  snowMathParagraphs,
  snowType,
  SNOW_MATH_TITLE,
  SNOW_TYPE_MIN_INCHES,
  SNOW_TYPES,
  stakeMathText,
} from "./snow-math";
import { readingsAt } from "./stake";

describe("stakeMathText", () => {
  it("GivenAnHourOfSnow_WhenRead_ThenShowsWaterTimesTheRatioAsASumThatAddsUp", () => {
    expect(stakeMathText(0.21, 0.21, 0, 14.4)).toBe(
      "This hour's snow, average of the models: 3.0″. Water in it: 0.21″, at 14.4 to 1",
    );
  });

  it("GivenARatioThatRoundingWouldChange_WhenRead_ThenTheSumMatchesTheMiddleSnowOfWaterTimesRatio", () => {
    // 0.21 × 14.4 is 3.0 in. Rounding the ratio to 14 gave 2.9, beside a reading of 3.0.
    const text = stakeMathText(0.21, 0.21, 0, 14.4)!;
    expect(text).toContain(`: ${(0.21 * 14.4).toFixed(1)}″. Water in it`);
    expect(stakeMathText(0.5, 0.5, 0, 12)).toBe(
      "This hour's snow, average of the models: 6.0″. Water in it: 0.50″, at 12 to 1",
    );
  });

  it("GivenPartOfTheWaterIsRain_WhenRead_ThenSaysSoWithoutASum", () => {
    expect(stakeMathText(0.3, 0.1, 0.2, 9)).toBe(
      "Water (rain and melted snow) this hour, average of the models: 0.30″, part rain",
    );
    expect(stakeMathText(0.3, 0, 0.3, 6)).toBe(
      "Water (rain and melted snow) this hour, average of the models: 0.30″, all rain",
    );
  });

  it("GivenADryOrMissingHour_WhenRead_ThenShowsNothingNeverZero", () => {
    expect(stakeMathText(0, 0, 0, 12)).toBeNull();
    expect(stakeMathText(0.001, 0.001, 0, 12)).toBeNull();
    expect(stakeMathText(null, null, null, 12)).toBeNull();
  });

  it("GivenNoRatioOrNoRainValue_WhenRead_ThenShowsOnlyTheWater", () => {
    expect(stakeMathText(0.05, 0.05, 0, null)).toBe(
      "Water (rain and melted snow) this hour, average of the models: 0.05″",
    );
    expect(stakeMathText(0.05, null, null, 12)).toBe(
      "Water (rain and melted snow) this hour, average of the models: 0.05″",
    );
  });
});

describe("snowType", () => {
  /** One model with `snow` at `ratio`, and some rain. */
  const at = (snow: number, ratio: number, rain = 0) => ({
    snow,
    snowWater: snow / ratio,
    rainWater: rain,
  });

  it.each([
    [5, "Wet"],
    [7.9, "Wet"],
    [8, "Dense"],
    [10.9, "Dense"],
    [11, "Average"],
    [14.9, "Average"],
    [15, "Light"],
    [19.9, "Light"],
    [20, "Very light"],
    [25, "Very light"],
  ])("GivenARatioOf%s_WhenNamed_ThenItIs%s", (ratio, word) => {
    // 3.3″ over 0.3″ is a hair under 11 in a computer's numbers; the word must not turn on that.
    for (const snow of [0.5, 3.3, 11]) expect(snowType([at(snow, ratio)])!.word).toBe(word);
  });

  it("GivenSnow_WhenOpened_ThenOneSentenceGivesTheWaterTheRatioAndTheSnow", () => {
    expect(snowType([{ snow: 11.2, snowWater: 0.8, rainWater: 0 }])).toEqual({
      word: "Average",
      line: "0.8″ of water at about 14 to 1 makes 11″ of snow",
      ratio: 14,
    });
    // Small amounts keep the digits that make the sum add up.
    expect(snowType([{ snow: 1.5, snowWater: 0.15, rainWater: 0 }])!.line).toBe(
      "0.15″ of water at about 10 to 1 makes 1.5″ of snow",
    );
  });

  it("GivenSeveralModels_WhenNamed_ThenTheRatioIsTheirAverageSnowOverTheirAverageWater", () => {
    const type = snowType([
      { snow: 4, snowWater: 0.5, rainWater: 0 },
      { snow: 12, snowWater: 0.5, rainWater: 0 },
    ])!;
    expect(type).toEqual({
      word: "Light",
      line: "0.5″ of water at about 16 to 1 makes 8.0″ of snow",
      ratio: 16,
    });
  });

  it("GivenUnderHalfAnInch_WhenNamed_ThenThereIsNoWord", () => {
    expect(snowType([at(0.49, 12)])).toBeNull();
    expect(snowType([at(0, 12)])).toBeNull();
    expect(snowType([])).toBeNull();
  });

  it("GivenRain_WhenNamed_ThenItSaysRainAndSnowOrRain", () => {
    expect(snowType([at(4.5, 9, 0.3)])).toEqual({
      word: "Rain and snow",
      line: "0.30″ of rain, and 0.5″ of water at about 9 to 1 makes 4.5″ of snow",
      ratio: 9,
    });
    // Too little snow for a snow word still says what falls.
    expect(snowType([at(0.4, 8, 0.02)])!.word).toBe("Rain and snow");
    // The day says "No snow", so the word can't say snow.
    expect(snowType([at(0.2, 8, 0.6)])).toEqual({ word: "Rain", line: "0.6″ of rain and no snow" });
  });

  it("GivenOneModelsRain_WhenTheOthersHaveNone_ThenTheDayIsStillSnow", () => {
    expect(snowType([at(4, 10), at(4, 10), at(4, 10, 0.2)])!.word).toBe("Dense");
  });

  it("GivenNoModelSplitsItsWater_WhenNamed_ThenThereIsNoWordAndNeverAZero", () => {
    expect(snowType([{ snow: 4, snowWater: null, rainWater: null }])).toBeNull();
    // A model with no split leaves the ratio to the others.
    expect(snowType([{ snow: 9, snowWater: null, rainWater: null }, at(3, 10)])!.line).toBe(
      "0.30″ of water at about 10 to 1 makes 3.0″ of snow",
    );
  });

  it("GivenTheDailyEmail_WhenItPicksAWord_ThenItsLimitsAreThePages", () => {
    const go = readFileSync(
      new URL("../../../api/internal/weather/snowtype.go", import.meta.url),
      "utf8",
    );
    const words = [...go.matchAll(/^\t\{"([A-Za-z ]+)", (\d+|math\.Inf\(1\))\},$/gm)].map((m) => ({
      word: m[1],
      under: m[2] === "math.Inf(1)" ? Infinity : Number(m[2]),
    }));
    expect(words).toEqual([...SNOW_TYPES]);
    const limit = (name: string) => Number(new RegExp(`${name} = ([\\d.]+)`).exec(go)?.[1]);
    expect(limit("snowTypeNoSnowBelow")).toBe(NO_SNOW_BELOW);
    expect(limit("snowTypeMinInches")).toBe(SNOW_TYPE_MIN_INCHES);
    expect(limit("snowTypeRainMinInches")).toBe(RAIN_MIN_INCHES);
  });
});

describe("snowMathParagraphs", () => {
  const GFS = { key: "gfs", name: "GFS" };
  const NBM = { key: "nbm", name: "NBM" };
  const RRFS = { key: "rrfs", name: "RRFS" };

  it("GivenNbmAndTemperatureHours_WhenExplained_ThenSaysWhereTheRatioCameFromAndItsRange", () => {
    const paragraphs = snowMathParagraphs(
      [16.7, 16.7, 9, 6.2],
      ["nbm", "nbm", "temperature", "temperature"],
      daysSpan(7),
      [NBM, GFS],
      null,
    );
    expect(paragraphs[0]).toMatch(/^Snow is water times a snow ratio/);
    expect(paragraphs[1]).toBe(
      "Water is smaller than snow because an inch of water makes about 10 to 20 inches of snow. For example, 11″ of snow at 14 to 1. Water in it: 0.8″.",
    );
    expect(paragraphs[2]).toMatch(/Colder snow is lighter/);
    expect(paragraphs[2]).toMatch(/Warm, strong wind .* can take up to 6 off/);
    expect(paragraphs[3]).toBe(
      "Over the next 7 days, the ratio came from NBM's own ratio, in 6-hour blocks cold and wet enough to trust it (28°F or colder, at least 0.05″ of water) for 2 hours and the models' middle temperature and the wind above the ground for 2 hours. It runs from 6 to 17.",
    );
    expect(paragraphs.join(" ")).toMatch(/NBM's snow is NBM's own/);
    expect(paragraphs[5]).toBe(
      "The water under each model's snow includes rain. Medi splits it by the models' middle temperature: all snow at 32°F or colder, all rain at 38°F or warmer, and a mix between. NBM's split is its own. Rain makes no snow, so water times the ratio can be more than the snow shown.",
    );
  });

  it("GivenOneSourceAndOneRatio_WhenExplained_ThenSaysItOnce", () => {
    const [, , , where] = snowMathParagraphs([12], ["default"], daysSpan(1), [NBM], null);
    expect(where).toBe(
      "Over the next day, the ratio came from a default of 12, where no model had a temperature for 1 hour. It is 12 every hour.",
    );
  });

  it("GivenAnApiWithNoSource_WhenExplained_ThenSaysItDidNotSay", () => {
    const [, , , where] = snowMathParagraphs([null, null], [null, null], daysSpan(7), [NBM], null);
    expect(where).toBe("Over the next 7 days, the forecast didn't say where the ratio came from.");
  });

  it("GivenNoNbm_WhenExplained_ThenDoesNotNameNbm", () => {
    const paragraphs = snowMathParagraphs([9], ["temperature"], daysSpan(7), [GFS], null);
    expect(paragraphs.join(" ")).not.toContain("NBM");
    expect(paragraphs[4]).toBe(
      "Each model's snow is the snow part of its water times the hour's ratio.",
    );
  });

  it.each([
    {
      models: [NBM, GFS, RRFS],
      fromFeet: 11087,
      start:
        "NBM's and RRFS's snow starts from their own at 11,087 ft, and Medi changes it for the temperature at this elevation.",
    },
    {
      models: [GFS, RRFS],
      fromFeet: 11087,
      start:
        "RRFS's snow starts from RRFS's own at 11,087 ft, and Medi changes it for the temperature at this elevation.",
    },
    {
      models: [NBM, GFS, RRFS],
      fromFeet: null,
      start:
        "NBM's and RRFS's snow is their own: each has its own ratio, and Medi doesn't change it.",
    },
  ])(
    "GivenRrfs_WhenExplained_ThenItsSnowIsNotSaidToBeWaterTimesTheRatio ($models.length models from $fromFeet)",
    ({ models, fromFeet, start }) => {
      const paragraphs = snowMathParagraphs([9], ["temperature"], daysSpan(7), models, fromFeet);
      expect(paragraphs[4]).toBe(
        `${start} Every other model's snow is the snow part of its water times the hour's ratio.`,
      );
    },
  );

  it("GivenAForecastAtAnotherElevation_WhenExplained_ThenNbmsRatioAndSnowAreSaidToBeChangedFromThePlaces", () => {
    const paragraphs = snowMathParagraphs(
      [16.8, 15],
      ["nbm", "temperature"],
      daysSpan(7),
      [NBM, GFS],
      11087,
    );
    expect(paragraphs[3]).toBe(
      "Over the next 7 days, the ratio came from NBM's own ratio at 11,087 ft, changed for the temperature at this elevation, in 6-hour blocks cold and wet enough to trust it (28°F or colder, at least 0.05″ of water) for 1 hour and the models' middle temperature and the wind above the ground for 1 hour. It runs from 15 to 17.",
    );
    expect(paragraphs[4]).toBe(
      "NBM's snow starts from NBM's own at 11,087 ft, and Medi changes it for the temperature at this elevation. Every other model's snow is the snow part of its water times the hour's ratio.",
    );
    expect(paragraphs.join(" ")).not.toContain("Medi doesn't change it");
  });

  it("HasItsTitle", () => {
    expect(SNOW_MATH_TITLE).toBe("How snow is worked out");
  });
});

describe("the stake's snow math", () => {
  it("GivenTheApisRatios_WhenTheStakeIsOnASnowyHour_ThenTheReadingShowsTheSum", () => {
    const base = sampleForecast();
    const n = base.hourly.times.length;
    // One model with 0.10 in of snow water an hour and no rain.
    const forecast: ApiForecast = {
      ...base,
      models: [{ id: "GfsSeamless", name: "GFS", primary: true }],
      hourly: {
        times: base.hourly.times,
        snowRatio: base.hourly.times.map(() => 15),
        snowRatioSource: base.hourly.times.map(() => "temperature"),
        models: [
          {
            ...base.hourly.models.find((m) => m.model === "GfsSeamless")!,
            precipitation: Array.from({ length: n }, () => 0.1),
            snowWater: Array.from({ length: n }, () => 0.1),
            rainWater: Array.from({ length: n }, () => 0),
          },
        ],
      },
    };
    const hourly = toHourly(forecast);
    expect(hourly.snowRatioSource[0]).toBe("temperature");
    expect(readingsAt(hourly, 3).snowMath).toBe(
      "This hour's snow, average of the models: 1.5″. Water in it: 0.10″, at 15 to 1",
    );
  });
});

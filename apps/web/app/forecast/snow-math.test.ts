import { describe, expect, it } from "vitest";
import { toHourly, type ApiForecast } from "./forecast";
import { sampleForecast } from "./sample";
import { daysSpan, snowMathParagraphs, stakeMathText, SNOW_MATH_TITLE } from "./snow-math";
import { readingsAt } from "./stake";

describe("stakeMathText", () => {
  it("GivenAnHourOfSnow_WhenRead_ThenShowsWaterTimesTheRatioAsASumThatAddsUp", () => {
    expect(stakeMathText(0.21, 0.21, 0, 14.4)).toBe(
      "This hour's water, middle of the models: 0.21 in × 14.4 = 3.0 in of snow",
    );
  });

  it("GivenARatioThatRoundingWouldChange_WhenRead_ThenTheSumMatchesTheMiddleSnowOfWaterTimesRatio", () => {
    // 0.21 × 14.4 is 3.0 in. Rounding the ratio to 14 gave 2.9, beside a reading of 3.0.
    const text = stakeMathText(0.21, 0.21, 0, 14.4)!;
    expect(text).toContain("= " + (0.21 * 14.4).toFixed(1) + " in of snow");
    expect(stakeMathText(0.5, 0.5, 0, 12)).toBe(
      "This hour's water, middle of the models: 0.50 in × 12 = 6.0 in of snow",
    );
  });

  it("GivenPartOfTheWaterIsRain_WhenRead_ThenSaysSoWithoutASum", () => {
    expect(stakeMathText(0.3, 0.1, 0.2, 9)).toBe(
      "This hour's water, middle of the models: 0.30 in, part rain",
    );
    expect(stakeMathText(0.3, 0, 0.3, 6)).toBe(
      "This hour's water, middle of the models: 0.30 in, all rain",
    );
  });

  it("GivenADryOrMissingHour_WhenRead_ThenShowsNothingNeverZero", () => {
    expect(stakeMathText(0, 0, 0, 12)).toBeNull();
    expect(stakeMathText(0.001, 0.001, 0, 12)).toBeNull();
    expect(stakeMathText(null, null, null, 12)).toBeNull();
  });

  it("GivenNoRatioOrNoRainValue_WhenRead_ThenShowsOnlyTheWater", () => {
    expect(stakeMathText(0.05, 0.05, 0, null)).toBe(
      "This hour's water, middle of the models: 0.05 in",
    );
    expect(stakeMathText(0.05, null, null, 12)).toBe(
      "This hour's water, middle of the models: 0.05 in",
    );
  });
});

describe("snowMathParagraphs", () => {
  it("GivenNbmAndTemperatureHours_WhenExplained_ThenSaysWhereTheRatioCameFromAndItsRange", () => {
    const paragraphs = snowMathParagraphs(
      [16.7, 16.7, 9, 6.2],
      ["nbm", "nbm", "temperature", "temperature"],
      daysSpan(7),
      true,
    );
    expect(paragraphs[0]).toMatch(/^Snow is water times a snow ratio/);
    expect(paragraphs[1]).toMatch(/Colder snow is lighter/);
    expect(paragraphs[2]).toBe(
      "Over the next 7 days, the ratio came from NBM's own ratio, in 6-hour blocks cold and wet enough to trust it (28°F or colder, at least 0.05 in of water) for 2 hours and the models' middle temperature for 2 hours. It runs from 6 to 17.",
    );
    expect(paragraphs.join(" ")).toMatch(/NBM's snow is NBM's own/);
    expect(paragraphs.join(" ")).toMatch(/Water includes rain/);
  });

  it("GivenOneSourceAndOneRatio_WhenExplained_ThenSaysItOnce", () => {
    const [, , where] = snowMathParagraphs([12], ["default"], daysSpan(1), true);
    expect(where).toBe(
      "Over the next day, the ratio came from a default of 12, where no model had a temperature for 1 hour. It is 12 every hour.",
    );
  });

  it("GivenAnApiWithNoSource_WhenExplained_ThenSaysItDidNotSay", () => {
    const [, , where] = snowMathParagraphs([null, null], [null, null], daysSpan(7), true);
    expect(where).toBe("Over the next 7 days, the forecast didn't say where the ratio came from.");
  });

  it("GivenNoNbm_WhenExplained_ThenDoesNotNameNbm", () => {
    const paragraphs = snowMathParagraphs([9], ["temperature"], daysSpan(7), false);
    expect(paragraphs.join(" ")).not.toContain("NBM");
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
      "This hour's water, middle of the models: 0.10 in × 15 = 1.5 in of snow",
    );
  });
});

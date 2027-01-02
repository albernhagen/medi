import { describe, expect, it } from "vitest";
import {
  distance,
  elevation,
  fullTemperature,
  hasLength,
  hasMetricUnit,
  hourWater,
  length,
  lengthNumber,
  lengthRange,
  measureFrom,
  measureIn,
  speed,
  speedRange,
  spokenLengths,
  spokenTemperature,
  temperature,
  temperatureRange,
  tenthsRange,
  tickLabel,
  unitsFrom,
  unitSuffix,
  UNIT_SYSTEM,
} from "./units";

describe("imperial lengths", () => {
  it("GivenTheDefault_ThenTheSystemIsImperial", () => {
    expect(UNIT_SYSTEM).toBe("imperial");
    expect(length(35)).toBe("35″");
  });

  it("GivenOneLength_ThenTheDoublePrimeWithNoSpace", () => {
    expect(length(35, { system: "imperial" })).toBe("35″");
    expect(length(0.5, { system: "imperial" })).toBe("0.5″");
    expect(length(0)).toBe("0″");
  });

  it("GivenPeopleRounding_ThenOneDecimalUnder1AndWholeAbove", () => {
    expect(length(0.44)).toBe("0.4″");
    expect(length(0.04)).toBe("0″");
    expect(length(0.96)).toBe("1″");
    expect(length(6.4)).toBe("6″");
    expect(length(10.5)).toBe("11″");
  });

  it("GivenEachRounding_ThenKeepsThePlacesRules", () => {
    expect(length(3.14, { rounding: "tenths" })).toBe("3.1″");
    expect(length(3, { rounding: "tenths" })).toBe("3.0″");
    expect(length(0.114, { kind: "water", rounding: "hundredths" })).toBe("0.11″");
    expect(length(43.6, { rounding: "whole" })).toBe("44″");
  });

  it("GivenARange_ThenTheMarkOnceAfterTheHigherEnd", () => {
    expect(lengthRange(9.2, 14.6)).toBe("9–15″");
    expect(lengthRange(0.4, 1.6)).toBe("0.4–2″");
    expect(lengthRange(0.7, 7.9, { rounding: "tenths" })).toBe("0.7–7.9″");
    // A lower end that rounds to zero is a plain 0 (MEDI-654).
    expect(lengthRange(0.04, 0.1, { rounding: "tenths" })).toBe("0–0.1″");
    expect(lengthRange(0, 0, { rounding: "tenths" })).toBe("0.0″");
  });

  it("GivenARangeWhoseEndsRoundAlike_ThenOneNumber", () => {
    expect(lengthRange(6.1, 6.4)).toBe("6″");
  });

  it("GivenTheUnitAlone_ThenTheMarkForAnAxisLabel", () => {
    expect(unitSuffix()).toBe("″");
    expect(lengthNumber(35)).toBe("35");
  });
});

describe("distance", () => {
  it.each([
    [0.34, "0.3 miles", "0.5 km"],
    [1, "1 mile", "1.6 km"],
    [4.24, "4.2 miles", "6.8 km"],
    [9.96, "10 miles", "16 km"],
    [50 / 1.609344, "31 miles", "50 km"],
  ])("Given %s miles_ThenTheUnitsSystemDecidesTheWords", (miles, imperial, metric) => {
    expect(distance(miles)).toBe(imperial);
    expect(distance(miles, "metric")).toBe(metric);
  });
});

describe("metric lengths", () => {
  const metric = { system: "metric" } as const;

  it("GivenSnow_ThenCentimetresWithASpace", () => {
    expect(length(35, metric)).toBe("89 cm");
    expect(length(0.2, metric)).toBe("0.5 cm");
    expect(unitSuffix(metric)).toBe(" cm");
  });

  it("GivenARange_ThenTheUnitOnceAfterTheHigherEnd", () => {
    expect(lengthRange(9, 15, metric)).toBe("23–38 cm");
    expect(lengthRange(6.2, 6.3, metric)).toBe("16 cm");
  });

  it("GivenWater_ThenMillimetres", () => {
    expect(length(0.43, { ...metric, kind: "water" })).toBe("11 mm");
    expect(length(0.02, { ...metric, kind: "water", rounding: "hundredths" })).toBe("0.5 mm");
    expect(unitSuffix({ ...metric, kind: "water" })).toBe(" mm");
  });

  it("GivenAnyImperialRounding_ThenMetricRoundsThePeopleWay", () => {
    expect(length(3.14, { ...metric, rounding: "tenths" })).toBe("8 cm");
    expect(length(43.6, { ...metric, rounding: "whole" })).toBe("111 cm");
  });
});

describe("spoken lengths", () => {
  it("GivenALength_ThenSaysInchesInWords", () => {
    expect(spokenLengths("35″")).toBe("35 inches");
    expect(spokenLengths("1″ or more")).toBe("1 inch or more");
    expect(spokenLengths("0.02″ snow, 0.01″ rain")).toBe("0.02 inches snow, 0.01 inches rain");
  });

  it("GivenARange_ThenSaysToBetweenTheEnds", () => {
    expect(spokenLengths("9–15″ from Saturday morning")).toBe(
      "9 to 15 inches from Saturday morning",
    );
  });

  it("GivenMetric_ThenSaysTheUnitInWords", () => {
    expect(spokenLengths("23–38 cm")).toBe("23 to 38 centimetres");
    expect(spokenLengths("11 mm")).toBe("11 millimetres");
  });

  it("GivenAMetricElevationDistanceOrWind_ThenItsUnitInWords (MEDI-899)", () => {
    expect(spokenLengths("Pass, 3,358 m, CAIC")).toBe("Pass, 3,358 metres, CAIC");
    expect(spokenLengths("2,750–3,000 m")).toBe("2,750 to 3,000 metres");
    // A thousands comma belongs to the number, so 2,001 isn't read as one.
    expect(spokenLengths("2,001 m")).toBe("2,001 metres");
    expect(spokenLengths("1 m")).toBe("1 metre");
    expect(spokenLengths("0.8 km away")).toBe("0.8 kilometres away");
    expect(spokenLengths("gusts 51 km/h, wind 1 km/h")).toBe(
      "gusts 51 kilometres an hour, wind 1 kilometre an hour",
    );
    expect(hasLength("3,358 m")).toBe(true);
  });

  it("GivenFeetMilesOrMph_ThenUnchanged", () => {
    for (const text of ["11,018 ft", "0.5 mi", "gusts 32 mph", "3 models", "2 PM"]) {
      expect(spokenLengths(text)).toBe(text);
      expect(hasLength(text)).toBe(false);
    }
  });

  it("GivenATemperature_ThenFahrenheitAsBeforeAndCelsiusInWords (MEDI-899)", () => {
    expect(spokenTemperature("19–23°")).toBe("19 to 23°F");
    expect(spokenTemperature("-5 to 3°", "metric")).toBe("-5 to 3 degrees Celsius");
    expect(spokenTemperature("-1°", "metric")).toBe("-1 degree Celsius");
  });

  it("GivenTextWithNoLength_ThenUnchanged", () => {
    expect(spokenLengths("No snow")).toBe("No snow");
    expect(hasLength("No snow")).toBe(false);
    expect(hasLength("Gusts 21 mph")).toBe(false);
    expect(hasLength("Up 3″ in 7 days")).toBe(true);
  });
});

describe("temperatures and wind (MEDI-641)", () => {
  it("GivenATemperature_ThenWholeDegreesWithTheMarkAndZeroHasNoMinus", () => {
    expect(temperature(21.4)).toBe("21°");
    expect(temperature(-3.6)).toBe("-4°");
    expect(temperature(-0.4)).toBe("0°");
  });

  it("GivenATemperatureRange_ThenTheMarkOnceAndToBelowZero", () => {
    expect(temperatureRange(18.6, 23.2)).toBe("19–23°");
    expect(temperatureRange(-0.3, 4)).toBe("0–4°");
    expect(temperatureRange(-4.9, 3.2)).toBe("-5 to 3°");
    expect(temperatureRange(-12, -4)).toBe("-12 to -4°");
    expect(temperatureRange(20.8, 21.3)).toBe("21°");
  });

  it("GivenAWind_ThenWholeMphAndARangeOfNumbersAlone", () => {
    expect(speed(32.4)).toBe("32 mph");
    expect(speedRange(26.4, 37.9)).toBe("26–38");
    expect(speedRange(8.1, 8.4)).toBe("8");
  });
});

describe("metric temperatures, wind and elevations (MEDI-897)", () => {
  it("GivenATemperature_ThenWholeCelsiusAndZeroHasNoMinus", () => {
    expect(temperature(32, "metric")).toBe("0°");
    expect(temperature(31.5, "metric")).toBe("0°");
    expect(temperature(21.4, "metric")).toBe("-6°");
    expect(temperatureRange(18.6, 23.2, "metric")).toBe("-7 to -5°");
    expect(temperatureRange(33.8, 41, "metric")).toBe("1–5°");
  });

  it("GivenAWind_ThenWholeKilometresAnHour", () => {
    expect(speed(10, "metric")).toBe("16 km/h");
    expect(speedRange(26.4, 37.9, "metric")).toBe("42–61");
  });

  it("GivenAnElevation_ThenWholeFeetOrMetresWithACommaInThousands", () => {
    expect(elevation(11018)).toBe("11,018 ft");
    expect(elevation(11018, "metric")).toBe("3,358 m");
    expect(elevation(900.4)).toBe("900 ft");
    expect(elevation(900, "metric")).toBe("274 m");
    expect(elevation(-1, "metric")).toBe("0 m");
  });
});

describe("chart tick labels", () => {
  const ticks = [5, 10];
  const axis = (options: Parameters<typeof tickLabel>[2]) =>
    ticks.map((t, i) => tickLabel(t, i === ticks.length - 1, options));

  it("GivenImperial_ThenInchNumbersWithTheMarkOnTheTopTick", () => {
    expect(axis({})).toEqual(["5", "10″"]);
    expect(tickLabel(0.5, true, { kind: "water" })).toBe("0.5″");
    expect(tickLabel(1.5, false)).toBe("1.5");
  });

  it("GivenMetric_ThenARoundMetricTickReadsAsPicked (MEDI-898)", () => {
    const picked = (kind: "snow" | "water", values: number[]) =>
      values.map((v, i) =>
        tickLabel(measureFrom(kind, v, "metric"), i === values.length - 1, {
          system: "metric",
          kind,
        }),
      );
    expect(picked("snow", [10, 20])).toEqual(["10", "20 cm"]);
    expect(picked("snow", [0.5, 1, 1.5])).toEqual(["0.5", "1", "1.5 cm"]);
    expect(picked("water", [0, 500, 1000])).toEqual(["0", "500", "1000 mm"]);
  });
});

describe("what the forecast page needs in metric (MEDI-898)", () => {
  it.each([
    ["snow", 10, 25.4],
    ["water", 1, 25.4],
    ["temperature", 23, -5],
    ["speed", 10, 16.09344],
    ["elevation", 1000, 304.8],
  ] as const)("GivenA %s_ThenItGoesToTheReadersUnitAndBack", (kind, api, metric) => {
    expect(measureIn(kind, api, "metric")).toBeCloseTo(metric, 8);
    expect(measureFrom(kind, metric, "metric")).toBeCloseTo(api, 8);
    expect(measureIn(kind, api, "imperial")).toBe(api);
    expect(measureFrom(kind, api, "imperial")).toBe(api);
  });

  it("GivenACloseRange_ThenItStaysTwoNumbersToATenth", () => {
    expect(tenthsRange(4.6, 5.2)).toBe("4.6–5.2″");
    expect(tenthsRange(4.76, 4.89, "metric")).toBe("12.1–12.4 cm");
  });

  it("GivenAnHoursWater_ThenHundredthsOfAnInchOrTenthsOfAMillimetre", () => {
    expect(hourWater(0.05)).toBe("0.05″");
    expect(hourWater(0.05, "metric")).toBe("1.3 mm");
  });

  it("GivenATemperatureInASentence_ThenItHasItsLetterAndIsHeardInWords", () => {
    expect(fullTemperature(28)).toBe("28°F");
    expect(fullTemperature(28, "metric")).toBe("-2°C");
    expect(spokenLengths("-5 to -2°C, then 1°C")).toBe(
      "-5 to -2 degrees Celsius, then 1 degree Celsius",
    );
    expect(spokenLengths("-5 to -1°C")).toBe("-5 to -1 degrees Celsius");
    expect(spokenLengths("28°F")).toBe("28°F");
  });

  it("GivenText_ThenOnlyAMetricUnitCounts", () => {
    expect(["13 cm", "-2°C", "3,358 m"].every(hasMetricUnit)).toBe(true);
    expect(["13″", "28°F", "11,018 ft", "3 models"].some(hasMetricUnit)).toBe(false);
  });

  it("GivenWhatABrowserSentAsUnits_ThenAnythingButMetricIsInches", () => {
    expect(unitsFrom("metric")).toBe("metric");
    for (const odd of ["imperial", "METRIC", null, undefined, 1, {}]) {
      expect(unitsFrom(odd)).toBe("imperial");
    }
  });
});

import { describe, expect, it, vi } from "vitest";
import {
  LATITUDE_MESSAGE,
  LONGITUDE_MESSAGE,
  NOT_COVERED_MESSAGE,
  REJECTED_MESSAGE,
  UNAVAILABLE_MESSAGE,
  lookUpLocation,
  parseCoordinates,
  type ForecastPoint,
  type ForecastPointResult,
} from "./location-lookup";

const point: ForecastPoint = {
  coordinates: { latitude: 39.115, longitude: -107.658 },
  elevation: { feet: 10_000, meters: 3048 },
  location: {
    name: "Marble",
    county: "Gunnison County",
    state: "Colorado",
    country: "US",
    countryCode: "us",
  },
  timeZone: "America/Denver",
};

function sourceReturning(result: ForecastPointResult) {
  return { getForecastPoint: vi.fn(async () => result) };
}

describe("parseCoordinates", () => {
  it.each([
    ["39.115", "-107.658", 39.115, -107.658],
    [" 90 ", "180", 90, 180],
    ["-90", "-180", -90, -180],
    ["+.5", "0", 0.5, 0],
    ["12.", "-0.25", 12, -0.25],
  ])(
    "GivenInRangeDecimals_WhenParsed_ThenReturnsNumbers (%s, %s)",
    (lat, lon, latitude, longitude) => {
      expect(parseCoordinates({ latitude: lat, longitude: lon })).toEqual({
        ok: true,
        coordinates: { latitude, longitude },
      });
    },
  );

  it.each(["", "  ", "abc", "1e2", "0x10", "Infinity", "NaN", "90.0001", "-91", "1,5"])(
    "GivenBadLatitude_WhenParsed_ThenReturnsLatitudeMessageOnly (%j)",
    (lat) => {
      expect(parseCoordinates({ latitude: lat, longitude: "10" })).toEqual({
        ok: false,
        errors: { latitude: LATITUDE_MESSAGE },
      });
    },
  );

  it("GivenBothOutOfRange_WhenParsed_ThenReturnsBothMessages", () => {
    expect(parseCoordinates({ latitude: "100", longitude: "181" })).toEqual({
      ok: false,
      errors: { latitude: LATITUDE_MESSAGE, longitude: LONGITUDE_MESSAGE },
    });
  });
});

describe("lookUpLocation", () => {
  it("GivenValidInput_WhenSourceFindsThePoint_ThenReturnsFoundWithParsedCoordinates", async () => {
    const source = sourceReturning({ ok: true, point });
    const input = { latitude: "39.115", longitude: "-107.658" };

    const state = await lookUpLocation(input, source);

    expect(state).toEqual({ status: "found", input, point });
    expect(source.getForecastPoint).toHaveBeenCalledWith({ latitude: 39.115, longitude: -107.658 });
  });

  it("GivenInvalidInput_WhenLookedUp_ThenReturnsInvalidWithoutCallingTheSource", async () => {
    const source = sourceReturning({ ok: true, point });
    const input = { latitude: "north", longitude: "-107" };

    const state = await lookUpLocation(input, source);

    expect(state).toEqual({ status: "invalid", input, errors: { latitude: LATITUDE_MESSAGE } });
    expect(source.getForecastPoint).not.toHaveBeenCalled();
  });

  it.each([
    ["rejected", REJECTED_MESSAGE],
    ["not_covered", NOT_COVERED_MESSAGE],
    ["unavailable", UNAVAILABLE_MESSAGE],
  ] as const)(
    "GivenSourceFails_%s_WhenLookedUp_ThenReturnsErrorMessage",
    async (failure, message) => {
      const input = { latitude: "1", longitude: "2" };
      const state = await lookUpLocation(input, sourceReturning({ ok: false, failure }));
      expect(state).toEqual({ status: "error", input, message });
    },
  );
});

describe("messages", () => {
  it("GivenNotCovered_WhenShown_ThenSaysUsAndCanadaOnlyAndNotUnreachable", () => {
    expect(NOT_COVERED_MESSAGE).toContain("US and Canada");
    expect(NOT_COVERED_MESSAGE).not.toMatch(/reach/i);
  });
});

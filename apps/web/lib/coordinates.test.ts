import { describe, expect, it } from "vitest";
import {
  LATITUDE_MESSAGE,
  LONGITUDE_MESSAGE,
  parseCoordinatePair,
  parseCoordinates,
} from "./coordinates";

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

describe("parseCoordinatePair", () => {
  it.each([
    ["39.11, -107.65", 39.11, -107.65],
    ["39.11,-107.65", 39.11, -107.65],
    [" 39.115 -107.658 ", 39.115, -107.658],
    ["-90 , 180", -90, 180],
  ])("GivenAPastedPair_WhenParsed_ThenReturnsThePoint (%s)", (text, latitude, longitude) => {
    expect(parseCoordinatePair(text)).toEqual({ latitude, longitude });
  });

  it.each(["red mountain", "39.11", "91, -107", "39.11, -181", "39.11, -107.65, 3", "1e3, 4", ""])(
    "GivenTextThatIsNotAPairInRange_WhenParsed_ThenReturnsNull (%s)",
    (text) => {
      expect(parseCoordinatePair(text)).toBeNull();
    },
  );
});

import { describe, expect, it } from "vitest";
import { ageText, chancesTime, dated, isOld } from "./freshness";

const at = (iso: string) => Date.parse(iso);
const ISO = "2026-12-31T09:17:00Z";
const DENVER = "America/Denver";
const HOUR = 60 * 60 * 1000;

describe("dated", () => {
  it("GivenATime_ThenItHasTheDateAndTheAreasZoneOnEveryDay", () => {
    expect(dated("weather", ISO, DENVER).text).toBe("Thu, Dec 31, 2:17 AM MST");
    expect(dated("weather", ISO, "America/Los_Angeles").text).toBe("Thu, Dec 31, 1:17 AM PST");
  });

  it.each([
    ["weather", 6],
    ["weatherOffice", 24],
    ["snotelStation", 30],
    ["bcStation", 6],
    ["aiSummary", 24],
    ["reports", 26],
    ["video", 36],
  ] as const)("GivenA %s time_ThenItIsOldOnlyPast%iHours", (source, hours) => {
    const time = dated(source, ISO, DENVER);
    expect(isOld(time, at(ISO) + hours * HOUR)).toBe(false);
    expect(isOld(time, at(ISO) + hours * HOUR + 1)).toBe(true);
  });

  it("GivenAnAvalancheForecast_ThenItIsOldOnlyPastItsExpiry", () => {
    const time = dated("avalanche", ISO, DENVER, "2027-01-02T00:00:00Z");
    expect(time.expires?.text).toBe("Fri, Jan 1, 5:00 PM MST");
    expect(isOld(time, at("2027-01-02T00:00:00Z"))).toBe(false);
    expect(isOld(time, at("2027-01-02T00:00:01Z"))).toBe(true);
    // The center gave no expiry time: Medi has none to hold it to.
    expect(isOld(dated("avalanche", ISO, DENVER), at(ISO) + 1000 * HOUR)).toBe(false);
  });
});

describe("ageText", () => {
  it.each([
    [0, "just now"],
    [59_999, "just now"],
    [60_000, "1 minute ago"],
    [HOUR - 1, "59 minutes ago"],
    [HOUR, "1 hour ago"],
    [3.9 * HOUR, "3 hours ago"],
    [48 * HOUR - 1, "47 hours ago"],
    [48 * HOUR, "2 days ago"],
    [100 * HOUR, "4 days ago"],
    // The reader's clock is slow, then plainly wrong.
    [-5 * 60_000, "just now"],
    [-2 * HOUR, null],
  ])("GivenAnAgeOf %i ms_ThenItReads %s", (age, words) => {
    expect(ageText(ISO, at(ISO) + age)).toBe(words);
  });
});

describe("chancesTime", () => {
  const forecast = dated("weather", ISO, DENVER);
  it.each([
    ["within an hour", "2026-12-31T10:17:00Z", null],
    ["over an hour before", "2026-12-31T08:16:00Z", "Thu, Dec 31, 1:16 AM MST"],
    ["over an hour after", "2026-12-31T10:18:00Z", "Thu, Dec 31, 3:18 AM MST"],
    ["not known", null, null],
  ])("GivenChances %s_ThenTheirOwnTimeOnlyWhenItDiffers", (_name, iso, text) => {
    expect(chancesTime(iso, forecast, DENVER)?.text ?? null).toBe(text);
  });

  it("GivenNoForecastTime_ThenTheChancesHaveTheirOwn", () => {
    expect(chancesTime(ISO, null, DENVER)?.text).toBe("Thu, Dec 31, 2:17 AM MST");
  });
});

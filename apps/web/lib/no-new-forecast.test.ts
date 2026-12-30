import { describe, expect, it } from "vitest";
import { dayIn, noNewSince } from "./no-new-forecast";

describe("noNewSince", () => {
  it("GivenTheDayOfTheLastForecast_ThenNamesIt", () => {
    expect(noNewSince("2026-12-28")).toBe("No new avalanche forecast since Mon, Dec 28");
    expect(noNewSince("2026-12-28", "CAIC discussion")).toBe(
      "No new CAIC discussion since Mon, Dec 28",
    );
  });

  it("GivenNoDayOrOneThatIsNotADate_ThenYet", () => {
    expect(noNewSince("")).toBe("No new avalanche forecast yet");
    expect(noNewSince("Monday")).toBe("No new avalanche forecast yet");
    expect(noNewSince("2026-13-45")).toBe("No new avalanche forecast yet");
  });
});

describe("dayIn", () => {
  it("GivenAnEveningInDenver_ThenThatDayNotUtcs", () => {
    // 9 PM Monday in Denver is already Tuesday in UTC.
    expect(dayIn("2026-12-29T04:00:00Z", "America/Denver")).toBe("2026-12-28");
    expect(dayIn("2026-12-29T04:00:00Z", "UTC")).toBe("2026-12-29");
  });

  it("GivenABadTimeOrZone_ThenNothing", () => {
    expect(dayIn("soon", "America/Denver")).toBe("");
    expect(dayIn("2026-12-29T04:00:00Z", "Mars/Olympus")).toBe("");
  });
});

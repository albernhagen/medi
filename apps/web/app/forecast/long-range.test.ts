// The rules a storm that runs past day 7 is written by (MEDI-342; storm.ts).
import { describe, expect, it } from "vitest";
import { isPastSkill, spanRange } from "./long-range";

describe("day 7", () => {
  it("GivenToday_WhenCounted_ThenDaySevenIsSixDatesLaterAndDayEightIsPastIt", () => {
    expect(isPastSkill("2027-01-03", "2026-12-28")).toBe(false);
    expect(isPastSkill("2027-01-04", "2026-12-28")).toBe(true);
    expect(isPastSkill("2026-12-27", "2026-12-28")).toBe(false);
  });

  it("GivenNoDateForToday_WhenCounted_ThenNoDayIsPastDaySeven", () => {
    expect(isPastSkill("2027-01-10", "")).toBe(false);
    expect(isPastSkill("2027-01-10", "2026-99-99")).toBe(false);
  });
});

describe("ranges past day 7", () => {
  it("GivenTwoEndsThatRoundAlike_WhenWritten_ThenItIsStillALowToHighRange", () => {
    expect(spanRange(3, 9.4)).toBe("3–9″");
    expect(spanRange(4.6, 5.2)).toBe("4.6–5.2″");
    expect(spanRange(5, 5)).toBe("5.0–5.0″");
  });
});

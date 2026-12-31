import { describe, expect, it } from "vitest";
import { answerReload, loadedText, retryAfterMs, STALE_AFTER_MS, type ReloadAsk } from "./reload";

const MINUTE = 60_000;
const old: ReloadAsk = {
  why: "shown",
  ageMs: 16 * MINUTE,
  visible: true,
  online: true,
  formOpen: false,
  running: false,
  waiting: false,
};
const answer = (change: Partial<ReloadAsk> = {}) => answerReload({ ...old, ...change });

describe("answerReload (MEDI-647)", () => {
  it.each([
    [0, "keep"],
    [15 * MINUTE, "keep"],
    [15 * MINUTE + 1, "reload"],
    [12 * 60 * MINUTE, "reload"],
    // A phone's clock behind the server's, and a load time that can't be read.
    [-MINUTE, "keep"],
    [NaN, "keep"],
  ])("GivenDataThisOld_%s_WhenThePageIsShownAgain_Then_%s", (ageMs, expected) => {
    expect(answer({ ageMs })).toBe(expected);
  });

  it("GivenTheLimit_ThenItIsFifteenMinutes", () => {
    expect(STALE_AFTER_MS).toBe(15 * MINUTE);
  });

  it.each(["shown", "online", "retry", "pressed"] as const)(
    "GivenAFormIsOpen_When_%s_ThenNoReload",
    (why) => {
      expect(answer({ why, waiting: true, formOpen: true })).toBe("form");
    },
  );

  it.each(["shown", "online", "retry", "pressed"] as const)(
    "GivenAReloadIsRunningOrThePageIsHidden_When_%s_ThenNoSecondOne",
    (why) => {
      expect(answer({ why, waiting: true, running: true })).toBe("keep");
      expect(answer({ why, waiting: true, visible: false })).toBe("keep");
    },
  );

  it("GivenFreshData_WhenPressed_ThenReloads", () => {
    expect(answer({ why: "pressed", ageMs: 0 })).toBe("reload");
  });

  it("GivenTheBrowserIsOffline_ThenItWaits_AndTheConnectionReloadsOnlyWhatWaited", () => {
    expect(answer({ online: false })).toBe("wait");
    expect(answer({ online: false, ageMs: 0 })).toBe("keep");
    expect(answer({ why: "pressed", online: false })).toBe("wait");
    expect(answer({ why: "online", waiting: true, ageMs: 0 })).toBe("reload");
    expect(answer({ why: "online" })).toBe("keep");
  });

  it("GivenATryThatDidntReachMedi_ThenTheNextOneReloadsOnlyWhatStillWaits", () => {
    expect(answer({ why: "retry", waiting: true, ageMs: 0 })).toBe("reload");
    expect(answer({ why: "retry", waiting: true, online: false })).toBe("wait");
    expect(answer({ why: "retry" })).toBe("keep");
  });

  it("GivenFailedTries_ThenTheWaitsGrowAndEndAfterFive", () => {
    const waits = [1, 2, 3, 4, 5, 6, 7].map(retryAfterMs);
    expect(waits).toEqual([2_000, 5_000, 10_000, 20_000, 30_000, null, null]);
  });
});

describe("loadedText (MEDI-647)", () => {
  const timeZone = "America/Denver";
  const at = (now: string) => ({ now: new Date(now), timeZone });

  it("GivenTheSameDay_ThenTheTimeAlone", () => {
    expect(loadedText("2026-12-31T13:55:00Z", at("2026-12-31T14:00:00Z"))).toBe("6:55 AM");
  });

  it("GivenTheDayBeforeInTheViewersZone_ThenYesterday", () => {
    // 6:55 PM on the 30th in Denver is already the 31st in UTC.
    expect(loadedText("2026-12-31T01:55:00Z", at("2026-12-31T14:00:00Z"))).toBe(
      "yesterday 6:55 PM",
    );
    // The last minute of a month and year.
    expect(loadedText("2027-01-01T06:59:00Z", at("2027-01-01T07:00:00Z"))).toBe(
      "yesterday 11:59 PM",
    );
  });

  it("GivenAnEarlierDay_ThenTheDate", () => {
    expect(loadedText("2026-12-29T01:55:00Z", at("2026-12-31T14:00:00Z"))).toBe(
      "Mon, Dec 28, 6:55 PM",
    );
  });

  it("GivenNoClock_ThenUtcByName_AndNothingForAnUnreadableTime", () => {
    expect(loadedText("2026-12-30T16:05:00Z", null)).toBe("4:05 PM UTC");
    expect(loadedText("not a time", at("2026-12-31T14:00:00Z"))).toBe("");
  });
});

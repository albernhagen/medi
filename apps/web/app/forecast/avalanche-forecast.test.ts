import { describe, expect, it, vi } from "vitest";
import { toApiAvalancheForecast } from "../../lib/medi-api-client";
import {
  avalancheShown,
  dangerLabel,
  dangerRows,
  dangerText,
  forecastDay,
  likelihoodSteps,
  likelihoodWords,
  lookUpAvalanche,
  showsAvalanche,
  observationsLink,
  sizeSteps,
  sizeWords,
  todaysDanger,
  toProblems,
  zoneName,
  type ApiAvalancheForecast,
  type ApiDangerDay,
  type AvalancheResult,
} from "./avalanche-forecast";
import type { ForecastState } from "./forecast";
import { sampleAvalancheBody, sampleForecast } from "./sample";

const forecast = (change: Partial<ApiAvalancheForecast> = {}): ApiAvalancheForecast => ({
  ...toApiAvalancheForecast(sampleAvalancheBody())!,
  ...change,
});
const ok = (f: ApiAvalancheForecast = forecast()): AvalancheResult => ({ ok: true, forecast: f });
const day = (
  upper: number | null,
  middle: number | null,
  lower: number | null,
  name = "today",
): ApiDangerDay => ({
  day: name,
  upper: { level: upper },
  middle: { level: middle },
  lower: { level: lower },
});

describe("danger", () => {
  it("GivenTheSampleDay_WhenMapped_ThenListsTopBandFirstWithNumberAndWord", () => {
    const rows = dangerRows(forecast().danger[0]!);
    expect(rows.map((r) => `${r.label}, ${r.bandName}`)).toEqual([
      "4 High, Above treeline",
      "4 High, Near treeline",
      "3 Considerable, Below treeline",
    ]);
  });

  it("GivenNoRating_WhenMapped_ThenSaysNoRatingWithoutALevel", () => {
    const rows = dangerRows(day(null, 2, 1));
    expect(rows.map((r) => r.level)).toEqual([null, 2, 1]);
    expect(rows.map((r) => r.label)).toEqual(["No rating", "2 Moderate", "1 Low"]);
    expect(dangerLabel(5)).toBe("5 Extreme");
    expect(dangerLabel(0)).toBe("No rating");
  });

  it("GivenADay_WhenWritten_ThenGroupsBandsWithTheSameRating", () => {
    expect(dangerText(dangerRows(day(3, 3, 3)))).toBe(
      "3 Considerable above, near and below treeline",
    );
    expect(dangerText(dangerRows(day(4, 3, 3)))).toBe(
      "4 High above treeline, 3 Considerable near and below treeline",
    );
    expect(dangerText(dangerRows(day(null, 1, 1)))).toBe(
      "No rating above treeline, 1 Low near and below treeline",
    );
    expect(dangerText(dangerRows(day(null, null, null)))).toBe("No rating");
  });
});

describe("problems", () => {
  it("GivenTheSampleProblems_WhenMapped_ThenUsesTheCentersWords", () => {
    const [persistent, wind] = toProblems(forecast().problems);
    expect(persistent!.name).toBe("Persistent Slab");
    expect(persistent!.likelihood).toBe("Very likely");
    expect(persistent!.size).toBe("Size 1 to 2");
    expect(persistent!.locations.has("north upper")).toBe(true);
    expect(persistent!.locationText).toBe(
      "north, northeast, east, northwest above treeline; north, northeast, east, northwest near treeline; north, northeast, east, northwest below treeline",
    );
    expect(wind!.name).toBe("Wind Slab");
    expect(wind!.locationText).not.toContain("below treeline");
  });

  it("GivenTetonsSizesAndMissingValues_WhenWorded_ThenKeepsTheCentersNumbers", () => {
    expect(sizeWords({ min: 1, max: 1.5 })).toBe("Size 1 to 1.5");
    expect(sizeWords({ min: 2, max: 2 })).toBe("Size 2");
    expect(likelihoodWords("almostCertain")).toBe("Almost certain");
    const [p] = toProblems([
      { name: "Loose Wet", rank: 1, likelihood: null, size: null, locations: [], discussion: "" },
    ]);
    expect(p).toMatchObject({
      likelihood: null,
      size: null,
      likelihoodScale: null,
      sizeScale: null,
      locationText: "",
    });
  });

  it("GivenAPossibleSize1To2Problem_WhenMapped_ThenFillsTheSecondLikelihoodStepAndSizes1And2", () => {
    const [p] = toProblems([
      {
        name: "Wind Slab",
        rank: 1,
        likelihood: "possible",
        size: { min: 1, max: 2 },
        locations: [],
        discussion: "",
      },
    ]);
    expect(p!.likelihoodScale).toEqual({
      words: "Possible",
      steps: [false, true, false, false, false],
      label: "Likelihood: possible",
    });
    expect(p!.sizeScale).toEqual({
      words: "1 to 2",
      steps: [true, true, false, false, false],
      label: "Size: 1 to 2",
    });
  });

  it("GivenALikelihoodRangeInWords_WhenMapped_ThenFillsEveryStepInTheRange", () => {
    expect(likelihoodSteps("Very likely to likely")).toEqual([false, false, true, true, false]);
    expect(likelihoodSteps("Unlikely to possible")).toEqual([true, true, false, false, false]);
    expect(likelihoodSteps("veryLikely")).toEqual([false, false, false, true, false]);
    expect(likelihoodSteps("Almost certain")).toEqual([false, false, false, false, true]);
    expect(likelihoodSteps("Spotty")).toBeNull();
    const [p] = toProblems([
      {
        name: "Persistent Slab",
        rank: 1,
        likelihood: null,
        likelihoodText: "Very likely to likely",
        size: { min: 1, max: 3.5 },
        locations: [],
        discussion: "",
      },
    ]);
    expect(p!.likelihoodScale).toMatchObject({
      words: "Very likely to likely",
      label: "Likelihood: very likely to likely",
    });
    expect(p!.sizeScale).toEqual({
      words: "1 to 3.5",
      steps: [true, true, true, true, false],
      label: "Size: 1 to 3.5",
    });
  });

  it("GivenSizesOutsideTheScale_WhenMapped_ThenHasNoSizeSteps", () => {
    expect(sizeSteps({ min: 2, max: 2 })).toEqual([false, true, false, false, false]);
    expect(sizeSteps({ min: 0, max: 2 })).toBeNull();
    expect(sizeSteps({ min: 4, max: 6 })).toBeNull();
  });

  it("GivenProblemsOutOfOrder_WhenMapped_ThenThePrimaryComesFirst", () => {
    const [a, b] = forecast().problems;
    expect(toProblems([b!, a!]).map((p) => p.rank)).toEqual([1, 2]);
  });
});

describe("avalancheShown", () => {
  it("GivenACurrentForecast_WhenShown_ThenHasTwoDaysHeadedWithTheirDates", () => {
    // CAIC's sample: issued Thu Feb 19 4:30 PM MST, expires Fri Feb 20 4:30 PM MST.
    const shown = avalancheShown(ok());
    expect(shown.kind).toBe("forecast");
    if (shown.kind !== "forecast") return;
    expect(shown.days.map((d) => [d.heading, d.rows.map((r) => r.level)])).toEqual([
      ["Fri Feb 20", [4, 4, 3]],
      ["Sat Feb 21", [3, 3, 3]],
    ]);
    expect(shown.later).toEqual([]);
  });

  it("GivenTheClock_WhenShown_ThenTheDaysReadTodayAndTomorrowInThePointsZone", () => {
    const shown = avalancheShown(ok(), {
      now: new Date("2026-02-20T08:00:00Z"),
      zone: "America/Denver",
    });
    if (shown.kind !== "forecast") throw new Error(shown.kind);
    expect(shown.days.map((d) => d.heading)).toEqual(["Today, Fri Feb 20", "Tomorrow, Sat Feb 21"]);
    // The evening before, CAIC's forecast is already for tomorrow.
    const evening = avalancheShown(ok(), {
      now: new Date("2026-02-20T01:00:00Z"),
      zone: "America/Denver",
    });
    if (evening.kind !== "forecast") throw new Error(evening.kind);
    expect(evening.days[0]!.heading).toBe("Tomorrow, Fri Feb 20");
    expect(evening.days.map((d) => d.heading).join()).not.toContain("forecast day");
  });

  it("GivenAForecastIssuedInTheEvening_WhenShown_ThenEachDayIsHeadedWithItsOwnDate", () => {
    // Avalanche Canada issues at 4 PM for the days from tomorrow on.
    const day = (name: string, date: string, label: string, level: number) => {
      const band = { level, state: "rated" as const, display: null };
      return { day: name, date, label, upper: band, middle: band, lower: band };
    };
    const shown = avalancheShown(
      ok(
        forecast({
          danger: [
            day("tomorrow", "2026-12-26", "Saturday", 3),
            day("later", "2026-12-27", "Sunday", 4),
            day("later", "2026-12-28", "Monday", 2),
          ],
        }),
      ),
      { now: new Date("2026-12-26T00:30:00Z"), zone: "America/Vancouver" },
    );
    if (shown.kind !== "forecast") throw new Error(shown.kind);
    expect(shown.days.map((d) => d.heading)).toEqual(["Tomorrow, Sat Dec 26", "Sun Dec 27"]);
    expect(shown.days[0]!.rows[0]!.level).toBe(3);
    expect(shown.later.map((d) => d.heading)).toEqual(["Mon Dec 28"]);
  });

  it("GivenTodaysDangerFromTheForecastThatEnded_WhenShown_ThenItComesFirstWithItsNoteUntilMidnight", () => {
    // 6 PM in Denver, which is the next day in UTC. CAIC's sample, for Fri Feb 20, came out at 4:30 PM.
    const clock = { now: new Date("2026-02-20T01:00:00Z"), zone: "America/Denver" };
    const evening = ok(
      forecast({
        endedToday: {
          danger: { ...day(2, 2, 1), date: "2026-02-19" },
          endedAt: "2026-02-19T23:30:00Z",
          until: "2026-02-20T07:00:00Z",
        },
      }),
    );
    const shown = avalancheShown(evening, clock);
    if (shown.kind !== "forecast") throw new Error(shown.kind);
    expect(shown.days).toMatchObject([
      { heading: "Today, Thu Feb 19", ended: { at: "4:30 PM", until: "2026-02-20T07:00:00Z" } },
      { heading: "Tomorrow, Fri Feb 20" },
    ]);
    expect(shown.later.map((d) => d.heading)).toEqual(["Sat Feb 21"]);
    expect(shown.noToday).toBeNull();
    expect(todaysDanger(evening, clock)).toBe(2);
    // After midnight the new forecast rates today.
    const late = { ...clock, now: new Date("2026-02-20T07:00:00Z") };
    const next = avalancheShown(evening, late);
    if (next.kind !== "forecast") throw new Error(next.kind);
    expect(next.days.map((d) => d.heading)).toEqual(["Today, Fri Feb 20", "Tomorrow, Sat Feb 21"]);
    expect(todaysDanger(evening, late)).toBe(4);
  });

  it("GivenAnEveningForecastAndNoneSavedForToday_WhenShown_ThenItSaysSo", () => {
    const clock = { now: new Date("2026-02-20T01:00:00Z"), zone: "America/Denver" };
    const shown = avalancheShown(ok(), clock);
    if (shown.kind !== "forecast") throw new Error(shown.kind);
    expect(shown.noToday).toBe(
      "Medi has no saved rating for today. This forecast starts Fri Feb 20.",
    );
    expect(todaysDanger(ok(), clock)).toBeNull();
    // On its own day, and for Wyoming's morning forecast in the evening, there is nothing to say.
    const morning = forecast({
      issuedAt: "2026-02-19T13:51:00Z",
      expiresAt: "2026-02-20T07:00:00Z",
    });
    for (const [f, now] of [
      [forecast(), "2026-02-20T19:00:00Z"],
      [morning, "2026-02-20T01:15:00Z"],
    ] as const) {
      const on = avalancheShown(ok(f), { ...clock, now: new Date(now) });
      if (on.kind !== "forecast") throw new Error(on.kind);
      expect(on.noToday).toBeNull();
      expect(on.days[0]!.heading).toMatch(/^Today, /);
    }
  });

  it("GivenOneDayOnly_WhenShown_ThenThereIsOneDay", () => {
    const shown = avalancheShown(ok(forecast({ danger: [day(2, 2, 1)] })));
    if (shown.kind !== "forecast") throw new Error(shown.kind);
    expect(shown.days).toHaveLength(1);
    // A date that isn't a real day is ignored: the forecast's own date heads it.
    const bad = avalancheShown(ok(forecast({ danger: [{ ...day(2, 2, 1), date: "2026-02-30" }] })));
    if (bad.kind !== "forecast") throw new Error(bad.kind);
    expect(bad.days[0]!.heading).toBe("Fri Feb 20");
  });

  it("GivenAnExpiredForecast_WhenShown_ThenItIsOnlyExpiredWhateverElseItHas", () => {
    expect(avalancheShown(ok(forecast({ expired: true }))).kind).toBe("expired");
    expect(avalancheShown(ok(forecast({ expired: true, linkOnly: true }))).kind).toBe("expired");
    expect(avalancheShown(ok(forecast({ expired: true, kind: "summary" }))).kind).toBe("expired");
  });

  it("GivenLinkOnly_WhenShown_ThenGivesTheZonesSingleRating", () => {
    const shown = avalancheShown(
      ok(forecast({ linkOnly: true, overallDanger: { level: 2 }, danger: [], problems: [] })),
    );
    expect(shown).toMatchObject({ kind: "link_only", overall: { level: 2, label: "2 Moderate" } });
    const none = avalancheShown(ok(forecast({ linkOnly: true, overallDanger: null })));
    expect(none).toMatchObject({ kind: "link_only", overall: { level: null, label: "No rating" } });
  });

  it("GivenASummary_WhenShown_ThenHasNoDanger", () => {
    expect(avalancheShown(ok(forecast({ kind: "summary", danger: [] })))).toMatchObject({
      kind: "summary",
    });
  });

  it("GivenAForecastWithNoDays_WhenShown_ThenThereIsNoFirstDay", () => {
    expect(avalancheShown(ok(forecast({ danger: [] })))).toMatchObject({
      kind: "forecast",
      days: [],
      later: [],
    });
  });

  it("GivenEachFailure_WhenShown_ThenEachHasItsOwnKind", () => {
    const kinds = (["no_zone", "off_season", "no_forecast", "unavailable"] as const).map(
      (failure) => avalancheShown({ ok: false, failure }).kind,
    );
    expect(kinds).toEqual(["no_zone", "off_season", "no_forecast", "failed"]);
    expect(avalancheShown(null).kind).toBe("failed");
  });
});

// The email's test has the same cases (freshness_test.go in apps/api/internal/digest), so the two can't disagree.
describe("forecastDay", () => {
  const zone = "America/Denver";
  it.each([
    ["issued the evening before", "19T23:30", "20T23:30", "20T12:30", "today"],
    ["issued this morning", "20T13:55", "21T13:55", "20T23:00", "today"],
    ["for several days", "17T23:00", "22T23:00", "20T12:30", "today"],
    ["issued at 1 PM until dawn", "20T20:00", "21T14:00", "20T21:00", "today"],
    ["issued this evening", "20T23:30", "21T23:30", "21T00:00", "tomorrow"],
    ["yesterday morning's at dawn", "19T14:00", "20T14:00", "20T13:00", "yesterday"],
    ["yesterday at 1 PM until dawn", "19T20:00", "20T14:00", "20T13:00", "yesterday"],
    ["from the afternoon two days ago", "18T19:01", "20T14:00", "20T12:30", "yesterday"],
    ["for two days, from noon two days ago", "18T19:00", "20T14:00", "20T12:30", "earlier"],
    ["for several days, ending this morning", "17T23:00", "20T14:00", "20T12:30", "earlier"],
    ["for several days, ending just after noon", "17T23:00", "20T19:01", "20T12:30", "today"],
    ["with no noon, mostly today", "20T03:00", "20T15:00", "20T12:30", "today"],
    ["this morning's, over before noon", "20T12:00", "20T18:00", "20T12:30", "today"],
    ["past its expiry", "18T23:30", "19T23:30", "20T12:30", null],
    ["for a day further on", "20T23:30", "21T23:30", "19T12:00", null],
  ])("GivenAForecast %s_ThenItsDay", (_, issued, expires, now, want) => {
    const at = (time: string) => `2026-02-${time}:00Z`;
    const times = forecast({ issuedAt: at(issued), expiresAt: at(expires) });
    expect(forecastDay(times, { now: new Date(at(now)), zone })).toBe(want);
  });

  it("GivenAForecastOverBeforeTheAreasNoon_ThenItsDayGoesByTheAreasZone", () => {
    const times = forecast({ issuedAt: "2026-02-19T14:00:00Z", expiresAt: "2026-02-20T19:30:00Z" });
    const now = new Date("2026-02-20T12:30:00Z");
    expect(forecastDay(times, { now, zone })).toBe("today");
    expect(forecastDay(times, { now, zone: "America/Los_Angeles" })).toBe("yesterday");
  });

  // The clocks go forward at 2 AM on March 8, so 12 hours before 12:30 PM is still March 7.
  it("GivenAnExpiryJustAfterNoonOnTheDayTheClocksGoForward_ThenItIsForToday", () => {
    const times = forecast({ issuedAt: "2026-03-05T23:00:00Z", expiresAt: "2026-03-08T18:30:00Z" });
    expect(forecastDay(times, { now: new Date("2026-03-08T12:30:00Z"), zone })).toBe("today");
  });

  it("GivenNoClockOrNoIssueTime_ThenNone", () => {
    expect(forecastDay(forecast(), null)).toBeNull();
    const now = new Date("2026-02-20T12:30:00Z");
    expect(forecastDay(forecast({ issuedAt: null }), { now, zone })).toBeNull();
  });
});

describe("links and names", () => {
  it("GivenCaic_WhenLinkingObservations_ThenOpensItsFieldReports", () => {
    expect(observationsLink(forecast().center)).toEqual({
      url: "https://avalanche.state.co.us/observations/view-field-reports",
      reports: true,
    });
    expect(observationsLink({ id: "NWAC", name: "NWAC", url: "https://nwac.us/" })).toEqual({
      url: "https://nwac.us/",
      reports: false,
    });
    expect(observationsLink({ id: "X", name: "X", url: null })).toBeNull();
  });

  it("GivenCaicsZoneName_WhenNamed_ThenLeavesItOut", () => {
    expect(zoneName(forecast({ zone: { name: "CAIC zone", url: null } }))).toBeNull();
    expect(zoneName(forecast({ zone: { name: "Snoqualmie Pass", url: null } }))).toBe(
      "Snoqualmie Pass",
    );
  });
});

describe("lookUpAvalanche", () => {
  const input = { latitude: "39.11539", longitude: "-107.65840" };
  const us: ForecastState = { status: "ready", input, forecast: sampleForecast() };
  const f = sampleForecast();
  const canada: ForecastState = {
    status: "ready",
    input,
    forecast: { ...f, point: { ...f.point, countryCode: "CA" } },
  };

  it("GivenEachPoint_WhenDeciding_ThenShowsItForUsAndCanadianPointsOnly", () => {
    expect(showsAvalanche(us)).toBe(true);
    expect(showsAvalanche(canada)).toBe(true);
    expect(showsAvalanche({ status: "failed", input, failure: "daily_limit" })).toBe(true);
    expect(showsAvalanche({ status: "failed", input, failure: "unavailable" })).toBe(true);
    expect(showsAvalanche({ status: "failed", input, failure: "not_covered" })).toBe(false);
    expect(showsAvalanche({ status: "form", input, errors: {} })).toBe(false);
  });

  it("GivenAPoint_WhenLookedUp_ThenAsksForTheTypedPoint", async () => {
    const source = { getAvalancheForecast: vi.fn(() => Promise.resolve(ok())) };
    expect(await lookUpAvalanche(input, source)).toEqual(ok());
    expect(source.getAvalancheForecast).toHaveBeenCalledWith({
      latitude: 39.11539,
      longitude: -107.6584,
    });
  });

  it("GivenNoPointOrABadOne_WhenLookedUp_ThenDoesntAsk", async () => {
    const source = { getAvalancheForecast: vi.fn(() => Promise.resolve(ok())) };
    expect(await lookUpAvalanche({ latitude: "", longitude: "" }, source)).toBeNull();
    expect(await lookUpAvalanche({ latitude: "91", longitude: "-107" }, source)).toBeNull();
    expect(source.getAvalancheForecast).not.toHaveBeenCalled();
  });
});

describe("today's danger for the sub nav (MEDI-706)", () => {
  const zone = "America/Denver";
  const noon = { now: new Date("2026-02-20T19:00:00Z"), zone };

  it("GivenACurrentForecast_ThenTheHighestLevelOfToday", () => {
    expect(todaysDanger(ok(), noon)).toBe(4);
    expect(todaysDanger(ok(forecast({ danger: [day(null, 2, 3)] })), noon)).toBe(3);
  });

  it("GivenTheDayBefore_ThenNoneYet_AndTheDayAfterItsOwnDay", () => {
    expect(todaysDanger(ok(), { now: new Date("2026-02-20T01:00:00Z"), zone })).toBeNull();
    // The forecast's second day.
    expect(todaysDanger(ok(), { now: new Date("2026-02-21T19:00:00Z"), zone })).toBe(3);
  });

  it("GivenAForecastWithNoDate_ThenItsFirstDayCountsAsToday", () => {
    expect(todaysDanger(ok(forecast({ expiresAt: null })), noon)).toBe(4);
  });

  it("GivenNoCurrentRating_ThenNone", () => {
    expect(todaysDanger(ok(forecast({ expired: true })), noon)).toBeNull();
    expect(todaysDanger(ok(forecast({ danger: [day(null, null, null)] })), noon)).toBeNull();
    expect(todaysDanger(ok(forecast({ danger: [] })), noon)).toBeNull();
    expect(todaysDanger({ ok: false, failure: "no_zone" }, noon)).toBeNull();
    expect(todaysDanger(null, noon)).toBeNull();
  });

  it("GivenOnlyTheMapsRating_ThenThatOne", () => {
    const overallDanger = { level: 2 };
    expect(todaysDanger(ok(forecast({ linkOnly: true, overallDanger })), noon)).toBe(2);
  });
});

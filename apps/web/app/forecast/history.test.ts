import { describe, expect, it } from "vitest";
import { toApiHistoryDays } from "../../lib/medi-api-client";
import {
  historyRange,
  historyShown,
  historySpan,
  type HistoryRange,
  type HistoryStrips,
} from "./history";
import {
  ratedBand,
  SAMPLE_TODAY,
  sampleHistoryBody,
  type SampleCountry,
  type SampleHistoryDay,
} from "./history-sample";

// Against the made-up season (MEDI-686): docs/features/mock-season.md has its story.

/** What the section shows for a range that ends on `today`; `change` alters a day of the answer first. */
function shownFor(
  range: HistoryRange,
  {
    today = SAMPLE_TODAY,
    country = "us",
    change = (day: SampleHistoryDay): SampleHistoryDay => day,
  }: {
    today?: string;
    country?: SampleCountry;
    change?: (day: SampleHistoryDay) => SampleHistoryDay;
  } = {},
): HistoryStrips {
  const body = sampleHistoryBody(historySpan(range, today), country);
  const days = toApiHistoryDays({ ...body, days: body.days.map(change) })!;
  const shown = historyShown(range, { ok: true, days });
  if (shown.kind !== "shown") throw new Error(shown.kind);
  return shown;
}
const levels = (shown: HistoryStrips, row = 0) =>
  shown.danger[row]!.cells.map(({ level }) => level ?? "-").join("");

/** The same change to the forecast of one date. */
const on =
  (date: string, part: Record<string, unknown>) =>
  (day: SampleHistoryDay): SampleHistoryDay =>
    day.date === date ? { ...day, avalanche: { ...day.avalanche, ...part } } : day;

describe("historySpan", () => {
  it.each([
    ["7", "2027-01-02", "2026-12-27", "2027-01-02"],
    ["30", "2027-01-02", "2026-12-04", "2027-01-02"],
    ["season", "2027-01-02", "2026-10-01", "2027-01-02"],
    ["season", "2026-10-01", "2026-10-01", "2026-10-01"],
    // In summer, the winter that ended, up to the most days the API gives.
    ["season", "2027-09-30", "2026-10-01", "2027-06-07"],
  ] as const)("Given_%s_On_%s_ThenFrom_%s_To_%s", (range, today, from, to) => {
    expect(historySpan(range, today)).toEqual({ from, to });
  });
});

describe("historyRange", () => {
  it("GivenNoneOrAnUnknownOne_ThenSevenDays", () => {
    for (const value of [null, undefined, "", "90", 30]) expect(historyRange(value)).toBe("7");
    expect([historyRange("30"), historyRange("season")]).toEqual(["30", "season"]);
  });
});

describe("the danger strip", () => {
  it("GivenSevenDays_ThenEachBandsLevelForEachDay_OldestFirst", () => {
    const shown = shownFor("7");
    expect(shown.danger.map(({ band }) => band)).toEqual(["Alpine", "Treeline", "Below treeline"]);
    expect([0, 1, 2].map((row) => levels(shown, row))).toEqual(["3322223", "3322223", "2211112"]);
    expect(shown.danger[0]!.cells[0]!.name).toBe("Fri, Dec 25, Alpine: 3 Considerable");
    expect(shown.emptyWords).toBe("No forecast saved");
    expect(shown.notes).toEqual([]);
  });

  it("GivenDaysWithNoSavedForecast_ThenNoLevelAndTheyAreNamedSo", () => {
    const shown = shownFor("season");
    const { cells } = shown.danger[2]!;
    const missing = cells.filter(({ level }) => level === null);
    expect(missing.map(({ name }) => name)).toEqual([
      "Tue, Nov 24, Below treeline: no forecast saved",
      "Wed, Nov 25, Below treeline: no forecast saved",
      "Wed, Dec 2, Below treeline: no forecast saved",
    ]);
    expect(cells).toHaveLength(92);
  });

  it("GivenEarlySeasonInCanada_ThenNoLevelAndTheLegendSaysNoRatingToo", () => {
    const shown = shownFor("season", { country: "ca" });
    expect(levels(shown).slice(0, 44)).toBe(`${"-".repeat(43)}2`);
    expect(shown.danger[0]!.cells[0]!.name).toBe("Thu, Oct 1, Alpine: early season, no rating");
    expect(shown.emptyWords).toBe("No forecast saved, or no rating");
    // A forecast was saved on the first day, so nothing is said about a start.
    expect(shown.notes).toEqual([]);
  });

  it.each([
    ["no rating", { level: null, rating: "noRating", display: "" }, "no rating"],
    [
      "the center's No Rating",
      { level: null, rating: "noRating", display: "No Rating" },
      "no rating",
    ],
    [
      "the center's own word",
      { level: null, rating: "noRating", display: "Spring" },
      "spring, no rating",
    ],
    ["an unknown one", { level: null, rating: "unknown", display: "" }, "unknown rating"],
  ])("Given %s_ThenItIsNamedAndHasNoLevel", (_, upper, words) => {
    const danger = { upper, middle: ratedBand(2), lower: ratedBand(1) };
    const shown = shownFor("7", { change: on("2026-12-31", { danger }) });
    expect(shown.danger[0]!.cells.at(-1)).toMatchObject({
      level: null,
      name: `Thu, Dec 31, Alpine: ${words}`,
    });
    expect(levels(shown, 1)).toBe("3322222");
  });

  it("GivenAForecastThatDoesntRateItsDay_ThenNoRatingInEveryBand", () => {
    const shown = shownFor("7", { change: on("2026-12-31", { danger: null }) });
    expect([0, 1, 2].map((row) => shown.danger[row]!.cells.at(-1)!.words)).toEqual([
      "No rating",
      "No rating",
      "No rating",
    ]);
  });

  it("GivenTheCentersOwnWordsForALevel_ThenTheyAreKept", () => {
    const upper = { ...ratedBand(3), display: "3 - Considerable" };
    const danger = { upper, middle: ratedBand(2), lower: ratedBand(1) };
    const shown = shownFor("7", { change: on("2026-12-31", { danger }) });
    expect(shown.danger[0]!.cells.at(-1)!.name).toBe("Thu, Dec 31, Alpine: 3 - Considerable");
  });
});

describe("the problems strip", () => {
  it("GivenThirtyDays_ThenARowForEachProblemByItsFirstDay_WithABarOnEachDayListed", () => {
    const { problems } = shownFor("30");
    expect(problems.map(({ name, bars }) => [name, bars.length, bars[0]!.day])).toEqual([
      ["Storm Slab", 6, 6],
      ["Persistent Slab", 24, 6],
      ["Wind Slab", 8, 12],
      ["Loose Wet", 1, 18],
    ]);
    expect(problems[0]!.bars[0]).toEqual({
      day: 6,
      likelihood: 2,
      name: "Tue, Dec 8, Storm Slab: likely",
    });
    expect(problems[1]!.bars[0]!.likelihood).toBe(1);
  });

  const problem = (
    name: string,
    likelihood: string | null,
    likelihoodText: string | null = null,
  ) => ({
    ...{ type: "1", name, rank: 1, likelihood, likelihoodText, size: null, locations: [] },
  });
  const listing = (...problems: object[]) =>
    shownFor("7", {
      change: (day) => ({
        ...day,
        avalanche: { ...day.avalanche, problems: day.date === "2026-12-31" ? problems : [] },
      }),
    });

  it("GivenAProblemListedTwiceOnADay_ThenOneBarWithItsHighestLikelihood", () => {
    const shown = listing(problem("Wind Slab", "possible"), problem("Wind Slab", "veryLikely"));
    expect(shown.problems).toEqual([
      {
        name: "Wind Slab",
        bars: [{ day: 6, likelihood: 3, name: "Thu, Dec 31, Wind Slab: very likely" }],
      },
    ]);
    expect(shown.rows.at(-1)!.problems).toBe("Wind Slab (very likely)");
  });

  it("GivenARangeOfLikelihoodsOrNone_ThenTheHigherOneAndTheWords_AndTheLegendGrows", () => {
    const shown = listing(
      problem("Wind Slab", null, "Likely to almost certain"),
      problem("Cornice", null),
    );
    expect(shown.problems.map(({ bars }) => [bars[0]!.likelihood, bars[0]!.name])).toEqual([
      [4, "Thu, Dec 31, Wind Slab: likely to almost certain"],
      [null, "Thu, Dec 31, Cornice: likelihood not given"],
    ]);
    expect(shown.likelihoods.map(({ words }) => words)).toEqual([
      "Possible",
      "Likely",
      "Very likely",
      "Almost certain",
      "Likelihood not given",
    ]);
  });

  it("GivenNoneListed_ThenItSaysSoWithNoLegend", () => {
    const shown = listing();
    expect([shown.problems, shown.likelihoods]).toEqual([[], []]);
    expect(shown.notes).toEqual(["No problems were listed on these days."]);
  });

  it("GivenForecastsSavedWithoutTheirProblems_ThenItNeverSaysThereWereNone", () => {
    const all = shownFor("7", {
      change: (day) => ({ ...day, avalanche: { ...day.avalanche, problems: null } }),
    });
    expect(all.notes).toEqual(["Medi saved the danger but not the problems for 7 days here."]);
    expect(all.rows[0]!.problems).toBe("Not saved");
    const one = shownFor("7", { change: on("2026-12-31", { problems: null }) });
    expect(one.notes).toEqual(["Medi saved the danger but not the problems for 1 day here."]);
  });
});

describe("the axis", () => {
  const ticks = (range: HistoryRange, today: string) => {
    const body = sampleHistoryBody(historySpan(range, today), "us", today);
    const shown = historyShown(range, { ok: true, days: toApiHistoryDays(body)! });
    return shown.kind === "shown" ? shown.ticks : [];
  };

  it("GivenSevenDays_ThenEachDay_WithTheMonthWhereItStarts", () => {
    expect(ticks("7", "2027-01-02").map(({ weekday, text }) => `${weekday} ${text}`)).toEqual([
      ...["Sun Dec 27", "Mon 28", "Tue 29", "Wed 30", "Thu 31", "Fri Jan 1", "Sat 2"],
    ]);
  });

  it("GivenThirtyDays_ThenTheMondays_AndOneNearTodayIsLate", () => {
    expect(ticks("30", "2026-12-29").map(({ day, text, late }) => [day, text, late])).toEqual([
      [0, "Nov 30", false],
      [7, "Dec 7", false],
      [14, "Dec 14", false],
      [21, "Dec 21", false],
      [28, "Dec 28", true],
    ]);
  });

  it("GivenTheSeason_ThenTheStartOfEachMonth", () => {
    expect(ticks("season", "2027-01-01").map(({ day, text, late }) => [day, text, late])).toEqual([
      [0, "Oct", false],
      [31, "Nov", false],
      [61, "Dec", false],
      [92, "Jan", true],
    ]);
  });
});

describe("what is missing", () => {
  const none = (day: SampleHistoryDay): SampleHistoryDay => ({ ...day, avalanche: null });

  it("GivenTheFirstDaysHaveNone_ThenTheSeasonSaysWhenHistoryStarts_AndAShorterRangeDoesntClaimIt", () => {
    const change = (day: SampleHistoryDay) => (day.date < "2026-12-30" ? none(day) : day);
    expect(shownFor("season", { change }).notes).toEqual(["History starts on Wed, Dec 30."]);
    expect(shownFor("7", { change }).notes).toEqual([
      "The first forecast saved in these days is from Wed, Dec 30.",
    ]);
  });

  it("GivenNoSavedForecastAtAll_ThenEmpty", () => {
    const body = sampleHistoryBody(historySpan("7", SAMPLE_TODAY));
    const days = toApiHistoryDays({ ...body, days: body.days.map(none) })!;
    expect(historyShown("7", { ok: true, days })).toEqual({ kind: "empty", range: "7" });
  });

  it("GivenNoAnswer_ThenWhy", () => {
    const failed = (failure: "daily_limit" | "unavailable") =>
      historyShown("30", { ok: false, failure });
    expect(failed("unavailable")).toEqual({ kind: "failed", range: "30" });
    expect(failed("daily_limit")).toEqual({ kind: "daily_limit", range: "30" });
    expect(
      historyShown("30", { ok: false, failure: "rate_limited", retryAfterSeconds: 40 }),
    ).toEqual({ kind: "rate_limited", range: "30", retryAfterSeconds: 40 });
  });
});

describe("the table and the sources", () => {
  it("GivenARange_ThenARowForEachDayWithTheSameWords", () => {
    const { rows } = shownFor("season");
    expect(rows).toHaveLength(92);
    expect(rows.find(({ date }) => date === "Thu, Dec 10")).toEqual({
      date: "Thu, Dec 10",
      danger: ["4 High", "4 High", "3 Considerable"],
      problems: "Storm Slab (likely), Persistent Slab (possible)",
    });
    expect(rows.find(({ date }) => date === "Wed, Dec 2")).toEqual({
      date: "Wed, Dec 2",
      danger: ["No forecast saved"],
      problems: "No forecast saved",
    });
    expect(rows.find(({ date }) => date === "Mon, Dec 7")!.problems).toBe("None listed");
  });

  it("GivenTheZoneChangedCenter_ThenEachIsNamedOnce_NewestFirst", () => {
    const other = { center: { id: "x", name: "Other Center" }, url: "https://example.org/" };
    expect(shownFor("7", { change: on("2026-12-27", other) }).centers).toEqual([
      { name: "Colorado Avalanche Information Center", url: "https://avalanche.state.co.us/" },
      { name: "Other Center", url: "https://example.org/" },
    ]);
  });
});

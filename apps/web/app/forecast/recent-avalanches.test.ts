import { describe, expect, it, vi } from "vitest";
import { toApiActivity } from "../../lib/medi-api-client";
import {
  activityBody,
  avalancheBody,
  reportBody,
  sixAvalanches,
  sourceBody,
} from "./activity-sample";
import type { ApiAvalancheForecast } from "./avalanche-forecast";
import {
  AVALANCHES_LISTED_MAX,
  forecastProblems,
  lookUpActivity,
  mapHref,
  matchWords,
  patternWords,
  recentShown,
  textPreview,
  type ActivityResult,
  type Place,
} from "./recent-avalanches";

const answer = (body: object): ActivityResult => ({ ok: true, activity: toApiActivity(body)! });
const shown = (body: object, days: 7 | 30 = 7) => {
  const result = recentShown(answer(body), days, "America/Denver");
  if (result.kind !== "shown") throw new Error(result.kind);
  return result;
};

describe("textPreview (MEDI-764)", () => {
  it("GivenAShortText_ThenNothingIsHeldBack", () => {
    for (const text of ["", "One.", "One.\nTwo.\nThree.\n"]) expect(textPreview(text)).toBeNull();
  });

  it("GivenMoreThanThreeLines_ThenTheFirstThree", () => {
    expect(textPreview("One.\nTwo.\n\nFour.")).toBe("One.\nTwo. …");
    expect(textPreview("\n\n\nOne.")).toBeNull();
  });

  it("GivenALongLine_ThenItStopsAtAWordOrWithoutSpacesAtTheLimit", () => {
    expect(textPreview("word ".repeat(60))).toBe(`${"word ".repeat(31)}word …`);
    expect(textPreview("x".repeat(300))).toBe(`${"x".repeat(160)} …`);
    expect(textPreview(`${"x".repeat(159)}🏔 and more`)).toBe(`${"x".repeat(159)} …`);
  });
});

describe("the field report sentence (MEDI-764)", () => {
  const sentence = (signs: string[][]) => {
    const reports = signs.map((own, i) =>
      reportBody(i + 1, [], { instability: own.map((sign) => ({ sign, strength: "" })) }),
    );
    const shown = recentShown(answer(activityBody(reports)), 7, "UTC");
    return shown.kind === "shown" ? shown.fieldSentence : shown.kind;
  };

  it("GivenOneSignOnly_ThenTheOtherIsLeftOut", () => {
    expect(sentence([["cracking"]])).toBe(
      "1 field report within 31 miles in the last 7 days. 1 noted cracking.",
    );
    expect(sentence([["collapsing"], ["collapsing"], []])).toBe(
      "3 field reports within 31 miles in the last 7 days. 2 noted collapsing.",
    );
  });
});

describe("recentShown", () => {
  it("GivenSixAvalanches_ThenThePatternTheRoseAndTheListSayWhatWasReported", () => {
    const got = shown(activityBody(sixAvalanches()));
    expect(got.count).toBe(6);
    expect(got.pattern).toBe(
      "6 avalanches reported within 31 miles in the last 7 days. Largest size 2.5. " +
        "Most on north to east slopes near treeline. 2 triggered by people.",
    );
    expect(got.rose.toSorted()).toEqual([
      "east middle",
      "north middle",
      "northeast middle",
      "southwest upper",
    ]);
    expect(got.places).toEqual([
      "Above treeline: southwest 1.",
      "Near treeline: north 1, northeast 1, east 2.",
    ]);
    expect(got.listed[0]).toEqual({
      key: "caic-report-r1-0",
      day: "Thursday, Feb 19",
      away: "3.2 miles away",
      facts: "Size 2.5, triggered by a person, north aspect, near treeline",
      url: "https://avalanche.state.co.us/invented/1",
      original: true,
    });
    expect(got.listed.at(-1)!.facts).toBe("Below treeline");
    expect(got.credits.map((c) => c.name)).toEqual([
      "Avalanche Canada Mountain Information Network",
      "Colorado Avalanche Information Center",
    ]);
    expect(got.read.map((source) => source.late)).toEqual([false, false]);
  });

  it("GivenStrangersWords_ThenOnlyTheFieldReportsHaveThem", () => {
    const { fieldReports, ...rest } = shown(activityBody(sixAvalanches()));
    expect(JSON.stringify(rest)).not.toMatch(/<|Somewhere|Jane|alert/);
    expect(fieldReports[0]!.text).toBe("<script>alert(1)</script> met Jane Invented");
  });

  it("GivenOneAvalancheWithNothingKnown_ThenTheEmptyPartsAreLeftOut", () => {
    const nothing = { size: null, trigger: "unknown", aspects: [], elevations: [] };
    const got = shown(activityBody([reportBody(1, [avalancheBody(nothing)])]), 30);
    expect(got.pattern).toBe("1 avalanche reported within 31 miles in the last 30 days.");
    expect(got.rose).toEqual([]);
    expect(got.listed[0]!.facts).toBe("No size, trigger or slope reported");
  });

  it("GivenOneAvalanche_ThenItIsNotCalledThePatternOfMany", () => {
    const one = avalancheBody({ trigger: "person", aspects: ["W", "NW"] });
    expect(shown(activityBody([reportBody(1, [one])])).pattern).toBe(
      "1 avalanche reported within 31 miles in the last 7 days. Size 2. " +
        "On west and northwest slopes near treeline. 1 triggered by a person.",
    );
  });

  it("GivenAReportWithNoAddressOfItsOwn_ThenItsLinkIsNotCalledTheOriginal", () => {
    const min = { source: "avcan", url: "https://avalanche.ca/min" };
    const body = activityBody([reportBody(1, [avalancheBody()], min)]);
    expect(shown(body).listed[0]!.original).toBe(false);
  });

  it("GivenMoreAvalanchesThanWereSent_ThenThePatternSaysItIsOfTheNewest", () => {
    const body = activityBody([1, 2, 3].map((n) => reportBody(n, [avalancheBody()])));
    body.summary.avalanches = 250;
    const got = shown(body);
    expect(got.pattern).toContain("250 avalanches reported");
    expect(got.pattern).toContain("All of the newest 3 on north slopes near treeline.");
  });

  it("GivenReportsWithManyAvalanchesEach_ThenTheListIsCapped", () => {
    const many = Array.from({ length: 20 }, () => avalancheBody());
    const got = shown(activityBody(Array.from({ length: 19 }, (_, n) => reportBody(n, many))));
    expect(got.count).toBe(380);
    expect(got.listed).toHaveLength(AVALANCHES_LISTED_MAX);
  });

  it("GivenEachStatus_ThenTheLastReadIsGivenInThePointsZoneAndWhetherReportsMayBeMissing", () => {
    const sources = [
      sourceBody(),
      sourceBody({ status: "stale" }),
      sourceBody({ id: "b", name: "B", status: "failed", collectedAt: null }),
    ];
    const name = "Avalanche Canada Mountain Information Network";
    const readAt = {
      iso: "2026-02-20T17:50:00Z",
      text: "Fri, Feb 20, 10:50 AM MST",
      oldAt: Date.parse("2026-02-21T19:50:00Z"), // 26 hours later
      expires: null,
    };
    expect(shown(activityBody([], { sources })).read).toEqual([
      { name, readAt, late: false },
      { name, readAt, late: true },
      { name: "B", readAt: null, late: true },
    ]);
  });

  it("GivenNoAnswerOrNoSourceEverRead_ThenFailedAndNeverNoneReported", () => {
    const sources = [sourceBody({ status: "failed", collectedAt: null })];
    for (const result of [null, { ok: false } as const, answer(activityBody([], { sources }))]) {
      expect(recentShown(result, 7, "UTC")).toEqual({ kind: "failed" });
    }
    expect(
      recentShown({ ok: false, failure: "rate_limited", retryAfterSeconds: 40 }, 7, "UTC"),
    ).toEqual({ kind: "rate_limited", retryAfterSeconds: 40 });
  });
});

describe("an avalanche without a field report (MEDI-937)", () => {
  const noWords = { title: "", region: "", text: "" };
  // The API's entry for a CAIC avalanche whose field report isn't stored: the avalanche record itself.
  const bare = reportBody(1, [avalancheBody()], { ...noWords, id: "9000001" });
  const withBare = (...reports: ReturnType<typeof reportBody>[]) => {
    const got = shown(activityBody([bare, ...reports]));
    expect(got.listed.map((a) => a.key)).toContain("caic-9000001-0");
    expect(got.fieldCount).toBe(reports.length);
    return got.fieldReports.map((r) => r.id);
  };

  it("GivenNothingElse_ThenItIsInTheAvalancheListOnly", () => {
    expect(withBare()).toEqual([]);
  });

  it("GivenTheMadeUpData_ThenThreeFieldReports", () => {
    const skier = reportBody(2, [avalancheBody()], { id: "report-invented-report-skier" });
    const cracking = reportBody(3, [], { id: "report-invented-report-cracking" });
    const quiet = reportBody(4, [], { id: "report-9100001" });
    expect(withBare(skier, cracking, quiet)).toEqual([skier.id, cracking.id, quiet.id]);
  });

  it("GivenTheObserversCommentOnIt_ThenItIsStillNotAFieldReport", () => {
    const commented = reportBody(2, [avalancheBody()], { id: "9000002", text: "Ran far." });
    const got = shown(activityBody([commented]));
    expect(got.listed.map((a) => a.key)).toEqual(["caic-9000002-0"]);
    expect([got.fieldCount, got.fieldReports]).toEqual([0, []]);
  });

  it.each([
    ["ACaicFieldReportWithNoWords", { id: "report-1", ...noWords }],
    ["AnAvalancheCanadaReportWithNoWords", { source: "avcan", ...noWords }],
  ])("Given%s_ThenItIsAFieldReport", (_, change) => {
    const report = reportBody(2, [], change);
    expect(withBare(report)).toEqual([report.id]);
  });
});

describe("patternWords", () => {
  const at = (aspects: number[], ...bands: Place["bands"]): Place => ({ aspects, bands });

  it.each<[string, Place[], string | null]>([
    ["round north", [at([7]), at([0]), at([4])], "Most on northwest and north slopes"],
    ["two equal runs", [at([7]), at([0]), at([1])], "All on northwest to northeast slopes"],
    ["all in one place", [at([2], "upper"), at([2], "upper")], "All on east slopes above treeline"],
    ["a band alone", [at([0], "lower"), at([4], "lower"), at([])], "Most below treeline"],
    ["exactly half", [at([0]), at([0]), at([]), at([])], null],
    ["all over", [at([0]), at([2]), at([4]), at([6])], null],
    ["nothing", [], null],
    // Two of the three are on south alone. The first one's three aspects must not outvote them.
    ["one on many aspects", [at([0, 1, 2]), at([4]), at([4])], "Most on south slopes"],
    ["an avalanche in two bands", [at([0], "upper", "middle")], "On north slopes"],
  ])("Given_%s_ThenItNamesOnlyWhatHoldsMoreThanHalf", (_, places, words) => {
    expect(patternWords(places)).toBe(words);
  });
});

describe("the forecast's problems", () => {
  const today = { issuedAt: "2026-02-20T13:55:00Z", expiresAt: "2026-02-21T13:55:00Z" };
  const problem = (rank: number, name: string, locations: string[]) => ({
    name,
    rank,
    likelihood: null,
    size: null,
    locations,
    discussion: "",
  });
  const forecast = (change: object = {}) =>
    ({
      kind: "forecast",
      expired: false,
      linkOnly: false,
      danger: [],
      notices: [],
      bandNames: null,
      overallDanger: null,
      problems: [
        problem(2, "Persistent Slab", ["north middle", "east middle"]),
        problem(1, "Wind Slab", ["north middle"]),
        problem(3, "Loose Wet", []),
      ],
      ...today,
      ...change,
    }) as unknown as ApiAvalancheForecast;
  const clock = { now: new Date("2026-02-20T18:00:00Z"), zone: "America/Denver" };
  const read = (change?: object) =>
    forecastProblems({ ok: true, forecast: forecast(change) }, clock);

  it("GivenAForecastInForce_ThenItsProblemsWithPlacesPrimaryFirst", () => {
    expect(read()).toEqual({
      whose: "today's",
      problems: [
        { name: "Wind Slab", locations: ["north middle"] },
        { name: "Persistent Slab", locations: ["north middle", "east middle"] },
      ],
      until: today.expiresAt,
    });
    const tomorrow = { issuedAt: "2026-02-20T19:00:01Z", expiresAt: "2026-02-21T23:30:00Z" };
    expect(read(tomorrow)!.whose).toBe("tomorrow's");
    expect(read({ issuedAt: null })!.whose).toBe("the forecast's");
  });

  it("GivenAnExpiredOrMissingForecast_ThenNothingToMatch", () => {
    expect(read({ expired: true })).toBeNull();
    expect(read({ problems: [] })).toBeNull();
    expect(forecastProblems({ ok: false, failure: "no_zone" }, clock)).toBeNull();
    expect(forecastProblems(null, clock)).toBeNull();
  });

  it("GivenSeveralProblems_ThenOnlyTheBestMatchIsNamed", () => {
    const cells = [["north middle"], ["east middle"], ["east upper", "east middle"], []];
    expect(matchWords(cells, read()!, false)).toBe("3 of 4 match today's persistent slab problem.");
    // Equal matches: the forecast's primary problem.
    expect(matchWords([["north middle"]], read()!, false)).toBe(
      "1 of 1 matches today's wind slab problem.",
    );
    expect(matchWords([["north middle"], []], read()!, true)).toBe(
      "1 of the newest 2 matches today's wind slab problem.",
    );
  });

  it("GivenNoneOnTheProblemsSlopes_ThenNoSentence", () => {
    // The right aspect in another band, and the right band on another aspect.
    expect(matchWords([["north upper"], ["south middle"]], read()!, false)).toBeNull();
    expect(matchWords([], read()!, false)).toBeNull();
  });
});

describe("lookUpActivity", () => {
  const ask = async (latitude: string, longitude: string) => {
    const getAvalancheActivity = vi.fn(async (): Promise<ActivityResult> => ({ ok: false }));
    const result = await lookUpActivity({ latitude, longitude }, { getAvalancheActivity });
    return { result, calls: getAvalancheActivity.mock.calls };
  };

  it("GivenAPoint_ThenAsksForSevenDays", async () => {
    const { calls } = await ask("39.1", "-107.6");
    expect(calls).toEqual([[{ latitude: 39.1, longitude: -107.6 }, 7]]);
  });

  it("GivenNoPointOrABadOne_ThenDoesntAsk", async () => {
    expect(await ask("", "")).toEqual({ result: null, calls: [] });
    expect(await ask("91", "-107.6")).toEqual({ result: null, calls: [] });
  });
});

it("GivenAPoint_ThenTheMapLinkNamesIt", () => {
  expect(mapHref({ latitude: 39.1, longitude: -107.6 })).toBe(
    "/areas?latitude=39.1&longitude=-107.6",
  );
});

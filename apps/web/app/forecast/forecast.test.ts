import { describe, expect, it, vi } from "vitest";
import {
  dangerLabel,
  dayName,
  discussionSections,
  discussionShown,
  lookUpDiscussion,
  type DiscussionSection,
  isCurrent,
  isNoSnow,
  likelihoodWords,
  meanDirection,
  median,
  plainParagraphs,
  plainText,
  sizeWords,
  spread,
  summarize,
  toDangerRows,
  toHourly,
  toProblems,
  toSnowDays,
  tomorrowText,
  type AvalancheSample,
  firstHours,
  hoursOn,
  isStale,
  listWords,
  lookUpForecast,
  modelKey,
  shadingText,
  type ApiForecast,
  type ForecastResult,
  type SnowDay,
} from "./forecast";
import { SAMPLE, sampleForecast } from "./sample";

const forecast = sampleForecast();
const hourly = toHourly(forecast);
const model = (name: string) => hourly.models.find((m) => m.name === name)!;

/** A one-hour, one-model forecast in the API's shape, with only the given hourly values. */
function oneHour(values: Partial<Record<string, (number | null)[]>>): ApiForecast {
  const series = (name: string) => values[name] ?? [null];
  return {
    ...forecast,
    models: [{ id: "NcepNbmConus", name: "NBM", primary: true }],
    hourly: {
      times: ["2026-02-19T00:00:00-07:00"],
      models: [
        {
          model: "NcepNbmConus",
          temperature: series("temperature"),
          precipitation: series("precipitation"),
          rain: series("rain"),
          showers: series("showers"),
          snowfall: series("snowfall"),
          windSpeed: series("windSpeed"),
          windGust: series("windGust"),
          windDirection: series("windDirection"),
        },
      ],
    },
    daily: { dates: ["2026-02-19"], models: [] },
  };
}

describe("missing model data", () => {
  it("GivenTheGrandMesaSample_WhenParsed_ThenNamIsMissingFromHour78NotZero", () => {
    const nam = model("NAM");
    expect(nam.hours[77]!.temperature).toBe(46);
    for (const hour of nam.hours.slice(78)) {
      expect(hour).toEqual({
        temperature: null,
        snowfall: null,
        snowWater: null,
        rainWater: null,
        wind: null,
        gust: null,
        direction: null,
      });
    }
    expect(nam.snowTotal[77]).not.toBeNull();
    expect(nam.snowTotal[78]).toBeNull();
    expect(model("NBM").hours.at(-1)!.temperature).not.toBeNull();
  });

  it("GivenNamMissing_WhenTakingTheSpread_ThenItsZerosDoNotPullTheLowDown", () => {
    const at = 90;
    const present = hourly.models
      .filter((m) => m.name !== "NAM")
      .map((m) => m.hours[at]!.temperature!);
    expect(hourly.temperature[at]).toEqual(spread(present));
    expect(hourly.temperature[at]!.low).toBeGreaterThan(20);
  });

  it("GivenGraphCastAndAifsWithoutGusts_WhenParsed_ThenTheirGustsAreNullAndLeftOutOfTheMiddle", () => {
    expect(model("GraphCast").hours[10]!.gust).toBeNull();
    expect(model("AIFS").hours[10]!.gust).toBeNull();
    const withGusts = hourly.models
      .map((m) => m.hours[10]!.gust)
      .filter((g): g is number => g !== null);
    expect(withGusts).toHaveLength(5);
    expect(hourly.gust[10]).toBe(median(withGusts));
  });

  it("GivenAModelListedWithNoHourlyData_WhenParsed_ThenEveryValueIsMissing", () => {
    const parsed = toHourly({
      ...oneHour({}),
      hourly: { times: ["2026-02-19T00:00:00-07:00"], models: [] },
    });
    expect(parsed.models[0]!.hours[0]!.temperature).toBeNull();
    expect(parsed.temperature[0]).toBeNull();
    expect(parsed.direction[0]).toBeNull();
  });

  it("GivenPrecipitationWithRainAndShowers_WhenParsed_ThenSplitsSnowAndRainWater", () => {
    const nbm = toHourly(
      oneHour({ precipitation: [0.3], rain: [0.1], showers: [0.05], temperature: [31] }),
    ).models[0]!.hours[0]!;
    expect(nbm.rainWater).toBeCloseTo(0.15);
    expect(nbm.snowWater).toBeCloseTo(0.15);
  });

  it("GivenTheApiModelIds_WhenGrouped_ThenOnlyTheFourNamedModelsGetColours", () => {
    expect(hourly.models.map((m) => m.key)).toEqual([
      "nbm",
      "ecmwf",
      "gem",
      "gfs",
      "other",
      "other",
      "other",
    ]);
    expect(modelKey("SomeNewModel")).toBe("other");
  });
});

describe("spread and averages", () => {
  it("GivenOddAndEvenCounts_WhenTakingTheMedian_ThenReturnsTheMiddle", () => {
    expect(median([3, 1, 2])).toBe(2);
    expect(median([4, 1, 2, 3])).toBe(2.5);
  });

  it("GivenNulls_WhenTakingTheSpread_ThenIgnoresThem", () => {
    expect(spread([null, 2, 6, null, 4])).toEqual({ low: 2, middle: 4, high: 6 });
    expect(spread([null, null])).toBeNull();
  });

  it("GivenDirectionsAcrossNorth_WhenAveraged_ThenStaysNorth", () => {
    expect(meanDirection([350, 10])).toBeCloseTo(0);
    expect(meanDirection([180, null, 270])).toBeCloseTo(225);
    expect(meanDirection([])).toBeNull();
    expect(meanDirection([0, 180])).toBeNull();
  });
});

describe("snow by day", () => {
  const days = toSnowDays(forecast, hourly);

  it("GivenFiveDaysOfHours_WhenGrouped_ThenNamesEachLocalDay", () => {
    expect(days.map((d) => d.dayName)).toEqual([
      "Thursday",
      "Friday",
      "Saturday",
      "Sunday",
      "Monday",
    ]);
    expect(dayName("2026-02-20")).toBe("Friday");
  });

  it("GivenNamStopsPartWayThroughSunday_WhenTotalling_ThenNamSitsOutThatDay", () => {
    const nam = (d: SnowDay) => d.byModel.find((b) => b.model.name === "NAM")!.total;
    expect(nam(days[2]!)).not.toBeNull();
    expect(nam(days[3]!)).toBeNull();
    expect(nam(days[4]!)).toBeNull();
  });

  it("GivenFridaysTotals_WhenSpread_ThenLowMiddleAndHighComeFromTheModels", () => {
    const friday = days[1]!;
    const totals = friday.byModel.map((b) => b.total).filter((t): t is number => t !== null);
    expect(friday.snow).toEqual(spread(totals));
    expect(friday.highF).toBeGreaterThan(friday.lowF!);
  });

  it("GivenADayMarkedPartial_WhenTotalling_ThenTheModelHasNoTotalNotThePartialSum", () => {
    const partial: ApiForecast = {
      ...forecast,
      daily: {
        dates: forecast.daily.dates,
        models: forecast.daily.models.map((m) =>
          m.model === "NcepNbmConus"
            ? { ...m, partial: m.partial.map((_, i) => i === 1), snowfall: m.snowfall }
            : m,
        ),
      },
    };
    const friday = toSnowDays(partial, hourly)[1]!;
    const nbm = friday.byModel.find((b) => b.model.name === "NBM")!;
    expect(forecast.daily.models[0]!.snowfall[1]).toBeGreaterThan(0);
    expect(nbm.total).toBeNull();
    expect(friday.snow!.high).toBeLessThan(days[1]!.snow!.high);
  });

  it("GivenOnlyTheModelsThatCameBack_WhenTotalling_ThenTheTableHasNoOtherRows", () => {
    const fewer: ApiForecast = { ...forecast, models: forecast.models.slice(0, 2) };
    expect(toSnowDays(fewer, toHourly(fewer))[0]!.byModel.map((b) => b.model.name)).toEqual([
      "NBM",
      "ECMWF",
    ]);
  });

  it("GivenFiveOfSixteenDays_WhenCuttingTheHours_ThenStopsAtTheFirstHourPastThem", () => {
    const times = ["2026-02-19T22:00", "2026-02-19T23:00", "2026-02-20T00:00", "2026-02-20T01:00"];
    expect(hoursOn(times, ["2026-02-19"])).toBe(2);
    expect(hoursOn(times, ["2026-02-19", "2026-02-20"])).toBe(4);
    const cut = firstHours(hourly, 3);
    expect(cut.times).toHaveLength(3);
    expect(cut.models.every((m) => m.hours.length === 3 && m.snowTotal.length === 3)).toBe(true);
    expect(cut.direction).toHaveLength(3);
  });

  it("GivenADayRoundingToZero_WhenChecked_ThenItIsNoSnow", () => {
    expect(isNoSnow(null)).toBe(true);
    expect(isNoSnow({ low: 0, middle: 0.01, high: 0.04 })).toBe(true);
    expect(isNoSnow({ low: 0, middle: 0.1, high: 0.3 })).toBe(false);
  });
});

describe("summarize", () => {
  const day = (name: string, low: number, middle: number, high: number): SnowDay => ({
    date: "2026-02-20",
    dayName: name,
    snow: { low, middle, high },
    byModel: [],
    highF: 30,
    lowF: 10,
  });

  it("GivenAWideSpread_WhenSummarized_ThenSaysModelsDisagree", () => {
    expect(summarize([day("Thursday", 0, 0.2, 0.5), day("Friday", 0.7, 3.1, 7.9)])).toBe(
      "Friday brings the most snow, but models disagree on how much: 0.7 to 7.9 inches, with 3.1 in the middle.",
    );
  });

  it("GivenANarrowSpread_WhenSummarized_ThenSaysModelsRoughlyAgree", () => {
    expect(summarize([day("Friday", 3, 3.5, 3.8)])).toBe(
      "Friday brings the most snow, and models roughly agree: 3.0 to 3.8 inches, with 3.5 in the middle.",
    );
  });

  it("GivenNoSnow_WhenSummarized_ThenSaysSo", () => {
    expect(summarize([day("Friday", 0, 0, 0)])).toBe("No model shows snow in the next few days.");
  });
});

describe("model wording", () => {
  it("GivenTheModelsThatCameBack_WhenListed_ThenNamesOnlyThose", () => {
    expect(listWords(["NBM"])).toBe("NBM");
    expect(listWords(["NBM", "GFS", "NAM"])).toBe("NBM, GFS and NAM");
    expect(shadingText(["NBM", "GEM", "NAM"])).toBe(
      "Shading: lowest to highest of NBM, GEM and NAM. Dotted line: their middle.",
    );
    expect(shadingText(["GFS"])).toBe("Shading and dotted line: GFS only.");
    expect(shadingText([])).toBe("");
  });
});

describe("data age", () => {
  const now = new Date("2026-02-19T20:00:00Z");

  it("GivenDataFetchedOverAnHourAgo_WhenChecked_ThenItIsStale", () => {
    expect(isStale("2026-02-19T18:59:00Z", now)).toBe(true);
    expect(isStale("2026-02-19T19:30:00Z", now)).toBe(false);
    expect(isStale(null, now)).toBe(false);
    expect(isStale("not a time", now)).toBe(false);
  });
});

describe("lookUpForecast", () => {
  const ok: ForecastResult = { ok: true, forecast };
  const source = (result: ForecastResult) => {
    const calls: unknown[] = [];
    return {
      calls,
      getWeatherForecast: async (c: unknown) => {
        calls.push(c);
        return result;
      },
    };
  };

  it("GivenNoPoint_WhenLookedUp_ThenShowsTheFormWithoutErrorsOrACall", async () => {
    const s = source(ok);
    expect(await lookUpForecast({ latitude: "", longitude: " " }, s)).toEqual({
      status: "form",
      input: { latitude: "", longitude: " " },
      errors: {},
    });
    expect(s.calls).toEqual([]);
  });

  it("GivenABadLatitude_WhenLookedUp_ThenShowsTheFormWithItsError", async () => {
    const s = source(ok);
    const state = await lookUpForecast({ latitude: "91", longitude: "-107" }, s);
    expect(state.status).toBe("form");
    expect(state.status === "form" && state.errors.latitude).toContain("-90 to 90");
    expect(s.calls).toEqual([]);
  });

  it("GivenAPoint_WhenLookedUp_ThenAsksTheSourceAndPassesItsAnswerOn", async () => {
    const s = source(ok);
    const state = await lookUpForecast({ latitude: "39.11539", longitude: "-107.65840" }, s);
    expect(s.calls).toEqual([{ latitude: 39.11539, longitude: -107.6584 }]);
    expect(state.status).toBe("ready");
    const failed = await lookUpForecast(
      { latitude: "1", longitude: "2" },
      source({ ok: false, failure: "daily_limit" }),
    );
    expect(failed).toMatchObject({ status: "failed", failure: "daily_limit" });
  });
});

describe("avalanche", () => {
  const avalanche = SAMPLE.avalanche;

  it("GivenTodaysDanger_WhenMapped_ThenListsTopBandFirstWithNumberAndWord", () => {
    expect(toDangerRows(avalanche).map((r) => `${r.label}, ${r.bandName}`)).toEqual([
      "4 High, Above treeline",
      "4 High, Near treeline",
      "3 Considerable, Below treeline",
    ]);
  });

  it("GivenNoRating_WhenMapped_ThenSaysNoRatingWithoutALevel", () => {
    const sample: AvalancheSample = {
      ...avalanche,
      danger: [{ lower: -1, middle: 0, upper: 5, valid_day: "current" }],
    };
    const rows = toDangerRows(sample);
    expect(rows.map((r) => r.level)).toEqual([5, null, null]);
    expect(rows.map((r) => r.label)).toEqual(["5 Extreme", "No rating", "No rating"]);
    expect(toDangerRows({ ...avalanche, danger: [] })[0]!.label).toBe("No rating");
    expect(dangerLabel(2)).toBe("2 Moderate");
    expect(dangerLabel(1)).toBe("1 Low");
  });

  it("GivenPublishAndExpiry_WhenCheckingATime_ThenOnlyBetweenThemIsCurrent", () => {
    expect(isCurrent(avalanche, new Date(SAMPLE.asOf))).toBe(true);
    expect(isCurrent(avalanche, new Date("2026-02-20T23:30:00Z"))).toBe(false);
    expect(isCurrent(avalanche, new Date("2026-02-19T23:00:00Z"))).toBe(false);
  });

  it("GivenTheSampleProblems_WhenMapped_ThenUsesTheCentersWords", () => {
    const [persistent, wind] = toProblems(avalanche);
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

  it("GivenOddSizesAndLikelihoods_WhenWorded_ThenStaysReadable", () => {
    expect(likelihoodWords("possible")).toBe("Possible");
    expect(sizeWords(["2.5"])).toBe("Size 2.5");
    expect(sizeWords([])).toBe("Size not given");
  });

  it("GivenHtml_WhenMadePlain_ThenDropsTagsAndDecodesEntities", () => {
    expect(plainText("<p>Snow &amp; wind.&nbsp;<b>Stay</b> out.</p>")).toBe(
      "Snow & wind. Stay out.",
    );
  });
});

const texts = (section: DiscussionSection) => section.blocks.map((b) => b.text);
const kinds = (section: DiscussionSection) => section.blocks.map((b) => b.kind);
/** Everything the page shows of the sections' text, in order. */
const shownText = (sections: DiscussionSection[]) =>
  sections.flatMap((s) => [s.issued ?? "", ...texts(s)]).join("");
/** Only the letters, digits and signs, so a test checks words, not spacing or wrapping. */
const letters = (text: string) => text.replace(/^\s*- /gm, "").replace(/\s+/g, "");

describe("discussionSections", () => {
  const sections = discussionSections(SAMPLE.discussion.productText);
  const part = (title: string) => sections.find((s) => s.title === title)!;

  it("GivenTheAfd_WhenParsed_ThenReturnsEverySectionInOrderWithItsPeriodAndTime", () => {
    expect(sections.map((s) => [s.title, s.period])).toEqual([
      ["Key messages", null],
      ["Short term", "through Friday night"],
      ["Long term", "Saturday through Thursday"],
      ["Aviation", "00Z TAFS through 00Z Saturday"],
      ["Watches, warnings, advisories", null],
      ["Forecasters", null],
    ]);
    expect(part("Short term").issued).toBe("Issued at 125 PM MST Thu Feb 19 2026");
    expect(part("Key messages").issued).toBeNull();
  });

  it("GivenTheAfd_WhenParsed_ThenNoWordIsLostOrChanged", () => {
    const source = SAMPLE.discussion.productText;
    const body = source
      .slice(source.indexOf(".KEY MESSAGES"))
      .replace(/^\..*\.\.\.$/gm, "")
      .replace(/^(&&|\$\$)$/gm, "");
    expect(letters(shownText(sections))).toBe(letters(body));
  });

  it("GivenHardWrappedLines_WhenParsed_ThenJoinsThemIntoParagraphs", () => {
    expect(kinds(part("Key messages"))).toEqual(["paragraph", "paragraph"]);
    expect(kinds(part("Short term"))).toEqual(["paragraph", "paragraph"]);
    expect(texts(part("Short term"))[1]).toContain("and south-facing slopes of the San Juans");
    expect(texts(part("Long term"))[0]).toContain("with lows in the single digits");
  });

  it("GivenTheAdvisoryList_WhenParsed_ThenKeepsItsLineBreaksAndIndents", () => {
    const blocks = part("Watches, warnings, advisories").blocks;
    expect(blocks).toHaveLength(1);
    expect(blocks[0]!.kind).toBe("lines");
    const lines = blocks[0]!.text.split("\n");
    expect(lines).toHaveLength(10);
    expect(lines[0]).toBe("CO...Winter Weather Advisory from 2 AM to 11 PM MST Friday for");
    expect(lines[1]).toBe("     COZ003-009-012-013.");
    expect(lines[6]).toMatch(/^UT\.\.\.Winter Weather Advisory/);
  });

  it("GivenTheAfd_WhenParsed_ThenHasNoTable", () => {
    expect(sections.flatMap(kinds)).not.toContain("table");
  });

  it("GivenTextOnTheHeadingLine_WhenParsed_ThenKeepsIt", () => {
    expect(discussionSections(".UPDATE...Snow has started.\nMore soon.\n&&")).toEqual([
      {
        title: "Update",
        period: null,
        issued: null,
        blocks: [{ kind: "paragraph", text: "Snow has started. More soon." }],
      },
    ]);
  });
});

describe("other offices' discussions", () => {
  // Heading shapes seen in live discussions from twelve offices on 2026-12-25.
  const parse = (...lines: string[]) =>
    discussionSections(["000", "FXUS65 KBOU 251155", "AFDBOU", "", ...lines].join("\n"));

  it("GivenMixedCaseHeadings_WhenParsed_ThenEachStartsASection", () => {
    const sections = parse(
      ".DISCUSSION /Through Thursday/...",
      "Snow.",
      "&&",
      ".REV Watches/Warnings/Advisories...",
      "NV...None.",
    );
    expect(sections.map((s) => [s.title, s.period])).toEqual([
      ["Discussion", "Through Thursday"],
      ["Watches, Warnings, Advisories", null],
    ]);
  });

  it("GivenTheIssueTimeInTheHeading_WhenParsed_ThenShowsItAsTheIssueTime", () => {
    expect(parse(".KEY MESSAGES, Issued 917 PM MST Thu Dec 24 2026...", "Snow.")).toEqual([
      {
        title: "Key messages",
        period: null,
        issued: "Issued 917 PM MST Thu Dec 24 2026",
        blocks: [{ kind: "paragraph", text: "Snow." }],
      },
    ]);
  });

  it("GivenAHeadingWithNoTextOrARepeatedHeading_WhenParsed_ThenKeepsBoth", () => {
    const sections = parse(".PREV DISCUSSION [159 PM]...", "", ".UPDATE...One.", ".UPDATE...Two.");
    expect(sections.map((s) => [s.title, texts(s)])).toEqual([
      ["Prev discussion [159 PM]", []],
      ["Update", ["One."]],
      ["Update", ["Two."]],
    ]);
  });

  it("GivenTextAboveOrWithoutAnyHeading_WhenParsed_ThenKeepsItWithoutTheProductHeader", () => {
    const header = ["Area Forecast Discussion", "National Weather Service Boulder CO"];
    const sections = parse(...header, "455 AM MST Fri Dec 25 2026", "", "Snow at", "455 AM today.");
    expect(sections).toEqual([
      {
        title: "Discussion",
        period: null,
        issued: null,
        blocks: [{ kind: "paragraph", text: "Snow at 455 AM today." }],
      },
    ]);
    expect(parse("Corrected.", "", ".AVIATION...VFR.").map((s) => s.title)).toEqual([
      "Discussion",
      "Aviation",
    ]);
  });
});

// Real samples from live discussions on 2026-12-25 (MEDI-90). Lines end in a space as NWS sent them.
const HEAD = ["000", "FXUS66 KPDT 251130", "AFDPDT", ""];
const PENDLETON_TABLE = [
  ".Preliminary Point Temps/PoPs...",
  "PDT  47  32  50  35 /  10   0  60  30 ",
  "YKM  32  24  37  25 /  10   0 100  20 ",
  "HRI  47  31  49  34 /   0   0  50  20 ",
  "DLS  43  33  43  34 /  30  20  80  60 ",
  "",
  "&&",
  "",
  ".PDT WATCHES/WARNINGS/ADVISORIES...",
  "WA...High Wind Watch from 10 PM PST this evening through Saturday ",
  "     afternoon for WAZ029.",
  "     Winter Weather Advisory until 4 PM PST this afternoon for ",
  "     WAZ030-522.",
  "OR...High Wind Watch from 10 PM PST this evening through Saturday ",
  "     afternoon for ORZ049-507-508.",
  "",
  "&&",
  "",
  "$$",
  "",
  "DISCUSSION...82",
  "AVIATION...21/86",
];
const GREAT_FALLS = [
  ".PRELIMINARY POINT TEMPS/POPS...",
  "GTF  41  25  38  31 /   0   0   0   0 ",
  "WYS  25  10  27  19 /  70  40   0  90 ",
  "",
  "&&",
  "",
  ".TFX WATCHES/WARNINGS/ADVISORIES...",
  "Winter Weather Advisory from 5 PM this afternoon to 5 AM MST ",
  "Saturday for East Glacier Park Region-Northern High Plains.",
  "",
  "High Wind Watch from Saturday evening through Sunday afternoon ",
  "for Northern High Plains-Southern High Plains.",
];
const BOSTON = [
  ".CLIMATE...",
  "December 25th: Maximum High and Maximum Low Temperatures",
  "",
  "BOS: 65F (1889) | 49F (2015) ",
  "ORH: 61F (2020) | 47F (2015) ",
  "PVD: 64F (2015) | 50F (2015) ",
];
const PENDLETON_PARAGRAPH = [
  ".AVIATION...",
  "2000ft, blowing from the southeast at 45-55 kts. LLWS is also ",
  "possible for RDM/BDN, though confidence is currently not high enough ",
  "to include in the forecast.",
];

describe("tables and lists in live discussions", () => {
  const parse = (lines: string[]) => discussionSections([...HEAD, ...lines].join("\n"));
  /** The sample without its product header, headings, "&&" and "$$": what the page must show. */
  const words = (lines: string[]) =>
    letters(lines.filter((l) => !/^(\..*\.\.\.|&&|\$\$)\s*$/.test(l)).join("\n"));

  it.each([
    ["Pendleton's table and warnings", PENDLETON_TABLE],
    ["Great Falls' table and warnings", GREAT_FALLS],
    ["Boston's climate table", BOSTON],
    ["Pendleton's paragraph with numbers", PENDLETON_PARAGRAPH],
  ])("Given %s_WhenParsed_ThenNoWordIsLostOrChanged", (_name, lines) => {
    expect(letters(shownText(parse(lines)))).toBe(words(lines));
  });

  it("GivenPendletonsPointTemps_WhenParsed_ThenKeepsEachRowAndItsColumnSpacing", () => {
    const [temps] = parse(PENDLETON_TABLE);
    expect(temps!.title).toBe("Preliminary Point Temps, PoPs");
    expect(temps!.blocks).toEqual([
      {
        kind: "table",
        text: [
          "PDT  47  32  50  35 /  10   0  60  30",
          "YKM  32  24  37  25 /  10   0 100  20",
          "HRI  47  31  49  34 /   0   0  50  20",
          "DLS  43  33  43  34 /  30  20  80  60",
        ].join("\n"),
      },
    ]);
  });

  it("GivenPendletonsWarnings_WhenParsed_ThenKeepsTheStatePrefixesLineBreaksAndIndents", () => {
    const warnings = parse(PENDLETON_TABLE)[1]!;
    expect(warnings.title).toBe("Watches, warnings, advisories");
    expect(warnings.blocks).toEqual([
      {
        kind: "lines",
        text: PENDLETON_TABLE.slice(9, 15)
          .map((l) => l.trimEnd())
          .join("\n"),
      },
    ]);
    expect(warnings.blocks[0]!.text).toContain("\n     afternoon for WAZ029.\n");
  });

  it("GivenPendletonsForecasterLines_WhenParsed_ThenEachIsItsOwnLine", () => {
    expect(texts(parse(PENDLETON_TABLE).at(-1)!)).toEqual(["DISCUSSION...82", "AVIATION...21/86"]);
  });

  it("GivenGreatFallsWarningsWithNoIndent_WhenParsed_ThenTheyStayOrdinaryParagraphs", () => {
    const [temps, warnings] = parse(GREAT_FALLS);
    expect(kinds(temps!)).toEqual(["table"]);
    expect(warnings!.blocks).toEqual([
      {
        kind: "paragraph",
        text: "Winter Weather Advisory from 5 PM this afternoon to 5 AM MST Saturday for East Glacier Park Region-Northern High Plains.",
      },
      {
        kind: "paragraph",
        text: "High Wind Watch from Saturday evening through Sunday afternoon for Northern High Plains-Southern High Plains.",
      },
    ]);
  });

  it("GivenBostonsBarTable_WhenParsed_ThenTheTitleIsAParagraphAndTheRowsATable", () => {
    expect(parse(BOSTON)[0]!.blocks).toEqual([
      { kind: "paragraph", text: "December 25th: Maximum High and Maximum Low Temperatures" },
      {
        kind: "table",
        text: "BOS: 65F (1889) | 49F (2015)\nORH: 61F (2020) | 47F (2015)\nPVD: 64F (2015) | 50F (2015)",
      },
    ]);
  });

  it("GivenAParagraphWithNumbers_WhenParsed_ThenItStaysOneParagraph", () => {
    expect(kinds(parse(PENDLETON_PARAGRAPH)[0]!)).toEqual(["paragraph"]);
  });

  it("GivenTwoSpacesBetweenSentences_WhenParsed_ThenItIsNotATable", () => {
    const sections = parse([".UPDATE...", "Snow.  Wind.  Cold tonight.", "More snow.  Then sun."]);
    expect(sections[0]!.blocks).toEqual([
      { kind: "paragraph", text: "Snow. Wind. Cold tonight. More snow. Then sun." },
    ]);
  });

  it("GivenATitleLineDirectlyAboveTheRows_WhenParsed_ThenTheTitleStaysInTheTable", () => {
    const sections = parse([".TEMPS...", "Point temps", "PDT  47  32", "YKM  32  24"]);
    expect(sections[0]!.blocks).toEqual([
      { kind: "table", text: "Point temps\nPDT  47  32\nYKM  32  24" },
    ]);
  });
});

describe("lookUpDiscussion and discussionShown", () => {
  const discussion = {
    officeId: "GJT",
    productName: "Area Forecast Discussion",
    issuedAt: "2026-02-19T20:25:00Z",
    text: SAMPLE.discussion.productText,
    url: "https://forecast.weather.gov/product.php?site=GJT&issuedby=GJT&product=AFD",
  };
  const ok = { ok: true, discussion } as const;
  const down = { ok: false, failure: "unavailable" } as const;
  const notCovered = { ok: false, failure: "not_covered" } as const;
  const input = { latitude: "39.11539", longitude: "-107.65840" };
  const us = { status: "ready", input, forecast: sampleForecast() } as const;
  const canada = {
    ...us,
    forecast: { ...us.forecast, point: { ...us.forecast.point, countryCode: "ca" } },
  };
  const failed = { status: "failed", input, failure: "unavailable" } as const;

  it("GivenAPointThatDoesntParse_WhenLookedUp_ThenTheApiIsNotCalled", async () => {
    const source = { getForecastDiscussion: vi.fn(() => Promise.resolve(ok)) };
    expect(await lookUpDiscussion({ latitude: "", longitude: "" }, source)).toBeNull();
    expect(await lookUpDiscussion({ latitude: "abc", longitude: "1" }, source)).toBeNull();
    expect(source.getForecastDiscussion).not.toHaveBeenCalled();
    expect(await lookUpDiscussion(input, source)).toBe(ok);
    expect(source.getForecastDiscussion).toHaveBeenCalledWith({
      latitude: 39.11539,
      longitude: -107.6584,
    });
  });

  it("GivenAUsForecast_WhenTheDiscussionFails_ThenTheSectionSaysSo", () => {
    expect(discussionShown(us, ok)).toBe("text");
    expect(discussionShown(us, down)).toBe("failure");
  });

  it("GivenAPointOutsideTheUs_WhenNwsDoesntCoverIt_ThenThereIsNoSection", () => {
    expect(discussionShown(canada, notCovered)).toBe("none");
    expect(discussionShown(canada, down)).toBe("none");
    expect(discussionShown(us, notCovered)).toBe("none");
    expect(discussionShown({ status: "form", input, errors: {} }, null)).toBe("none");
  });

  it("GivenNoForecast_WhenTheDiscussionCameBack_ThenItStillShows", () => {
    expect(discussionShown(failed, ok)).toBe("text");
    expect(discussionShown(failed, down)).toBe("none");
  });
});

describe("the center's full text", () => {
  it("GivenHtmlWithEntities_WhenParsed_ThenReturnsPlainParagraphs", () => {
    expect(
      plainParagraphs("<p>Above 9000&rsquo;.&nbsp;Don&#39;t go.</p><p>Second<br/>third</p><p></p>"),
    ).toEqual(["Above 9000’. Don't go.", "Second", "third"]);
    expect(plainParagraphs(null)).toEqual([]);
  });

  it("GivenProblemNotes_WhenParsed_ThenTheProblemCarriesThem", () => {
    const [first] = SAMPLE.avalanche.forecast_avalanche_problems;
    const problems = toProblems({
      ...SAMPLE.avalanche,
      forecast_avalanche_problems: [{ ...first!, discussion: "<p>Weak snow.</p>" }],
    });
    expect(problems[0]!.notes).toEqual(["Weak snow."]);
    expect(toProblems(SAMPLE.avalanche)[0]!.notes).toEqual([]);
  });

  it("GivenTomorrowsDanger_WhenWritten_ThenGroupsBandsWithTheSameRating", () => {
    const day = (upper: number | null, middle: number | null, lower: number | null) =>
      tomorrowText({
        ...SAMPLE.avalanche,
        danger: [{ upper, middle, lower, valid_day: "tomorrow" }],
      });
    expect(tomorrowText(SAMPLE.avalanche)).toBe("3 Considerable above, near and below treeline");
    expect(day(4, 3, 3)).toBe("4 High above treeline, 3 Considerable near and below treeline");
    expect(day(null, 1, 1)).toBe("No rating above treeline, 1 Low near and below treeline");
    expect(day(-1, null, 0)).toBeNull();
    expect(tomorrowText({ ...SAMPLE.avalanche, danger: [] })).toBeNull();
  });
});

import { describe, expect, it, vi } from "vitest";
import { toApiSnowSeason } from "../../lib/medi-api-client";
import type { ForecastState } from "./forecast";
import { sampleForecast } from "./sample";
import { BC_PARTS, samplePastSeason, sampleSeasonBody, sampleSeasonDays } from "./season-sample";
import {
  lookUpSnowSeason,
  normalText,
  pastSeasonPath,
  readingOn,
  seasonChart,
  seasonSnowpackView,
  seasonStationName,
  snowpackLine,
  spokenReading,
} from "./season-snowpack";

const season = (change: Record<string, unknown> = {}) => toApiSnowSeason(sampleSeasonBody(change))!;
const summary = (change: Record<string, unknown>) => ({
  summary: { ...sampleSeasonBody().summary, ...change },
});
const early = summary({
  waterInches: 0.4,
  normalInches: 0.6,
  percentOfNormal: null,
  percentReason: "too_early",
});

function ready(countryCode: string): ForecastState {
  const forecast = sampleForecast();
  return {
    status: "ready",
    input: { latitude: "39.1", longitude: "-107.6" },
    forecast: { ...forecast, point: { ...forecast.point, countryCode } },
  } as ForecastState;
}

describe("lookUpSnowSeason", () => {
  it.each(["us", "CA"])("GivenAPointIn %s_ThenAsks", async (country) => {
    const getSnowSeason = vi.fn(async () => ({ ok: true, season: season() }) as const);
    expect((await lookUpSnowSeason(ready(country), { getSnowSeason }))?.ok).toBe(true);
    expect(getSnowSeason).toHaveBeenCalledWith({ latitude: 39.1, longitude: -107.6 });
  });

  it("GivenAnUnknownCountry_ThenNoCall", async () => {
    const getSnowSeason = vi.fn();
    expect(await lookUpSnowSeason(ready(""), { getSnowSeason })).toBeNull();
    expect(getSnowSeason).not.toHaveBeenCalled();
  });
});

describe("the words", () => {
  it("GivenAPercent_ThenTheLineNamesTheStationAndItsDistance", () => {
    expect(snowpackLine(season())).toEqual({
      link: "Snowpack is 124% of normal",
      rest: " at Red Mountain Pass, 0.5 miles away.",
    });
  });

  it("GivenTooEarly_ThenNoLineAndTheSectionSaysSo", () => {
    expect(snowpackLine(season(early))).toBeNull();
    const view = seasonSnowpackView(season(early), 11_122);
    expect(view.lead).toBe("Too early to compare");
    expect(view.water).toContain("0.4″ of water in the snow on Tue, Dec 29.");
  });

  it("GivenASnotelStation_ThenTheSectionsWords", () => {
    expect(seasonSnowpackView(season(), 11_122)).toMatchObject({
      lead: "124% of normal",
      water: "11.8″ of water in the snow on Tue, Dec 29. Normal for the date is 9.5″.",
      peak: "47% of the usual peak, 25.0″ around April 25.",
      station: "Red Mountain Pass SNOTEL",
      where: "0.5 miles away at 11,060 ft, 62 ft below this point",
      normal: "Normal is the 1991 to 2020 median.",
    });
  });

  it("GivenACanadianStation_ThenItsNetworkAndTheYearsItsNormalCovers", () => {
    const bc = season(BC_PARTS);
    expect(seasonStationName(bc.station)).toBe("Mount Revelstoke, a BC snow station");
    expect(normalText(bc.normal)).toBe("Normal is the median of 32 years on record.");
    expect(seasonStationName({ ...bc.station, name: "Skoki", network: "AB snow station" })).toBe(
      "Skoki, an Alberta snow station",
    );
  });

  it("GivenNoUsualPeak_ThenNoPeakSentence", () => {
    const none = season(summary({ usualPeak: null, percentOfPeak: null }));
    expect(seasonSnowpackView(none, 0).peak).toBeNull();
  });
});

describe("seasonChart", () => {
  it("GivenASeason_ThenRunsOctoberToSeptemberFromZeroAndEndsAtTheLatestReading", () => {
    const chart = seasonChart(season());
    expect(chart.water).toHaveLength(365);
    expect(chart.start).toBe("2026-10-01");
    expect(chart.latest).toBe(89);
    expect(chart.months.map((m) => m.text).join(" ")).toBe(
      "Oct Nov Dec Jan Feb Mar Apr May Jun Jul Aug Sep",
    );
    expect(chart.grid[0]).toEqual({ y: 300, label: "0" });
    expect(chart.grid.at(-1)).toEqual({ y: 0, label: "60″" });
    expect(chart.paths.water).toMatch(/L89,[\d.]+$/);
    expect(chart.paths.range).toMatch(/Z$/);
    expect(chart.paths.middle).toMatch(/Z$/);
  });

  it("GivenADayWithNoReading_ThenTheLineLiftsAndItReadsNoReading_NeverZero", () => {
    const chart = seasonChart(season());
    // One break, at December 10: two strokes.
    expect(chart.paths.water.match(/M/g)).toHaveLength(2);
    expect(chart.paths.water).not.toMatch(/[ML]70,/);
    expect(readingOn(chart, 70, null)).toMatchObject({
      date: "Thu, Dec 10",
      water: "No reading",
      percent: null,
    });
    expect(readingOn(chart, 90, null).water).toBe("Not yet");
  });

  it("GivenOnlyTheNewestDay_AsInAlberta_ThenThatDayStillDraws", () => {
    const days = sampleSeasonDays().map((d, i) => (i === 89 ? d : { ...d, waterInches: null }));
    expect(seasonChart(season({ days })).paths.water).toMatch(/^M88\.5,[\d.]+L89\.5,[\d.]+$/);
  });

  it("GivenASummaryNewerThanTheHistory_ThenTheChartEndsOnTheSummarysDay", () => {
    const chart = seasonChart(season({ days: sampleSeasonDays(2027, 88) }));
    expect(chart.latest).toBe(89);
    expect(readingOn(chart, 89, null).water).toBe("11.8″");
  });

  it("GivenTheLeadsDay_ThenTheReadingUsesTheApisPercent", () => {
    // 125 is not what 11.8 over 9.5 rounds to: the API works it out before it rounds the inches.
    const chart = seasonChart(season(summary({ percentOfNormal: 125 })));
    expect(readingOn(chart, 89, null).percent).toBe("125%");
  });

  it("GivenANormalUnderOneInch_ThenNoPercent", () => {
    const chart = seasonChart(season());
    expect(chart.normal[8]).toBeLessThan(1);
    expect(readingOn(chart, 8, null)).toMatchObject({ date: "Fri, Oct 9", percent: null });
    expect(readingOn(chart, 60, null).percent).toMatch(/^12\d%$/);
  });

  it("GivenNoReadingsThisSeason_ThenNoLatestDay", () => {
    const days = sampleSeasonDays().map((d) => ({ ...d, waterInches: null }));
    const chart = seasonChart(season({ days, ...summary({ date: "2026-09-30" }) }));
    expect(chart.latest).toBeNull();
    expect(chart.paths.water).toBe("");
    expect(readingOn(chart, 0, null).water).toBe("Not yet");
  });
});

describe("a compared season", () => {
  it("GivenThePastSeasons_ThenTheHighestAndLowestAreLabelled", () => {
    const { past } = seasonChart(season());
    expect(past.map((p) => p.name)).toEqual([
      "2025-26",
      "2024-25",
      "2023-24",
      "2022-23",
      "2021-22",
      "2020-21",
      "2019-20",
      "2018-19",
      "2017-18",
      "2016-17",
      "1983-84, highest peak on record",
      "1980-81, lowest peak on record",
    ]);
  });

  it("GivenAChosenSeason_ThenItsReadingIsWrittenAndSpoken", () => {
    const chart = seasonChart(season());
    const past = chart.past[0]!;
    const reading = readingOn(chart, 89, past);
    expect(reading.past).toBe("7.0″");
    expect(spokenReading(reading, past)).toBe(
      "Tue, Dec 29: This season 11.8 inches, normal 9.5 inches, 124% of normal, 2025-26 7.0 inches",
    );
  });

  // Each value is its own date, so a season one day out of step shows.
  const numbered = (year: number) =>
    samplePastSeason(year, 20, {
      waterInches: samplePastSeason(year, 20).waterInches.map((_, i) => i),
    });

  it("GivenAPastLeapSeason_ThenItsFebruary29IsLeftOutAndMarchLinesUp", () => {
    const chart = seasonChart(season({ pastSeasons: [numbered(2024)] }));
    const { water } = chart.past[0]!;
    expect(water).toHaveLength(365);
    expect(readingOn(chart, 151, null).date).toBe("Mon, Mar 1");
    expect(water.slice(150, 152)).toEqual([150, 152]);
  });

  it("GivenThisSeasonIsTheLeapOne_ThenThePastLineCrossesFebruary29WithNoGap", () => {
    const leap = season({
      season: 2028,
      seasonLabel: "2027-28",
      days: sampleSeasonDays(2028),
      pastSeasons: [numbered(2027)],
    });
    const chart = seasonChart(leap);
    const past = chart.past[0]!;
    expect(past.water.slice(150, 153)).toEqual([150, null, 151]);
    expect(pastSeasonPath(chart, past).match(/M/g)).toHaveLength(1);
  });

  it("GivenTwoLeapSeasonsAndNoReadingOnThePastFebruary29_ThenItsLineLeavesAGap", () => {
    const missing = numbered(2024);
    const waterInches = missing.waterInches.map((v, i) => (i === 151 ? null : v));
    const leap = season({
      season: 2028,
      seasonLabel: "2027-28",
      days: sampleSeasonDays(2028),
      pastSeasons: [{ ...missing, waterInches }],
    });
    const chart = seasonChart(leap);
    const past = chart.past[0]!;
    expect(past.water.slice(150, 153)).toEqual([150, null, 152]);
    expect(pastSeasonPath(chart, past).match(/M/g)).toHaveLength(2);
  });
});

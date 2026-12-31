import { describe, expect, it } from "vitest";
import { toHourly, toSnowDays, type SnowDay } from "./forecast";
import { sampleForecast, withRunEnding } from "./sample";
import {
  dayCells,
  dayDate,
  dayRangeText,
  hourAfterReload,
  hourAt,
  hourLabel,
  hourLabelParts,
  hourWords,
  isSideways,
  midnightHours,
  nowHour,
  readingsAt,
  sliderBox,
  snowTable,
  snowTicks,
  snowTop,
  startHour,
  thumbCentre,
  xAt,
  CARD_WIDTH,
  cardBox,
  FREEZING_LABEL_WIDTH,
  SCALE_LABEL_WIDTH,
  labelSide,
  labelSpan,
  coveredSpans,
  FREEZING_LEFT_X,
  LABEL_INSET,
  SOLID_NOTES,
  solidLabelRight,
  dotOrder,
  depthDomain,
} from "./stake";

const forecast = sampleForecast();
const hourly = toHourly(forecast);
const days = toSnowDays(forecast, hourly);
const start = startHour(hourly.times, days);

const day = (snow: SnowDay["snow"]): SnowDay => ({
  date: "2026-02-21",
  dayName: "Saturday",
  snow,
  byModel: [],
  highF: null,
  lowF: null,
});

describe("stake start", () => {
  it("GivenTheSample_WhenPickingTheStartHour_ThenItIsFriday11Pm", () => {
    expect(hourly.times[start]).toBe("2026-02-20T23:00:00-07:00");
    expect(hourLabel(hourly.times[start]!)).toBe("Fri Feb 20, 11 PM");
  });

  it("GivenNoDayWithSnow_WhenPickingTheStartHour_ThenItIsTheFirstHour", () => {
    expect(startHour(hourly.times, [day({ low: 0, middle: 0, high: 0 })])).toBe(0);
    expect(startHour(hourly.times, [])).toBe(0);
  });

  it("GivenMidnightAndNoon_WhenLabelled_ThenReads12AmAnd12Pm", () => {
    expect(hourLabel("2026-02-19T00:00")).toBe("Thu Feb 19, 12 AM");
    expect(hourLabel("2026-02-19T12:00")).toBe("Thu Feb 19, 12 PM");
    expect(hourLabel("2026-02-19T09:00")).toBe("Thu Feb 19, 9 AM");
  });

  it("GivenAnHour_WhenLabelled_ThenReadsWeekdayDateAndHour", () => {
    expect(hourLabel("2026-12-30T23:00:00-07:00")).toBe("Wed Dec 30, 11 PM");
    expect(hourLabel("2027-01-01T01:00:00-07:00")).toBe("Fri Jan 1, 1 AM");
    expect(hourWords("2026-12-30T23:00:00-07:00")).toBe("Wednesday, December 30, 11 PM");
  });

  it("GivenAnHour_WhenSplitForThePinnedRow_ThenTheWeekdayCanDropAndTheDateAndHourStay", () => {
    expect(hourLabelParts("2026-09-30T12:00:00-08:00")).toEqual({
      weekday: "Wed",
      dateTime: "Sep 30, 12 PM",
    });
    const { weekday, dateTime } = hourLabelParts("2026-12-30T23:00:00-07:00");
    expect(`${weekday} ${dateTime}`).toBe(hourLabel("2026-12-30T23:00:00-07:00"));
  });
});

describe("hourAfterReload (MEDI-647)", () => {
  const times = ["2026-12-31T00:00", "2026-12-31T01:00", "2026-12-31T02:00"];

  it("GivenTheHourIsStillThere_ThenItsNewPlace_AndElseTheStart", () => {
    expect(hourAfterReload("2026-12-31T01:00", times, 2)).toBe(1);
    expect(hourAfterReload("2026-12-30T01:00", times, 2)).toBe(2);
    expect(hourAfterReload(undefined, times, 2)).toBe(2);
  });
});

describe("the time axis", () => {
  const times = [
    "2026-12-29T22:00:00-07:00",
    "2026-12-29T23:00:00-07:00",
    "2026-12-30T00:00:00-07:00",
    "2026-12-30T01:00:00-07:00",
    "2026-12-30T02:00:00-07:00",
    "2026-12-31T00:00:00-07:00",
  ];

  it("GivenADate_WhenNamed_ThenReadsShortWeekdayMonthAndDay", () => {
    expect(dayDate("2026-12-30")).toBe("Wed Dec 30");
    expect(dayDate("2026-02-01")).toBe("Sun Feb 1");
  });

  it("GivenHoursOverThreeDates_WhenSplitIntoDays_ThenEachCellStartsAtItsFirstHour", () => {
    expect(dayCells(times)).toEqual([
      { date: "2026-12-29", first: 0, count: 2 },
      { date: "2026-12-30", first: 2, count: 3 },
      { date: "2026-12-31", first: 5, count: 1 },
    ]);
    expect(dayCells([])).toEqual([]);
  });

  it("GivenTheSample_WhenSplitIntoDays_ThenEachCellStartsWhereAMidnightLineIs", () => {
    const cells = dayCells(hourly.times);
    expect(cells).toHaveLength(5);
    expect(cells.slice(1).map((c) => c.first)).toEqual(midnightHours(hourly.times));
    expect(cells.every((c) => c.count === 24)).toBe(true);
  });

  it("GivenTimesWithAnOffset_WhenFindingMidnights_ThenSkipsTheLeftEdge", () => {
    expect(midnightHours(times)).toEqual([2, 5]);
    expect(midnightHours(["2026-12-30T00:00"])).toEqual([]);
  });

  it("GivenAClock_WhenFindingTheCurrentHour_ThenReadsEachTimesOffset", () => {
    // 01:30 on Dec 30 at -07:00 is 08:30 UTC.
    expect(nowHour(times, Date.parse("2026-12-30T08:30:00Z"))).toBe(3);
    expect(nowHour(times, Date.parse("2026-12-30T07:00:00Z"))).toBe(2);
    expect(nowHour(times, Date.parse("2026-12-29T04:00:00Z"))).toBeNull();
    expect(nowHour(times, Date.parse("2027-01-05T00:00:00Z"))).toBeNull();
  });
});

describe("one x scale", () => {
  it("GivenAWidth_WhenPlacingHours_ThenUsesHourOverHoursTimesWidth", () => {
    expect(xAt(0, 600, 120)).toBe(0);
    expect(xAt(24, 600, 120)).toBe(120);
    expect(xAt(119, 600, 120)).toBe(595);
    expect(xAt(3, 600, 0)).toBe(0);
  });

  it("GivenAPointerX_WhenFindingTheHour_ThenPicksTheNearestHourInsideTheForecast", () => {
    expect(hourAt(0, 600, 120)).toBe(0);
    expect(hourAt(122, 600, 120)).toBe(24);
    expect(hourAt(-40, 600, 120)).toBe(0);
    expect(hourAt(900, 600, 120)).toBe(119);
    expect(hourAt(10, 0, 120)).toBe(0);
  });

  it("GivenEveryHour_WhenTheSliderIsPlaced_ThenTheThumbCentreSitsOnTheStake", () => {
    for (const width of [328, 504, 936]) {
      for (const hour of [0, 1, 47, 118, 119]) {
        expect(thumbCentre(hour, width, 120, 24)).toBeCloseTo(xAt(hour, width, 120), 6);
      }
    }
    expect(sliderBox(600, 120, 24)).toEqual({ left: -12, width: 24 + 595 });
    expect(sliderBox(600, 1, 24)).toEqual({ left: -12, width: 24 });
  });
});

describe("readings at the stake", () => {
  const read = readingsAt(hourly, start);
  const values = (models: { name: string; text: string | null }[]) =>
    Object.fromEntries(models.map((m) => [m.name, m.text]));

  it("GivenFriday11Pm_WhenRead_ThenSnowTotalsMatchTheModels", () => {
    expect(read.label).toBe("Fri Feb 20, 11 PM");
    expect(values(read.snow.models)).toEqual({
      NBM: "8.5″",
      ECMWF: "4.6″",
      GEM: "3.5″",
      GFS: "3.1″",
      AIFS: "3.0″",
    });
    expect(read.snow.range).toBe("3.0–8.5″");
    expect(read.snow.middle).toBe("4.5″");
  });

  it("GivenFriday11Pm_WhenRead_ThenTemperatureAndWindMatchTheModels", () => {
    expect(values(read.temperature.models)).toEqual({
      NBM: "32",
      ECMWF: "35",
      GEM: "33",
      GFS: "29",
      AIFS: "30",
    });
    expect(read.wind).toMatchObject({ speed: "5", direction: "northwest", gust: "gusts 7–21" });
  });

  it("GivenTheLastHour_WhenRead_ThenModelsWithValuesStayAndMissingOnesAreNull", () => {
    const last = hourly.times.length - 1;
    const end = readingsAt(hourly, last);
    expect(end.snow.models.every((m) => m.text !== null)).toBe(true);
    const blank = {
      ...hourly,
      models: hourly.models.map((m) => ({
        ...m,
        snowTotal: m.snowTotal.map(() => null),
        hours: m.hours.map((h) => ({ ...h, gust: null, freezingLevel: null })),
      })),
      gust: hourly.gust.map(() => null),
      wind: hourly.wind.map(() => null),
      direction: hourly.direction.map(() => null),
      snowWater: hourly.snowWater.map(() => null),
      rainWater: hourly.rainWater.map(() => null),
      snowTotal: hourly.snowTotal.map(() => null),
    };
    const missing = readingsAt(blank, start);
    expect(missing.snow.models.map((m) => m.text)).toEqual([null, null, null, null, null]);
    expect(missing.snow.range).toBeNull();
    expect(missing.wind).toEqual({
      speed: null,
      direction: null,
      gust: "gusts not given",
      gusts: [],
    });
    // A model with no value is left out of the reading, never read as 0 (MEDI-303).
    expect(missing.freezing).toEqual({ models: [], range: null, sent: false });
  });
});

describe("a model with no value at the stake's hour (MEDI-620)", () => {
  it("GivenOneModelsRunHasEnded_WhenRead_ThenItsFreezingLevelAndGustRowsStayAsDashes", () => {
    const level = { nbm: 9800, gfs: 10200 } as Record<string, number>;
    const ended = {
      ...hourly,
      models: hourly.models.map((m) => ({
        ...m,
        hours: m.hours.map((h, i) => {
          const over = m.key === "gfs" && i >= 35;
          return {
            ...h,
            gust: over ? null : h.gust,
            freezingLevel: over ? null : (level[m.key] ?? null),
          };
        }),
      })),
    };
    const before = readingsAt(ended, 34);
    const after = readingsAt(ended, 35);
    expect(before.freezing.models.map((m) => m.text)).toEqual(["9,800 ft", "10,200 ft"]);
    expect(after.freezing.models.map((m) => [m.name, m.text])).toEqual([
      ["NBM", "9,800 ft"],
      ["GFS", null],
    ]);
    // The range reads only the models with a value.
    expect(after.freezing.range).toBe("9,800");
    expect(after.wind.gusts.map((m) => m.name)).toEqual(before.wind.gusts.map((m) => m.name));
    expect(after.wind.gusts.find((m) => m.key === "gfs")!.text).toBeNull();
    expect(after.wind.gust).not.toMatch(/NaN|Infinity/);
    // AIFS never sends gusts, so it has no row at all.
    expect(after.wind.gusts.some((m) => m.key === "aifs")).toBe(false);
  });
});

describe("snow depth", () => {
  it("GivenTheSample_WhenRead_ThenOnlyModelsWithDepthShowInWholeInches", () => {
    // NBM and AIFS send no depth at all, so they are left out of the row, not shown as dashes.
    const depth = readingsAt(hourly, 35).depth!;
    expect(depth.models.map((m) => [m.name, m.text])).toEqual([
      ["ECMWF", "25″"],
      ["GEM", "9″"],
      ["GFS", "21″"],
    ]);
  });

  it("GivenAModelWithoutDepthAtOneHour_WhenRead_ThenItsReadingIsADashNotZero", () => {
    const gap = {
      ...hourly,
      models: hourly.models.map((m) =>
        m.key === "gem"
          ? { ...m, hours: m.hours.map((h, i) => (i === 35 ? { ...h, snowDepth: null } : h)) }
          : m,
      ),
    };
    const gem = readingsAt(gap, 35).depth!.models.find((m) => m.key === "gem")!;
    expect(gem.value).toBeNull();
    expect(gem.text).toBeNull();
    expect(readingsAt(gap, 36).depth!.models.find((m) => m.key === "gem")!.text).toBe("9″");
  });

  it("GivenNoModelWithDepth_WhenRead_ThenTheRowHasNoReadings", () => {
    const none = {
      ...hourly,
      models: hourly.models.map((m) => ({
        ...m,
        hours: m.hours.map((h) => ({ ...h, snowDepth: null })),
      })),
      snowDepth: hourly.snowDepth.map(() => null),
    };
    expect(readingsAt(none, 35).depth).toBeNull();
  });

  it("GivenADepth_WhenScaling_ThenStartsAt0WithRoundStepsUpTo200Inches", () => {
    expect(depthDomain([])).toEqual({ domain: [0, 10], ticks: [0, 5, 10] });
    expect(depthDomain([26.4])).toEqual({ domain: [0, 30], ticks: [0, 10, 20, 30] });
    expect(depthDomain([88])).toEqual({ domain: [0, 100], ticks: [0, 50, 100] });
    expect(depthDomain([200])).toEqual({ domain: [0, 200], ticks: [0, 100, 200] });
  });
});

describe("snow by day and by model", () => {
  it("GivenFriday_WhenTabled_ThenEachModelIsRoundedOnceFromTheDomainTotal", () => {
    const table = snowTable(days);
    const friday = Object.fromEntries(table.map((r) => [r.name, r.cells[1]]));
    expect(friday).toEqual({
      NBM: "7.9″",
      ECMWF: "4.2″",
      GEM: "3.3″",
      GFS: "3.1″",
      AIFS: "2.3″",
      Average: "4.2″",
    });
    // A run that ends early Sunday: a dash, never 0.
    const ended = withRunEnding(forecast, "EcmwfAifs025Single", 77);
    const aifs = snowTable(toSnowDays(ended, toHourly(ended))).find((r) => r.name === "AIFS")!;
    expect(aifs.cells.slice(3)).toEqual([null, null]);
    expect(snowTable([])).toEqual([]);
  });

  it("GivenADay_WhenTabled_ThenEachModelHasItsWaterForTheSameHoursAndAnAverageRow", () => {
    const table = snowTable(days);
    const friday = days[1]!;
    const fridayHours = hourly.times.flatMap((t, i) => (t.startsWith(friday.date) ? [i] : []));
    const nbm = hourly.models.find((m) => m.name === "NBM")!;
    const nbmWater = fridayHours.reduce((sum, i) => sum + nbm.hours[i]!.water!, 0);
    expect(table.find((r) => r.name === "NBM")!.water[1]).toBe(`${nbmWater.toFixed(2)}″`);
    const average = table.at(-1)!;
    expect(average.key).toBe("average");
    expect(average.name).toBe("Average");
    const waters = table.slice(0, -1).map((r) => Number(r.water[1]?.replace("″", "")));
    expect(waters.every((w) => w >= 0)).toBe(true);
    expect(average.water[1]).toMatch(/^\d+\.\d{2}″$/);
  });

  it("GivenAModelWithWaterButNoSnowTotal_WhenTabled_ThenTheAverageWaterLeavesItOutLikeTheAverageSnow", () => {
    // A partial day: one model's snow total is missing but its water is complete. The Average row's
    // snow leaves that model out, so its water must too, or the two cells describe different models.
    const friday = days[1]!;
    const withGap = days.map((d, i) =>
      i !== 1
        ? d
        : {
            ...d,
            byModel: d.byModel.map((b, k) => (k === 0 ? { ...b, total: null, water: 99 } : b)),
          },
    );
    const average = snowTable(withGap).at(-1)!;
    const rest = friday.byModel
      .slice(1)
      .map((b) => b.water)
      .filter((w): w is number => w !== null)
      .sort((a, b) => a - b);
    const expected = rest.reduce((a, b) => a + b, 0) / rest.length;
    expect(average.water[1]).toBe(`${expected.toFixed(2)}″`);
  });

  it("GivenAModelWithNoWaterForAnHour_WhenTabled_ThenItsWaterIsADashNotZero", () => {
    const gap: typeof forecast = {
      ...forecast,
      hourly: {
        ...forecast.hourly,
        models: forecast.hourly.models.map((m) =>
          m.model === "GfsSeamless"
            ? { ...m, precipitation: m.precipitation.map((v, i) => (i === 30 ? null : v)) }
            : m,
        ),
      },
    };
    const gfs = snowTable(toSnowDays(gap, toHourly(gap))).find((r) => r.name === "GFS")!;
    // Hour 30 is on the second day.
    expect(gfs.water[1]).toBeNull();
    expect(gfs.water[0]).not.toBeNull();
  });

  it("GivenADay_WhenItsRangeIsWritten_ThenSaysTheRangeNoSnowOrNoData", () => {
    expect(dayRangeText(days[1]!)).toBe("2.3–7.9″");
    expect(dayRangeText(day({ low: 0, middle: 0, high: 0.04 }))).toBe("No snow");
    expect(dayRangeText(day(null))).toBe("No data");
  });

  it("GivenABigStorm_WhenScalingSnow_ThenTheTopGrowsPast10Inches", () => {
    expect(snowTop([8.5])).toBe(10);
    expect(snowTop([])).toBe(10);
    expect(snowTop([13.2])).toBe(14);
    expect(snowTop([22])).toBe(22);
  });
});

describe("touch and ticks", () => {
  it("GivenAFinger_WhenItMovesDownOrBarely_ThenItDoesNotDragTheStake", () => {
    expect(isSideways(3, 0)).toBe(false);
    expect(isSideways(8, 40)).toBe(false);
    expect(isSideways(-12, 4)).toBe(true);
  });

  it("GivenASnowScale_WhenPickingTicks_ThenStepsWidenForBiggerStorms", () => {
    expect(snowTicks(10)).toEqual([5, 10]);
    expect(snowTicks(24)).toEqual([10, 20]);
    expect(snowTicks(60)).toEqual([20, 40, 60]);
  });
});

describe("stake card", () => {
  it("GivenReadings_WhenOrdered_ThenHighestFirstAndMissingLast", () => {
    const reading = (name: string, value: number | null) => ({
      id: name,
      key: "nbm" as const,
      name,
      value,
      text: value === null ? null : String(value),
    });
    const models = [reading("a", null), reading("b", 1), reading("c", 3), reading("d", null)];
    expect(dotOrder(models).map((m) => m.name)).toEqual(["c", "b", "a", "d"]);
  });

  it("GivenAnyHour_WhenPlaced_ThenTheCardStaysInsideTheChart", () => {
    for (const width of [437, 1000]) {
      for (let x = 0; x <= width; x += 1) {
        const box = cardBox(x, width);
        const left = "left" in box ? box.left : width - box.right - CARD_WIDTH;
        expect(left).toBeGreaterThanOrEqual(0);
        expect(left + CARD_WIDTH).toBeLessThanOrEqual(width);
      }
    }
  });
});

describe("labels at the last hour", () => {
  const hours = 168;
  const last = (width: number) => xAt(hours - 1, width, hours);

  it("GivenStakeAtLastHourOn1280_WhenPlacingScaleLabels_ThenTheyMoveToTheLeftEdgeClearOfTheCard", () => {
    const width = 1280;
    const side = labelSide(last(width), width, SCALE_LABEL_WIDTH, "right", true);
    expect(side).toBe("left");
    const box = cardBox(last(width), width);
    const cardLeft = "left" in box ? box.left : width - box.right - CARD_WIDTH;
    expect(4 + SCALE_LABEL_WIDTH).toBeLessThanOrEqual(cardLeft);
  });

  it("GivenStakeAtLastHourOn360_WhenPlacingFreezingLabel_ThenItMovesLeftOfTheDots", () => {
    expect(labelSide(last(328), 328, FREEZING_LABEL_WIDTH, "right", false)).toBe("left");
  });

  it("GivenStakeMidChart_WhenPlacingScaleLabels_ThenTheyKeepTheirSide", () => {
    expect(labelSide(100, 328, SCALE_LABEL_WIDTH, "right", false)).toBe("right");
    expect(labelSide(100, 328, SCALE_LABEL_WIDTH, "left", false)).toBe("left");
  });

  it("GivenStakeAtEveryHour_WhenPlacingLabels_ThenNothingCoversThemWhileAnEdgeIsFree", () => {
    const overlaps = (span: [number, number], covered: [number, number][]) =>
      covered.some(([a, b]) => span[1] > a && span[0] < b);
    let moved = 0;
    for (const [width, card] of [
      [328, false],
      [1000, true],
    ] as const) {
      // Each label with the spot it is drawn at on the left edge: the freezing label starts
      // past the scale's label, so its check must use that span, not the edge's.
      for (const [labelWidth, leftX] of [
        [SCALE_LABEL_WIDTH, LABEL_INSET],
        [FREEZING_LABEL_WIDTH, FREEZING_LEFT_X],
      ] as const) {
        for (let h = 0; h < hours; h += 1) {
          const x = xAt(h, width, hours);
          const covered = coveredSpans(x, width, card);
          const side = labelSide(x, width, labelWidth, "right", card, leftX);
          const free = (["left", "right"] as const).filter(
            (s) => !overlaps(labelSpan(s, width, labelWidth, leftX), covered),
          );
          // While either edge is free, the chosen one is free: a labelSide that ignored the stake
          // or the card (always "right") fails here at the last hours.
          if (free.length > 0) {
            expect(overlaps(labelSpan(side, width, labelWidth, leftX), covered)).toBe(false);
          }
          // The preferred edge is kept whenever it is free.
          if (free.includes("right")) expect(side).toBe("right");
          else if (side === "left") moved += 1;
        }
      }
    }
    // The label really does move at some hours, so the check above is not empty.
    expect(moved).toBeGreaterThan(0);
  });

  it("GivenStakeNearX130OnAWideChart_WhenFreezingLabelPrefersLeft_ThenItDoesNotLandOnTheStake", () => {
    // Drawn at FREEZING_LEFT_X the label covers [70,170], which holds the stake; checked from
    // LABEL_INSET it would cover [4,104] and wrongly pass.
    expect(labelSide(130, 1000, FREEZING_LABEL_WIDTH, "left", false, FREEZING_LEFT_X)).toBe(
      "right",
    );
    expect(labelSide(130, 1000, FREEZING_LABEL_WIDTH, "left", false)).toBe("left");
  });

  it("GivenTheFreezingLabelOnTheLeft_WhenPlaced_ThenItStartsPastTheScaleLabel", () => {
    expect(FREEZING_LEFT_X).toBeGreaterThanOrEqual(LABEL_INSET + SCALE_LABEL_WIDTH);
  });

  it("GivenTheSolidNotes_WhenReworded_ThenTheirMeasuredWidthsMustBeUpdated", () => {
    // Widths are measured text widths. A new wording needs a new measurement (see stake.ts).
    expect(SOLID_NOTES).toEqual([
      { text: "Every model has at least this much", width: 215 },
      { text: "Every model has this", width: 128 },
    ]);
    // 14 px text is never narrower than about 5.5 px a character.
    for (const note of SOLID_NOTES) expect(note.width).toBeGreaterThan(note.text.length * 5.5);
  });

  it("GivenStakeAtLastHour_WhenPlacingTheSolidNote_ThenItClearsTheStakeAndStaysTallEnough", () => {
    const width = 1280;
    const xs = Array.from({ length: hours }, (_, i) => xAt(i, width, hours));
    // Shading grows to the right, so the note must slide right until it is tall enough.
    const heights = xs.map((_, i) => (i < 100 ? 10 : 60));
    const stake = last(width);
    const right = solidLabelRight(xs, heights, 215, 28, stake);
    expect(right).not.toBeNull();
    expect(right! + 0).toBeLessThan(stake - 7);
    const left = right! - 215;
    xs.forEach((x, j) => {
      if (x >= left && x <= right!) expect(heights[j]).toBeGreaterThanOrEqual(28);
    });
  });

  it("GivenShadingTooShortEverywhere_WhenPlacingTheSolidNote_ThenThereIsNone", () => {
    const xs = [0, 100, 200, 300];
    expect(solidLabelRight(xs, [5, 5, 5, 5], 80, 28, 300)).toBeNull();
    expect(solidLabelRight(xs, [null, null, null, null], 80, 28, 300)).toBeNull();
  });
});

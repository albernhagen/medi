import { describe, expect, it, vi } from "vitest";
import type { ForecastState } from "./forecast";
import {
  asksSnowDepth,
  changeText,
  dayText,
  depthChart,
  lookUpSnowDepth,
  measuredDepthView,
  stationName,
  whereText,
  type ApiSnowDay,
  type ApiSnowDepth,
  type SnowDepthSource,
} from "./measured-depth";
import { sampleForecast } from "./sample";

const input = { latitude: "37.8989", longitude: "-107.7128" };

function stateIn(countryCode: string): ForecastState {
  const forecast = sampleForecast();
  return {
    status: "ready",
    input,
    forecast: { ...forecast, point: { ...forecast.point, countryCode } },
  };
}

/** 30 days ending 2026-12-27, each depth from `depthOn(i)`. */
function days(depthOn: (i: number) => number | null): ApiSnowDay[] {
  return Array.from({ length: 30 }, (_, i) => {
    const date = new Date(Date.UTC(2026, 10, 28 + i)).toISOString().slice(0, 10);
    return { date, depth: depthOn(i) };
  });
}

const station = {
  id: "713",
  name: "Red Mountain Pass",
  elevation: 11060,
  distance: 0.5,
  url: "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713",
};

const answer = (d: ApiSnowDay[]): ApiSnowDepth => ({ station, days: d });

describe("asksSnowDepth and lookUpSnowDepth", () => {
  const source = () => {
    const getSnowDepth = vi.fn<SnowDepthSource["getSnowDepth"]>(async () => ({
      ok: false,
      failure: "no_station",
    }));
    return { getSnowDepth };
  };

  it("GivenAUsPoint_ThenAsksForThePoint", async () => {
    const api = source();
    expect(asksSnowDepth(stateIn("US"))).toBe(true);
    await lookUpSnowDepth(stateIn("us"), api);
    expect(api.getSnowDepth).toHaveBeenCalledWith({ latitude: 37.8989, longitude: -107.7128 });
  });

  it.each(["CA", ""])("GivenCountry %j_ThenMakesNoCall", async (code) => {
    const api = source();
    expect(asksSnowDepth(stateIn(code))).toBe(false);
    expect(await lookUpSnowDepth(stateIn(code), api)).toBeNull();
    expect(api.getSnowDepth).not.toHaveBeenCalled();
  });

  it("GivenNoForecast_ThenMakesNoCall", async () => {
    const api = source();
    const failed: ForecastState = { status: "failed", input, failure: "unavailable" };
    expect(await lookUpSnowDepth(failed, api)).toBeNull();
    expect(api.getSnowDepth).not.toHaveBeenCalled();
  });
});

describe("measuredDepthView", () => {
  it("GivenReadings_ThenLeadsWithTheNewestAndItsDateAndTheWeeksChange", () => {
    // The last day isn't reported yet; the newest reading is Dec 26, 44 in; Dec 19 had 41 in.
    const view = measuredDepthView(
      answer(days((i) => (i === 29 ? null : 41 + Math.max(0, i - 21) * 0.4))),
      11122,
    );
    expect(view.latest).toEqual({ depth: "44 in", day: "Sat, Dec 26" });
    expect(view.change).toBe("Up 3 in in 7 days");
    expect(view.station).toBe("Red Mountain Pass SNOTEL");
    expect(view.where).toBe("0.5 miles away at 11,060 ft, 62 ft below this point");
    expect(view.url).toBe(station.url);
    expect(view.rows).toHaveLength(30);
    expect(view.rows[29]).toEqual({ day: "Sun, Dec 27", depth: "No reading" });
    expect(view.rows[28]).toEqual({ day: "Sat, Dec 26", depth: "44 in" });
  });

  it("GivenTheDayAWeekEarlierIsMissing_ThenLeavesTheChangeOut", () => {
    const view = measuredDepthView(answer(days((i) => (i === 22 ? null : 40))), 11000);
    expect(view.latest?.depth).toBe("40 in");
    expect(view.change).toBeNull();
  });

  it("GivenNoReadingAtAll_ThenNoLatestNoChangeAndNoChart", () => {
    const view = measuredDepthView(answer(days(() => null)), 11000);
    expect(view.latest).toBeNull();
    expect(view.change).toBeNull();
    expect(view.chart).toBeNull();
  });
});

describe("the words", () => {
  it.each([
    [40, 43, "Up 3 in in 7 days"],
    [43, 40, "Down 3 in in 7 days"],
    [40, 40, "No change in 7 days"],
  ])("Given %d then %d_ThenSays %j", (from, to, words) => {
    expect(changeText(from, to)).toBe(words);
  });

  it("GivenAStationAbove_ThenSaysAbove_AndOneMileIsSingular", () => {
    expect(whereText({ ...station, distance: 1, elevation: 9600 }, 9000)).toBe(
      "1 mile away at 9,600 ft, 600 ft above this point",
    );
    expect(whereText({ ...station, distance: 12.3 }, 11060)).toBe(
      "12.3 miles away at 11,060 ft, at the same elevation as this point",
    );
  });

  it("GivenANameWithTheNetwork_ThenDoesNotRepeatIt", () => {
    expect(stationName("Olallie Meadows")).toBe("Olallie Meadows SNOTEL");
    expect(stationName("Upper SNOTEL Site")).toBe("Upper SNOTEL Site");
  });

  it("GivenADate_ThenItIsTheSameDayInAnyServerZone", () => {
    expect(dayText("2026-12-26")).toBe("Sat, Dec 26");
  });
});

describe("depthChart", () => {
  it("GivenAMissingDay_ThenItHasNoBar_NeverOneAtZero", () => {
    const chart = depthChart(days((i) => (i === 10 ? null : 30)))!;
    expect(chart.bars).toHaveLength(29);
    expect(chart.bars.some((bar) => bar.x === 10 * 10)).toBe(false);
  });

  it("GivenAZeroReading_ThenItKeepsAFlatBarAtTheZeroLine", () => {
    const chart = depthChart(days((i) => (i === 5 ? 0 : 20)))!;
    const zero = chart.bars.find((bar) => bar.x === 50)!;
    expect(zero.y).toBe(chart.bottom);
  });

  it("GivenAShallowPack_ThenTheScaleStartsAt0AndReaches10In", () => {
    const chart = depthChart(days(() => 3))!;
    const top = chart.grid[chart.grid.length - 1]!;
    expect(top.label).toBe("10 in");
    // A 3 in day reaches 30% of the way from the 0 line to the 10 in line.
    const bar = chart.bars[0]!;
    expect((chart.bottom - bar.y) / (chart.bottom - top.y)).toBeCloseTo(0.3);
  });

  it("GivenADeepPack_ThenTheScaleGrowsPastIt", () => {
    const chart = depthChart(days(() => 212))!;
    expect(Number.parseInt(chart.grid[chart.grid.length - 1]!.label)).toBeGreaterThanOrEqual(212);
  });

  it("GivenThirtyDays_ThenFourWeeklyLabelsEndingOnTheNewestDay", () => {
    const chart = depthChart(days(() => 30))!;
    expect(chart.dates.map((d) => d.text)).toEqual(["Dec 6", "Dec 13", "Dec 20", "Dec 27"]);
    expect(chart.dates.at(-1)).toMatchObject({ left: 100, end: true });
    expect(chart.dates[0]!.left).toBeGreaterThan(20);
  });
});

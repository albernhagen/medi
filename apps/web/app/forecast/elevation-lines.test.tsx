import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { SnowField } from "./charts";
import { elevationLine, elevationNames, elevationTotals } from "./elevation-lines";
import type { ApiForecast } from "./forecast";
import { sampleForecast } from "./sample";
import { buildForecastView } from "./view";

const own = sampleForecast();
/** The same forecast with half as much snow again, as at a higher elevation. */
const higher: ApiForecast = {
  ...own,
  hourly: {
    ...own.hourly,
    models: own.hourly.models.map((m) => ({
      ...m,
      snowfall: m.snowfall.map((v) => (v === null ? null : v * 1.5)),
    })),
  },
};
const view = buildForecastView(own, new Date("2026-02-20T00:30:00Z"));
const line = elevationLine(12500, higher);

describe("elevationTotals", () => {
  it("GivenAnotherElevation_ThenItsAverageOverTheSameModelsAsTheChart", () => {
    const [high] = elevationTotals([line], view.hourly);
    expect(high!.name).toBe("12,500 ft");
    expect(high!.values).toHaveLength(view.hourly.times.length);
    const hour = 40;
    expect(high!.values[hour]).toBeCloseTo(view.hourly.snowTotal[hour]!.middle * 1.5, 1);
  });

  it("GivenOnlySomeModelsOn_ThenOnlyTheyCount_AndWithNoneThereIsNoValue", () => {
    const [only] = view.hourly.models.filter((m) => m.inConsensus);
    const { times } = view.hourly;
    const [high] = elevationTotals([line], { times, models: [only!] });
    expect(high!.values[40]).toBeCloseTo(only!.snowTotal[40]! * 1.5, 1);
    expect(elevationTotals([line], { times, models: [] })[0]!.values[40]).toBeNull();
  });

  it("GivenALineFromAnotherFirstHour_ThenItIsLeftOut", () => {
    const { models, times } = view.hourly;
    expect(elevationTotals([line], { models, times: times.slice(1) })).toEqual([]);
  });
});

describe("elevationNames", () => {
  const at = (feet: number, values: (number | null)[]) => ({ feet, name: `${feet} ft`, values });

  it("GivenAHigherAndALowerElevation_ThenOneAboveItsLineAndOneBelow_ApartAlongTheChart", () => {
    const values = Array.from({ length: 10 }, (_, i) => i);
    expect(elevationNames([at(12500, values), at(9500, values)], 11018)).toEqual([
      { name: "12500 ft", hour: 4, total: 4, above: true },
      { name: "9500 ft", hour: 7, total: 7, above: false },
    ]);
  });

  it("GivenALineThatStopsEarlyOrHasNoValue_ThenNamedWhereItStopsOrNotAtAll", () => {
    const early = at(12500, [0, 2, null, null, null, null, null, null, null, null]);
    expect(elevationNames([early, at(9500, [null, null])], 11018)).toEqual([
      { name: "12500 ft", hour: 1, total: 2, above: true },
    ]);
  });
});

describe("the snow total chart with other elevations (MEDI-653)", () => {
  const draw = (lines: Parameters<typeof elevationTotals>[0], props: object = {}) =>
    renderToStaticMarkup(
      <SnowField
        hourly={view.hourly}
        days={view.fieldDays}
        start={40}
        elevation={11018}
        otherElevations={lines}
        {...props}
      />,
    );
  const count = (html: string, name: string) => html.split(`class="${name}"`).length - 1;

  it("GivenOneOther_ThenAThinLineABoldOneForThisElevationAndItsTotalInWords", () => {
    const html = draw([line]);
    expect(count(html, "other-elevation")).toBe(1);
    expect(count(html, "middle bold")).toBe(1);
    expect(count(html, "middle")).toBe(0);
    expect(html).toContain("At 12,500 ft, average");
    expect(html.match(/>12,500 ft<\/text>/g)).toHaveLength(1);
    // The scale takes the higher line in: no point is above the chart.
    const d = /class="other-elevation" d="([^"]+)"/.exec(html)![1]!;
    const heights = [...d.matchAll(/,(-?[\d.]+)/g)].map((m) => Number(m[1]));
    expect(Math.min(...heights)).toBeGreaterThanOrEqual(0);
  });

  it("GivenNoOthers_ThenTheChartIsAsBefore", () => {
    const html = draw([]);
    expect(count(html, "other-elevation")).toBe(0);
    expect(count(html, "middle")).toBe(1);
    expect(html).not.toContain("thin grey");
  });
});

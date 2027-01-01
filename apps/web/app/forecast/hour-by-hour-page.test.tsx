import { readFileSync } from "node:fs";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { SnowField } from "./charts";
import type { ApiForecast, Value } from "./forecast";
import type { ChartId, RangeDays } from "./hour-by-hour";
import { sampleForecast } from "./sample";
import { buildForecastView } from "./view";

const plain = (html: string) => html.split(/<[^>]*>/).join("");

/**
 * Fourteen days from Monday 2026-12-28 for two models: NBM all the way, ECMWF only to the end of
 * day 10, as a run that stops early. The sun rises at 7:20 AM and sets at 4:50 PM each day.
 */
function fourteenDays(): ApiForecast {
  const base = sampleForecast();
  const dates = Array.from({ length: 14 }, (_, d) => {
    const day = 28 + d;
    return day <= 31 ? `2026-12-${day}` : `2027-01-${String(day - 31).padStart(2, "0")}`;
  });
  const times = dates.flatMap((date) =>
    Array.from({ length: 24 }, (_, h) => `${date}T${String(h).padStart(2, "0")}:00:00-07:00`),
  );
  const stopAt = 10 * 24;
  const series = (v: number, ends: boolean): Value[] =>
    times.map((_, i) => (ends && i >= stopAt ? null : v));
  const model = (id: string, ends: boolean) => ({
    model: id,
    temperature: series(20, ends),
    precipitation: series(0.01, ends),
    snowWater: series(0.01, ends),
    rainWater: series(0, ends),
    snowfall: series(0.1, ends),
    windSpeed: series(5, ends),
    windGust: series(10, ends),
    windDirection: series(270, ends),
    snowDepth: series(2, ends),
  });
  const daily = (id: string, ends: boolean) => ({
    model: id,
    partial: dates.map(() => false),
    snowfall: dates.map((_, d) => (ends && d >= 10 ? null : 2.4)),
  });
  return {
    ...base,
    models: [
      { id: "NcepNbmConus", name: "NBM", primary: true, inConsensus: true },
      { id: "EcmwIfs", name: "ECMWF", primary: false, inConsensus: true },
    ],
    hourly: {
      times,
      models: [model("NcepNbmConus", false), model("EcmwIfs", true)],
    },
    daily: {
      dates,
      models: [daily("NcepNbmConus", false), daily("EcmwIfs", true)],
      sunrise: dates.map((d) => `${d}T07:20:00-07:00`),
      sunset: dates.map((d) => `${d}T16:50:00-07:00`),
    },
  };
}

const view = buildForecastView(fourteenDays(), new Date("2026-12-28T12:00:00Z"));

const field = (
  props: { days?: RangeDays; phone?: boolean; start?: number; closed?: ChartId[] } = {},
) =>
  renderToStaticMarkup(
    <SnowField
      hourly={view.hourly}
      days={view.fieldDays}
      start={props.start ?? 30}
      nights={view.nights}
      startAsPhone={props.phone ?? true}
      startDays={props.days}
      startClosed={props.closed}
      elevation={view.elevation}
    />,
  );

/** The day band's cells: flex-basis and words. */
const bandCells = (html: string) => {
  const band = html.slice(html.indexOf('class="day-band'), html.indexOf("</ol>"));
  return [...band.matchAll(/<li style="flex-basis:([\d.]+)%">(.*?)<\/li>/g)].map((m) => ({
    basis: Number(m[1]),
    text: plain(m[2]!).replace(/\s+/g, " "),
  }));
};
const sliderMax = (html: string) => Number(/class="stake-slider"[^>]*max="(\d+)"/.exec(html)![1]);
const sliderValue = (html: string) =>
  Number(/class="stake-slider"[^>]*value="(\d+)"/.exec(html)![1]);
/** The chart drawings: every svg with gridlines, but the Light strip (light-page.test.tsx). */
const charts = (html: string) =>
  html
    .split("<svg")
    .slice(1)
    .filter((svg) => svg.includes('class="grid') && !svg.includes('class="light-strip"'));

describe("hour by hour: the range of days", () => {
  it("GivenFourteenDaysOfData_WhenEachRangeIsChosen_ThenTheChartsDayBandAndSliderFollowIt", () => {
    for (const days of [3, 7, 14] as const) {
      const out = field({ days, phone: false });
      expect(sliderMax(out)).toBe(days * 24 - 1);
      const cells = bandCells(out);
      expect(cells).toHaveLength(days);
      for (const cell of cells) expect(cell.basis).toBeCloseTo(100 / days);
      for (const chart of charts(out)) {
        expect(chart.match(/class="grid midnight"/g)).toHaveLength(days - 1);
      }
      // The chosen option is the checked radio.
      expect(out).toMatch(new RegExp(`checked="" value="${days}"`));
    }
  });

  it("GivenNoSavedChoice_WhenThePageOpens_ThenPhonesShowThreeDaysAndWiderScreensSeven", () => {
    // On a phone the other days are past the screen's edge (chart-scroll-page.test.tsx).
    expect(sliderMax(field({ phone: true }))).toBe(3 * 24 - 1);
    expect(sliderMax(field({ phone: false }))).toBe(7 * 24 - 1);
    expect(bandCells(field({ phone: false }))).toHaveLength(7);
  });

  it("GivenFourteenDays_WhenTheDayBandIsDrawn_ThenEachCellIsTwoLettersAndTheDate", () => {
    const out = field({ days: 14 });
    expect(out).toContain('class="day-band short"');
    const cells = bandCells(out);
    expect(cells[0]!.text).toBe("Mo 28");
    expect(cells[1]!.text).toBe("Tu 29");
    expect(cells.at(-1)!.text).toBe("Su 10");
    // Each cell keeps its share of the width and clips, so the band can't scroll sideways at
    // 360 px, in either theme: the field colours are the same in light and dark.
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(css).toMatch(
      /\.day-band li \{[^}]*flex-shrink: 0;[^}]*min-width: 0;[^}]*overflow: hidden;/,
    );
    expect(css).toMatch(/\.day-band\.short li \{[^}]*padding: 0 1px;/);
    expect(field({ days: 7 })).toContain('class="day-band"');
  });

  it("GivenAStakePastTheRange_WhenTheRangeIsShort_ThenTheStakeSitsOnItsLastHour", () => {
    expect(sliderValue(field({ days: 14, start: 200 }))).toBe(200);
    const short = field({ days: 3, start: 200, phone: false });
    expect(sliderValue(short)).toBe(71);
    expect(plain(short)).toContain("Wed Dec 30, 11 PM");
  });

  it("GivenARangePastAModelsLastHour_WhenDrawn_ThenItsLineStopsThereAndNeverDropsToZero", () => {
    const out = field({ days: 14 });
    expect(out).toContain(">ECMWF ends</text>");
    const snow = out.slice(out.indexOf(">Snow total<"), out.indexOf(">Temperature<"));
    const ecmwf = /class="line model-ecmwf" d="([^"]*)"/.exec(snow)![1]!;
    // One run, from hour 0 to hour 239 of 336, and no point after it.
    expect(ecmwf.match(/M/g)).toHaveLength(1);
    const xs = [...ecmwf.matchAll(/[ML]([\d.]+),/g)].map((m) => Number(m[1]));
    expect(Math.max(...xs)).toBeCloseTo((239 / 336) * 328, 0);
    expect(out).not.toMatch(/NaN|Infinity/);
    // Inside its run, the range ends before ECMWF does: no "ends" label.
    expect(field({ days: 7, phone: false })).not.toContain("ECMWF ends");
  });

  it("GivenAnyRange_WhenDrawn_ThenTheNoteSaysLaterDaysReadAsBlocks", () => {
    const text = plain(field({ days: 14 }));
    expect(text).toContain(
      "Past about day 5 the models step every 3 to 6 hours, so later days read as blocks, not exact hours.",
    );
    expect(field()).toContain('<h2 id="field-heading">Hour by hour</h2>');
  });
});

describe("hour by hour: under the last chart", () => {
  const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");

  it("GivenAnyRange_WhenDrawn_ThenNoDayNamesRowFollowsTheLastChart", () => {
    for (const days of [3, 7, 14] as const) {
      const out = field({ days, closed: [], phone: false });
      expect(out).not.toContain("row-day-names");
      // Nothing drawn after the snow depth chart, the last one: every svg has gridlines.
      const last = out.slice(out.indexOf(">Snow depth<"));
      expect(last.match(/<svg width/g)).toHaveLength(1);
      expect(last).not.toContain('class="field-row');
      // The day band names each day once, above the charts.
      expect(bandCells(out)).toHaveLength(days);
    }
    expect(css).not.toContain("row-day-names");
  });

  it("GivenTheStickyBlock_WhenTheLastChartScrollsPast_ThenItLetsGoSinceTheirBlockEndsThere", () => {
    const out = field({ days: 14, closed: [] });
    // Walk the divs from the block that holds the sticky one to its closing tag. A sticky element
    // stays inside its parent, so it lets go where the parent ends.
    const inside = out.slice(out.indexOf('<div class="field-hours"'));
    let depth = 0;
    let end = 0;
    for (const tag of inside.matchAll(/<(\/?)div\b/g)) {
      depth += tag[1] ? -1 : 1;
      if (depth === 0) {
        end = tag.index;
        break;
      }
    }
    const block = inside.slice(0, end);
    expect(
      block.startsWith('<div class="field-hours" data-stake="hidden"><div class="field-sticky">'),
    ).toBe(true);
    expect(block).toContain('class="day-band short"');
    const rows = block.split('<div class="field-row').slice(1);
    expect(rows.at(-1)).toContain(">Snow depth<");
    expect(css).toMatch(/\.field-sticky \{\s*position: sticky;/);
  });
});

describe("hour by hour: night", () => {
  it("GivenSunriseAndSunset_WhenDrawn_ThenEveryChartShadesEachNightBehindTheData", () => {
    const out = field({ days: 3, closed: [], phone: false });
    const drawn = charts(out);
    // The weather row (MEDI-427), snow total, snowfall, temperature, freezing level, gusts, sky
    // and depth (MEDI-303).
    expect(drawn).toHaveLength(8);
    for (const chart of drawn) {
      const nights = [...chart.matchAll(/<rect class="night" x="([\d.]+)" width="([\d.]+)"/g)];
      // Before the first sunrise, two nights between the days, and the last evening.
      expect(nights).toHaveLength(4);
      // The first sunset, 4:50 PM, is 16.83 hours into a 72-hour chart 328 px wide.
      expect(Number(nights[1]![1])).toBeCloseTo((16 + 50 / 60) * (328 / 72), 1);
      // Night comes first in the drawing, so the gridlines and data sit over it.
      expect(chart.indexOf('class="night"')).toBeLessThan(chart.indexOf('class="grid'));
    }
  });

  it("GivenTheNightToken_WhenRead_ThenItIsDefinedOnceAndUsedForTheColumns", () => {
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(css).toMatch(/--field-night: rgb\(0 0 0 \/ 50%\);/);
    expect(css).toMatch(/\.plot \.night \{\s*fill: var\(--field-night\);/);
    const design = readFileSync(new URL("../../../../design.md", import.meta.url), "utf8");
    expect(design).toContain("`--field-night`");
  });
});

describe("hour by hour: chart groups", () => {
  const groups = (html: string) =>
    [
      ...html.matchAll(
        /<button type="button" class="group-toggle" aria-expanded="(true|false)"[^>]*>(.*?)<\/button>/g,
      ),
    ].map((m) => ({ open: m[1] === "true", text: plain(m[2]!) }));

  it("GivenThePageOpens_WhenNothingIsSaved_ThenTheGroupsShowInOrderWithOnlySnowDepthClosed", () => {
    const out = field({ days: 3 });
    const all = groups(out);
    const names = [
      "Snow total",
      "Snowfall per 6 hours",
      "Temperature",
      "Freezing level",
      "Wind gusts",
      "Sky",
      "Snow depth",
    ];
    expect(all).toHaveLength(names.length);
    all.forEach((g, i) => expect(g.text.startsWith(names[i]!)).toBe(true));
    expect(all.map((g) => g.open)).toEqual([true, true, true, true, true, true, false]);
    expect(all[2]!.text).toContain("20°F");
    expect(all[4]!.text).toMatch(/5 mph, gusts \d+/);
    // The sky says its word in the header.
    expect(all[5]!.text).toMatch(/Sky(Mostly clear|Partly cloudy|Mostly cloudy|Overcast)/);
  });

  it("GivenAClosedChart_WhenDrawn_ThenOnlyItsHeaderShowsWithItsReading", () => {
    const out = field({ days: 3, closed: ["temperature", "sky", "depth"] });
    const temperature = groups(out)[2]!;
    expect(temperature.open).toBe(false);
    expect(temperature.text).toContain("20°F");
    const at = out.indexOf('class="field-row chart-group closed"');
    expect(at).toBeGreaterThan(0);
    const row = out.slice(at, out.indexOf('<div class="field-row', at + 1));
    expect(row).not.toContain("<svg");
    expect(row).toContain('hidden=""');
    // The other charts and the weather row still draw.
    expect(charts(out)).toHaveLength(5);
  });
});

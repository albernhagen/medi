// The charts MEDI-303 adds to the hourly section, drawn from the sample as the page draws them.

import { readFileSync } from "node:fs";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { SnowField } from "./charts";
import type { ChartId } from "./hour-by-hour";
import { sampleForecast } from "./sample";
import { buildForecastView } from "./view";

const view = buildForecastView(sampleForecast(), new Date("2026-02-19T12:00:00Z"));
/** 11 AM Friday: snow, GFS's freezing level and gusts from four models. */
const SNOWY = 35;

const plain = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replaceAll("&#x27;", "'");

const field = (props: { closed?: ChartId[]; hour?: number; phone?: boolean } = {}) =>
  renderToStaticMarkup(
    <SnowField
      hourly={view.hourly}
      days={view.fieldDays}
      start={props.hour ?? SNOWY}
      nights={view.nights}
      startAsPhone={props.phone ?? false}
      startDays={3}
      startClosed={props.closed ?? []}
      elevation={view.elevation}
    />,
  );

/** One chart group, from its header to the next row. */
const group = (html: string, name: string) => {
  const name_ = html.indexOf(`<span class="group-name">${name}</span>`);
  expect(name_).toBeGreaterThan(0);
  const at = html.lastIndexOf('<div class="field-row', name_);
  const end = html.indexOf('<div class="field-row', name_);
  return html.slice(at, end < 0 ? undefined : end);
};

describe("snow total", () => {
  it("GivenTheLowestModel_WhenDrawn_ThenItIsAThinLineNotASolidBlock", () => {
    const snow = group(field(), "Snow total");
    expect(snow).toMatch(/<path class="floor" d="M/);
    expect(snow).not.toContain('class="solid"');
  });
});

describe("snowfall per 6 hours", () => {
  it("GivenSnowyBlocks_WhenDrawn_ThenEachHasAPaleAndABrightBarAndTheReadingSaysWater", () => {
    const html = group(field(), "Snowfall per 6 hours");
    const pale = html.match(/<rect class="bar-high"/g) ?? [];
    const bright = html.match(/<rect class="bar-low"/g) ?? [];
    // Three days of 6-hour blocks, every one with models.
    expect(pale).toHaveLength(12);
    expect(bright).toHaveLength(12);
    const text = plain(html);
    expect(text).toMatch(/\d\.\d–\d\.\d″/);
    expect(text).toMatch(/Water in it: about 0\.\d\d″/);
    expect(text).toContain("Pale bar: the highest model. Bright bar: the lowest.");
    // Night, midnights and the stake on the new chart too.
    expect(html).toContain('class="night"');
    expect(html).toContain('class="grid midnight"');
    expect(html).toContain('class="stake-line"');
  });

  it("GivenADryBlock_WhenRead_ThenTheZeroReadoutIsNormalSize", () => {
    // Sunday noon in the sample is dry.
    const html = group(field({ hour: 60 }), "Snowfall per 6 hours");
    expect(html).toContain('<span class="zero">');
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(css).toMatch(
      /\.forecast \.large-reading \.zero \{[^}]*font-size: var\(--text-reading\);/,
    );
  });
});

describe("temperature", () => {
  it("GivenFeelsLike_WhenDrawn_ThenItIsOneDottedLineAndTheReadingSaysIt", () => {
    const html = group(field(), "Temperature");
    expect(html.match(/<path class="feels-like" d="M/g)).toHaveLength(1);
    expect(plain(html)).toMatch(/Dotted line: feels like -?\d+°/);
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(css).toMatch(/\.plot \.feels-like \{[^}]*stroke-dasharray: 0 5;/);
  });
});

describe("freezing level", () => {
  it("GivenOneModelWithFreezingLevel_WhenDrawn_ThenItHasTheOnlyLineAndTheElevationIsDashed", () => {
    const html = group(field(), "Freezing level");
    expect(html.match(/<path class="line model-/g)).toHaveLength(1);
    expect(html).toContain('class="line model-gfs"');
    expect(html).toMatch(/<line class="freezing"/);
    expect(plain(html)).toContain("This point, 10,536 ft");
    expect(plain(html)).toContain("Above the dashed line, rain can reach this point");
    // Only GFS reads; the models without it are left out, not shown as 0.
    expect(plain(html)).toMatch(/GFS \d{1,2},\d00 ft/);
    expect(plain(html)).not.toContain("NBM");
  });

  it("GivenAnHourPastTheModelsRun_WhenRead_ThenTheReadingSaysSo", () => {
    const hourly = {
      ...view.hourly,
      models: view.hourly.models.map((m) => ({
        ...m,
        hours: m.hours.map((h, i) => (i >= 40 ? { ...h, freezingLevel: null } : h)),
      })),
    };
    const html = renderToStaticMarkup(
      <SnowField
        hourly={hourly}
        days={view.fieldDays}
        start={50}
        startDays={3}
        startClosed={[]}
        elevation={view.elevation}
      />,
    );
    expect(plain(group(html, "Freezing level"))).toContain("Past these models' range");
  });
});

describe("wind gusts", () => {
  it("GivenModelsWithGusts_WhenDrawn_ThenEachHasALineAndTheAiModelIsNamedAsHavingNone", () => {
    const html = group(field(), "Wind gusts");
    for (const key of ["nbm", "ecmwf", "gem", "gfs"]) {
      expect(html).toContain(`class="line model-${key}"`);
    }
    expect(html).not.toContain("line model-aifs");
    expect(html).toMatch(/<path class="line wind" d="M/);
    expect(html).toContain('class="arrow"');
    const text = plain(html);
    expect(text).toContain("AIFS sends no gusts, so it has no line.");
    expect(text).toContain("Arrows point the way the wind blows.");
    expect(text).toMatch(/From the [a-z]+\./);
    expect(text).not.toMatch(/AIFS \d/);
  });
});

describe("sky", () => {
  it("GivenThePageLoads_WhenNothingIsSaved_ThenTheSkyIsOpenAndSaysItsWord", () => {
    const html = renderToStaticMarkup(
      <SnowField hourly={view.hourly} days={view.fieldDays} start={SNOWY} startDays={3} />,
    );
    const sky = group(html, "Sky");
    expect(sky).toContain('aria-expanded="true"');
    expect(plain(sky)).toContain("Mostly cloudy");
    expect(sky).toContain('class="sky-cell"');
  });

  it("GivenTheSkyOpen_WhenDrawn_ThenThreeRowsOfCellsAndTheTextLineShow", () => {
    const html = group(field(), "Sky");
    expect(html).toContain('aria-expanded="true"');
    // Three days of 3-hour cells in each of three rows.
    expect(html.match(/<rect class="sky-cell"/g)).toHaveLength(3 * 24);
    for (const name of ["High", "Middle", "Low"]) expect(html).toContain(`>${name}</text>`);
    expect(plain(html)).toContain("Chance of precipitation 80%, humidity 95%, visibility 0.4 mi");
    expect(html).toContain('class="night"');
    expect(html).toContain('class="stake-line"');
  });

  it("GivenNoCloudValues_WhenDrawn_ThenNoCellIsDrawnAndTheReadingIsADash", () => {
    const blank = <T,>(values: T[]) => values.map(() => null);
    const hourly = {
      ...view.hourly,
      cloudLow: blank(view.hourly.cloudLow),
      cloudMid: blank(view.hourly.cloudMid),
      cloudHigh: blank(view.hourly.cloudHigh),
    };
    const html = renderToStaticMarkup(
      <SnowField hourly={hourly} days={view.fieldDays} start={SNOWY} startClosed={[]} />,
    );
    const sky = group(html, "Sky");
    expect(sky).not.toContain("sky-cell");
    expect(plain(sky)).toContain("no data");
  });
});

describe("a 360 px phone", () => {
  it("GivenEveryChartOpen_WhenDrawnAtPhoneWidth_ThenNoChartIsWiderThanThePlotOrItsWindow", () => {
    // Only a drawing in a track may be wider: its window cuts it off (globals.css).
    const html = field({ phone: true }).replace(
      /(?<=<div class="chart-track"[^>]*>)<svg.*?<\/svg>(?=<svg class="chart-edges"|<\/div>)/g,
      "",
    );
    expect(html).toContain('<div class="chart-window">');
    const widths = [...html.matchAll(/<svg [^>]*?\bwidth="([\d.]+)"/g)].map((m) => Number(m[1]));
    expect(widths.length).toBeGreaterThanOrEqual(6);
    expect(Math.max(...widths)).toBeLessThanOrEqual(328);
  });
});

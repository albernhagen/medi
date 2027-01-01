// The weather row (MEDI-427), drawn from the sample as the page draws it.

import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { PHONE_PLOT_WIDTH, SnowField } from "./charts";
import { sampleForecast } from "./sample";
import { isSnowyHour } from "./storm";
import { buildForecastView } from "./view";

const view = buildForecastView(sampleForecast(), new Date("2026-02-19T12:00:00Z"));
/** 11 AM Friday: snow in the sample. */
const SNOWY = 35;

const field = (hour = SNOWY) =>
  renderToStaticMarkup(
    <SnowField
      hourly={view.hourly}
      days={view.fieldDays}
      start={hour}
      nights={view.nights}
      startAsPhone={false}
      startDays={3}
      startClosed={[]}
      elevation={view.elevation}
    />,
  );

const plain = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replaceAll("&#x27;", "'");

/** The weather row, from its row to the next one. */
const weatherRow = (html: string) => {
  const at = html.indexOf('<div class="field-row row-weather');
  expect(at).toBeGreaterThan(0);
  return html.slice(at, html.indexOf('<div class="field-row', at + 1));
};

/** Each cell's accessible name and inside, in order. */
const cells = (row: string) =>
  [
    ...row.matchAll(
      /<g role="img" aria-label="([^"]*)" class="weather-cell"[^>]*>(.*?)<\/g>(?=<g role="img"|<g aria-hidden)/g,
    ),
  ].map((m) => ({ name: m[1]!, inside: m[2]! }));

describe("weather row", () => {
  it("GivenTheSample_WhenDrawn_ThenTheRowSitsAboveTheChartsWithOneCellPer3Hours", () => {
    const html = field();
    const row = weatherRow(html);
    expect(html.indexOf("row-weather")).toBeLessThan(html.indexOf(">Snow total<"));
    expect(html.indexOf("row-weather")).toBeGreaterThan(html.indexOf("field-sticky"));
    // Three days of 3-hour cells, as wide as the other charts, so it never scrolls sideways.
    expect(cells(row)).toHaveLength(24);
    expect(row).toContain(`<svg width="${PHONE_PLOT_WIDTH}"`);
    expect(row).toMatch(/class="grid midnight"/);
    expect(row).toMatch(/class="night"/);
    expect(row).toMatch(/class="stake-line"/);
  });

  it("GivenMoreThanHalfTheModelsWithSnowInAnHour_WhenDrawn_ThenThatCellShowsASnowSymbol", () => {
    const row = weatherRow(field());
    const consensus = view.hourly.models.filter((m) => m.inConsensus);
    const drawn = cells(row);
    let snowyCells = 0;
    drawn.forEach((cell, k) => {
      const hours = [k * 3, k * 3 + 1, k * 3 + 2];
      if (hours.some((i) => isSnowyHour(consensus, i))) {
        snowyCells += 1;
        expect(cell.name).toMatch(/: (Light snow|Snow|Heavy snow|Rain and snow)$/);
        // Snowflakes are drawn as crossing lines.
        expect(cell.inside).toContain("<line");
      }
    });
    expect(snowyCells).toBeGreaterThan(0);
  });

  it("GivenEachCell_WhenDrawn_ThenItsAccessibleNameSaysTheConditionInWords", () => {
    for (const cell of cells(weatherRow(field()))) {
      expect(cell.name).toMatch(
        /^[A-Z][a-z]{2} \d{1,2} [AP]M to \d{1,2} [AP]M: (Clear|Partly cloudy|Cloudy|Fog|Light snow|Snow|Heavy snow|Rain|Rain and snow|Thunder|No data)$/,
      );
    }
  });

  it("GivenTheStakeOnASnowyCell_WhenRead_ThenTheReadingSaysTheConditionAndTheChance", () => {
    const text = plain(weatherRow(field()));
    expect(text).toMatch(
      /^Weather and light(Light snow|Snow|Heavy snow|Rain and snow)Chance of precipitation \d+%/,
    );
  });
});

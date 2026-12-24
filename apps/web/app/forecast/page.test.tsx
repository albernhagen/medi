import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { DangerBlock } from "./avalanche";
import { HourlyCharts, SnowByDay } from "./charts";
import type { SnowDay } from "./forecast";
import ForecastPage, { metadata } from "./page";
import { AI_PLACEHOLDER, buildForecastView, formatTime, SAMPLE } from "./sample";

const html = renderToStaticMarkup(<ForecastPage />);
const text = html.split(/<[^>]*>/).join("");

describe("ForecastPage", () => {
  it("GivenTheSample_WhenRendered_ThenShowsEverySectionInPhoneOrder", () => {
    const headings = [...html.matchAll(/<h2 id="[^"]+">([^<]+)<\/h2>/g)].map((m) => m[1]);
    expect(headings).toEqual([
      "Snow by day",
      "Hourly, by model",
      "Avalanche danger",
      "Avalanche problems",
      "Forecast discussion",
      "Sources",
    ]);
    expect(html).toContain("<h1>Grand Mesa</h1>");
    expect(text).toContain("models disagree on how much");
    expect(metadata.title).toContain("sample");
  });

  it("GivenTheSample_WhenRendered_ThenShowsTheChartsAndDangerFromIt", () => {
    for (const title of ["Snow total", "Temperature", "Hourly snowfall water", "Wind and gusts"]) {
      expect(html).toContain(`<h3>${title}</h3>`);
    }
    expect(text).toContain("4 High, Above treeline");
    expect(text).toContain("3 Considerable, Below treeline");
    expect(text).toContain("The Avalanche Warning has been extended through Friday.");
    expect(html).toContain('href="https://avalanche.state.co.us/"');
    expect(html).toContain(
      'href="https://forecast.weather.gov/product.php?site=GJT&amp;issuedby=GJT&amp;product=AFD"',
    );
    expect(html).toContain('href="https://open-meteo.com/"');
  });

  it("GivenTheSample_WhenRendered_ThenShowsProblemsMessagesPlaceholderAndFooter", () => {
    expect(html).toContain("<h3>Persistent Slab</h3>");
    expect(html).toContain("<h3>Wind Slab</h3>");
    expect(text).toContain("Very likely. Size 1 to 2.");
    expect(text).toContain("The next round of snow starts near midnight tonight");
    expect(text).toContain(AI_PLACEHOLDER);
    expect(AI_PLACEHOLDER).toContain("placeholder");
    expect(text).toContain("Sample data");
    expect(text).toContain("Forecast elevation: 2,744 ft");
    expect(text).toContain("CC BY 4.0");
  });

  it("GivenTheSample_WhenRendered_ThenLoadsNothingFromAnotherSite", () => {
    // Only plain links may point elsewhere: no scripts, styles, images or frames.
    expect(html).not.toMatch(/<(script|link|img|iframe|source|video|audio)\b/);
    expect(html).not.toMatch(/\bsrc="/);
    expect(html).not.toMatch(/url\(https?:/);
  });

  it("GivenNamMissingAfterHour78_WhenRendered_ThenNoLineOrLabelShowsItAsZero", () => {
    expect(text).not.toMatch(/NAM 0/);
    // Named models are the only labelled lines; NAM sits in the shading only.
    expect(text).toMatch(/NBM \d+\.\d in/);
  });

  it("GivenAPhoneWidth_WhenRendered_ThenChartsFitTheColumnAndKeepLabelsAt13px", () => {
    const widths = [...html.matchAll(/<svg width="(\d+)"/g)].map((m) => Number(m[1]));
    expect(Math.max(...widths)).toBeLessThanOrEqual(328);
    expect(html).not.toMatch(/font-size/);
  });
});

describe("forecast parts", () => {
  it("GivenADayWithNoSnow_WhenRendered_ThenSaysNoSnowAndDrawsNoBar", () => {
    const day: SnowDay = {
      date: "2026-02-21",
      dayName: "Saturday",
      snow: { low: 0, middle: 0, high: 0 },
      byModel: [],
      highF: null,
      lowF: 12,
    };
    const out = renderToStaticMarkup(<SnowByDay days={[day]} />);
    expect(out).toContain("No snow");
    expect(out).not.toContain("<rect");
    expect(out).toContain("High no data");
    expect(out).toContain("Low 12°F");
  });

  it("GivenNoRating_WhenRendered_ThenShowsTheWordsWithoutADangerColour", () => {
    const out = renderToStaticMarkup(
      <DangerBlock
        rows={[{ band: "upper", bandName: "Above treeline", level: null, label: "No rating" }]}
      />,
    );
    expect(out).toContain("danger-none");
    expect(out).toContain("No rating");
    expect(out).not.toMatch(/danger-[1-5]/);
  });

  it("GivenModelsWithNoData_WhenChartsRender_ThenSaysNoDataInsteadOfZero", () => {
    const view = buildForecastView(SAMPLE);
    const empty = {
      ...view.hourly,
      models: view.hourly.models.map((m) => ({
        ...m,
        snowTotal: m.snowTotal.map(() => null),
      })),
    };
    const out = renderToStaticMarkup(<HourlyCharts hourly={empty} />);
    expect(out).toContain("NBM no data");
  });

  it("GivenNoModelHasAnyValue_WhenChartsRender_ThenSaysNoDataAndDrawsNoBrokenShapes", () => {
    const { hourly } = buildForecastView(SAMPLE);
    const blank = <T,>(values: T[]) => values.map(() => null);
    const out = renderToStaticMarkup(
      <HourlyCharts
        hourly={{
          times: hourly.times,
          models: hourly.models.map((m) => ({
            ...m,
            snowTotal: blank(m.snowTotal),
            hours: m.hours.map((h) => ({ ...h, temperature: null })),
          })),
          snowTotal: blank(hourly.snowTotal),
          temperature: blank(hourly.temperature),
          snowWater: blank(hourly.snowWater),
          rainWater: blank(hourly.rainWater),
          wind: blank(hourly.wind),
          gust: blank(hourly.gust),
          direction: blank(hourly.direction),
        }}
      />,
    );
    expect(out.match(/No data from any model\./g)).toHaveLength(2);
    expect(out).not.toMatch(/NaN|Infinity/);
  });

  it("GivenADayNoModelCovers_WhenRendered_ThenSaysNoDataNotNoSnow", () => {
    const day: SnowDay = {
      date: "2026-02-23",
      dayName: "Monday",
      snow: null,
      byModel: [],
      highF: null,
      lowF: null,
    };
    const out = renderToStaticMarkup(<SnowByDay days={[day]} />);
    expect(out).toContain("No data");
    expect(out).not.toContain("No snow");
  });

  it("GivenTheHiddenTable_WhenRendered_ThenAWrapperHidesItSoItCannotWidenThePage", () => {
    expect(html).toContain('<div class="visually-hidden"><table>');
    expect(html).not.toMatch(/<table[^>]*visually-hidden/);
  });

  it("GivenAnIsoTime_WhenFormatted_ThenReadsInColoradoTime", () => {
    expect(formatTime("2026-02-19T23:30:00+00:00")).toBe("Thu, Feb 19, 4:30 PM MST");
  });
});

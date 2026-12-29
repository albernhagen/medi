// The snow field's probability view (MEDI-91): the switch, the bands, the readings, the chances
// table and what shows when the probabilities don't load.
import { readFileSync } from "node:fs";
import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { prerender } from "react-dom/static";
import { describe, expect, it } from "vitest";
import { SnowField, type ChartView, type ProbabilityPanel } from "./charts";
import { ForecastScreen, probabilityPanel } from "./forecast-screen";
import type { ProbabilityResult } from "./probabilities";
import { sampleForecast, sampleProbabilities } from "./sample";
import { buildForecastView } from "./view";

const forecast = sampleForecast();
const NOW = new Date("2026-02-20T00:30:00Z");
const input = { latitude: "39.11539", longitude: "-107.65840" };
const view = buildForecastView(forecast, NOW);
const ready = probabilityPanel(
  { ok: true, probabilities: sampleProbabilities(forecast) },
  view.hourly.times,
);
const plain = (html: string) => html.split(/<[^>]*>/).join("");

const field = (
  panel: ProbabilityPanel | undefined,
  startView: ChartView = "models",
  phone = true,
) =>
  renderToStaticMarkup(
    <SnowField
      hourly={view.hourly}
      days={view.fieldDays}
      start={35}
      startAsPhone={phone}
      probabilities={panel}
      startView={startView}
    />,
  );

/** The markup of one row, from its heading to the next row's. */
const row = (html: string, heading: string) => {
  const start = html.indexOf(`>${heading}<`);
  const end = html.indexOf('<div class="field-row', start);
  return html.slice(start, end < 0 ? undefined : end);
};

const streamed = async (node: ReactNode) => {
  const { prelude } = await prerender(node);
  return new Response(prelude).text();
};

describe("probability view", () => {
  it("GivenReadyProbabilities_WhenProbabilityIsPicked_ThenSnowPrecipitationAndGustsDrawBothBandsAndTheMedian", () => {
    expect(ready.status).toBe("ready");
    const html = field(ready, "probability");
    for (const heading of ["Snow total", "Precipitation total", "Gusts"]) {
      const marks = ['class="band-outer"', 'class="band-inner"', 'class="band-middle"'].map(
        (mark) => row(html, heading).indexOf(mark),
      );
      expect(marks.every((at) => at >= 0)).toBe(true);
      expect([...marks].sort((a, b) => a - b)).toEqual(marks);
      expect(row(html, heading)).not.toContain('class="range"');
      expect(row(html, heading)).not.toContain('class="line model-');
    }
    // Temperature and snow depth have no probabilities, so they keep the models.
    expect(row(html, "Temperature")).toContain('class="line model-nbm"');
    expect(html.indexOf(">Snow total<")).toBeLessThan(html.indexOf(">Snow depth<"));
    expect(html.indexOf(">Snow depth<")).toBeLessThan(html.indexOf(">Temperature<"));
    expect(row(html, "Snow depth")).toContain('class="line model-ecmwf"');
    expect(row(html, "Snow depth")).not.toContain('class="band-outer"');
    expect(html).toContain('aria-label="Bands"');
    // The model key stays, since temperature and snow depth still draw lines, but says nothing
    // about the models' shading, which the banded charts don't draw.
    expect(html).toContain('aria-label="Models"');
    expect(plain(html)).not.toContain("Shading: lowest to highest");
    expect(plain(html)).toContain("10th to 90th percentile");
    expect(plain(html)).toContain("25th to 75th percentile");
  });

  it("GivenTheStake_WhenProbabilityIsPicked_ThenReadsThePercentilesAtItsHourInWords", () => {
    const band = ready.status === "ready" ? ready.view.snowTotal[35]! : null;
    const words = (v: number) => v.toFixed(1);
    const text = plain(field(ready, "probability", false));
    expect(text).toContain(`Likely ${words(band!.innerLow)} to ${words(band!.innerHigh)} in`);
    expect(text).toContain(`Possible ${words(band!.outerLow)} to ${words(band!.outerHigh)} in`);
    expect(text).toContain(`median ${words(band!.middle)} in. 82 members.`);
    // The card beside the stake says the same.
    const card = field(ready, "probability", false).split('<div class="stake-card"')[1]!;
    expect(plain(card)).toContain("Fri Feb 20, 11 AMLikely");
  });

  it("GivenModelsIsPicked_WhenDrawn_ThenTheChartsAreAsTheyWereWithNoBands", () => {
    const withSwitch = field(ready, "models");
    const without = field(undefined);
    expect(withSwitch).not.toContain("band-");
    expect(withSwitch.slice(withSwitch.indexOf('<div class="field-row'))).toBe(
      without.slice(without.indexOf('<div class="field-row')),
    );
    expect(without).not.toContain("view-switch");
  });

  it("GivenReadyProbabilities_WhenProbabilityIsPicked_ThenTheWindRowReadsTheGustBandsAndSaysGusts", () => {
    const html = field(ready, "probability", false);
    const gusts = plain(row(html, "Gusts"));
    const band = ready.status === "ready" ? ready.view.gust[35]! : null;
    expect(gusts).toContain(
      `Likely ${Math.round(band!.innerLow)} to ${Math.round(band!.innerHigh)} mph`,
    );
    expect(gusts).toContain("Only the GFS and ECMWF ensembles send gusts.");
    expect(html).not.toContain(">Wind and gusts<");
    expect(html).not.toContain(">Wind<");
  });

  it("Given14DaysOfChances_WhenProbabilityIsPicked_ThenTheTableListsEachDayInFiveColumns", () => {
    const p = structuredClone(sampleProbabilities(forecast));
    const first = new Date(`${p.dates[0]}T12:00:00Z`);
    const dates = Array.from({ length: 14 }, (_, d) =>
      new Date(first.getTime() + d * 86_400_000).toISOString().slice(0, 10),
    );
    const day = p.combined.daily[0]!;
    p.combined.daily = dates.map((date) => ({ ...day, date }));
    const panel = probabilityPanel({ ok: true, probabilities: p }, view.hourly.times);
    const html = field(panel, "probability");
    const table = html.slice(html.indexOf('<table class="chance-table"'), html.indexOf("</table>"));
    expect(table.match(/<tr>/g)).toHaveLength(15); // the heading row and 14 days
    // A weekday comes twice in 14 days, so each row's heading has its own date.
    const headings = [...table.matchAll(/<th scope="row">(.*?)<\/th>/g)].map((m) => m[1]);
    expect(new Set(headings).size).toBe(14);
    expect(table.match(/<th scope="col">/g)).toHaveLength(5);
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(css).toMatch(/\.chance-table \{\s*width: 100%;/);
  });

  it("GivenTheSwitch_WhenRendered_ThenItIsALabelledRadioGroupThatSaysTheChosenView", () => {
    const html = field(ready, "probability");
    expect(html).toMatch(/<fieldset class="view-switch"><legend class="row-heading">Chart view</);
    expect(html.match(/type="radio"/g)).toHaveLength(2);
    expect(html).toMatch(/<input type="radio"[^>]*checked=""[^>]*value="probability"/);
    expect(html).toMatch(/role="status">Showing ensemble percentile bands/);
    expect(field(ready, "models")).toMatch(/role="status">Showing every model&#x27;s line/);
  });

  it("GivenTheChances_WhenProbabilityIsPicked_ThenListsEachDay1612InchesWithMembersAndModels", () => {
    const html = field(ready, "probability");
    const table = html.slice(html.indexOf('<table class="chance-table"'));
    const text = plain(table);
    expect(text).toContain("from 82 members of the GFS ensemble and ECMWF ensemble");
    expect(text).toContain("At least 1 inAt least 6 inAt least 12 inMembers");
    expect(text).toContain("Thu Feb 1981%35%&lt;1%under 1%82");
    // The last day isn't covered: dashes heard as "no data", and no members.
    expect(text).toContain("Mon Feb 23—no data—no data—no data0");
    expect(plain(html)).toContain("about 25 km across, so they can miss local mountain effects");
    expect(field(ready, "models")).not.toContain("chance-table");
  });

  it("GivenProbabilitiesFailed_WhenDrawn_ThenSaysSoAndTheModelsViewStillShows", () => {
    for (const result of [
      { ok: false, failure: "unavailable" },
      { ok: false, failure: "daily_limit" },
      null,
    ] as (ProbabilityResult | null)[]) {
      const panel = probabilityPanel(result, view.hourly.times);
      const html = field(panel, "probability");
      expect(plain(html)).toContain("The models view still works.");
      expect(html).toMatch(/<input type="radio"[^>]*disabled=""[^>]*value="probability"/);
      expect(html).toContain('class="line model-nbm"');
      expect(html).not.toContain("band-");
    }
  });

  it("GivenProbabilitiesForOtherHours_WhenPaired_ThenSaysTheyDidntLineUp", () => {
    const p = sampleProbabilities(forecast);
    const panel = probabilityPanel(
      { ok: true, probabilities: { ...p, times: p.times.slice(1) } },
      view.hourly.times,
    );
    expect(panel).toMatchObject({ status: "failed" });
    expect(plain(field(panel))).toContain("didn&#x27;t line up");
  });

  it("GivenThePageIsWaiting_WhenItFirstRenders_ThenTheModelsViewShowsAndProbabilityIsLoading", async () => {
    const screen = (probabilities: Promise<ProbabilityResult | null>) => (
      <ForecastScreen
        state={{ status: "ready", input, forecast }}
        now={NOW}
        probabilities={probabilities}
      />
    );
    const first = renderToStaticMarkup(screen(new Promise(() => {})));
    expect(plain(first)).toContain("Loading the probabilities.");
    expect(first).toContain('class="line model-nbm"');

    // Once the answer is in, the stream still holds one field and not a second one that would
    // replace it and reset the stake. The browser hands that field the answer.
    for (const answer of [
      Promise.resolve({ ok: false, failure: "unavailable" } as const),
      Promise.reject(new Error("lost")),
    ]) {
      const page = await streamed(screen(answer));
      expect(page.split('class="view-switch"')).toHaveLength(2);
      expect(page).toContain("<h1>Grand Mesa</h1>");
    }
  });

  it("GivenA360PxScreen_WhenProbabilityShows_ThenChartsFitAndTheTableStaysInsideTheColumn", () => {
    const html = field(ready, "probability");
    const widths = [...html.matchAll(/<svg width="(\d+)"/g)].map((m) => Number(m[1]));
    expect(Math.max(...widths)).toBeLessThanOrEqual(328);
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(css).toMatch(/\.chance-table \{\s*width: 100%;/);
    expect(css).toMatch(/\.view-switch \{[^}]*min-width: 0;/);
  });

  it("GivenTheBandColours_WhenChecked_ThenEachMeets3To1OnTheFieldInLightAndDark", () => {
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    const token = (name: string) => new RegExp(`--${name}: (#[0-9a-f]{6});`).exec(css)![1]!;
    const luminance = (hex: string) => {
      const [r, g, b] = [1, 3, 5].map((i) => {
        const v = parseInt(hex.slice(i, i + 2), 16) / 255;
        return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
      });
      return 0.2126 * r! + 0.7152 * g! + 0.0722 * b!;
    };
    const contrast = (a: string, b: string) => {
      const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
      return (hi! + 0.05) / (lo! + 0.05);
    };
    for (const field of ["#17181b", "#1f2124"]) {
      expect(contrast(token("band-outer"), field)).toBeGreaterThanOrEqual(3);
      expect(contrast(token("band-inner"), field)).toBeGreaterThanOrEqual(3);
    }
    expect(contrast(token("band-middle"), token("band-inner"))).toBeGreaterThanOrEqual(3);
    expect(contrast(token("band-middle"), token("band-outer"))).toBeGreaterThanOrEqual(3);
  });
});

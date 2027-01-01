// The snow field's likely range and model lines on one chart (MEDI-91, MEDI-300): the two layer
// checkboxes, the choice of model family, the key, the chance rows and what shows when the chances don't
// load.
import { readFileSync } from "node:fs";
import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { prerender } from "react-dom/static";
import { describe, expect, it, vi } from "vitest";
import type { ChartChoices } from "../../lib/chart-choices";
import { SnowField } from "./charts";
import { probabilityPanel, type ProbabilityPanel } from "./probability-panel";
import { ForecastScreen } from "./forecast-screen";
import type { ChartId } from "./hour-by-hour";
import { pickEnsemble, type ApiProbabilities, type ProbabilityResult } from "./probabilities";
import { sampleForecast, sampleProbabilities } from "./sample";
import { dayCells } from "./stake";
import { buildForecastView } from "./view";

// The area page's header and sub nav read the app router, which only Next.js mounts.
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {}, replace: () => {} }),
}));

const forecast = sampleForecast();
const NOW = new Date("2026-02-20T00:30:00Z");
const input = { latitude: "39.11539", longitude: "-107.65840" };
const view = buildForecastView(forecast, NOW);
const ready = probabilityPanel(
  { ok: true, probabilities: sampleProbabilities(forecast) },
  view.hourly.times,
);
const readyView = ready.status === "ready" ? ready.view : null;
const plain = (html: string) => html.split(/<[^>]*>/).join("");
/** What a sighted reader sees: the text without the words only screen readers get. */
const visible = (html: string) =>
  html
    .replace(/<span class="visually-hidden">[^<]*<\/span>/g, "")
    .split(/<[^>]*>/)
    .join("");

const field = (
  panel: ProbabilityPanel | undefined,
  choices: Partial<ChartChoices> = {},
  phone = true,
  width?: number,
) =>
  renderToStaticMarkup(
    <SnowField
      startWidth={width}
      startClosed={[]}
      hourly={view.hourly}
      days={view.fieldDays}
      start={35}
      startAsPhone={phone}
      startDays={7}
      probabilities={panel}
      startChoices={choices}
    />,
  );

/** The markup of one row, from its heading to the next row's. */
const row = (html: string, heading: string) => {
  const start = html.indexOf(`>${heading}<`);
  const end = html.indexOf('<div class="field-row', start);
  return html.slice(start, end < 0 ? undefined : end);
};

/** Each chart's size, in order: what must not change when a layer is switched. */
const layout = (html: string) =>
  [...html.matchAll(/<svg width="(\d+)" height="(\d+)"/g)].map((m) => `${m[1]}x${m[2]}`);

const headings = (html: string) =>
  [...html.matchAll(/<h3 class="row-heading">([^<]*)</g)].map((m) => m[1]);

const streamed = async (node: ReactNode) => {
  const { prelude } = await prerender(node);
  return new Response(prelude).text();
};

describe("the likely range and model lines", () => {
  it("GivenNoSavedChoice_WhenTheFieldOpens_ThenTheSnowTotalShowsBandsBehindTheModelLines", () => {
    expect(ready.status).toBe("ready");
    const html = field(ready);
    const snow = row(html, "Snow total");
    const chart = snow.slice(snow.indexOf('<div class="plot'));
    const marks = [
      'class="band-outer"',
      'class="band-inner"',
      'class="band-middle"',
      'class="line model-',
    ].map((mark) => chart.indexOf(mark));
    expect(marks.every((at) => at >= 0)).toBe(true);
    // Drawn in this order, so the lines sit on top of the bands.
    expect([...marks].sort((a, b) => a - b)).toEqual(marks);
    // Bands and the models' shading never share a chart.
    expect(snow).not.toContain('class="range"');
    expect(snow).not.toContain('class="solid"');
    // The gusts have bands too; the precipitation row stays bars.
    expect(row(html, "Wind gusts")).toContain('class="band-outer"');
    expect(row(html, "Snowfall per 6 hours")).not.toContain("band-");
    expect(html).toMatch(/type="checkbox" checked=""[^>]*\/>Model lines/);
    expect(html).toMatch(/type="checkbox"[^>]*checked=""\/>Show the likely range/);
    expect(html).not.toContain("view-switch");
    expect(plain(html)).not.toContain("Chart view");
  });

  it("GivenTheEnsembleSelect_WhenRendered_ThenAllFamiliesIsFirstAndChosenThenEachWithItsRuns", () => {
    const html = field(ready);
    const options = [...html.matchAll(/<option value="([^"]*)"[^>]*>([^<]*)</g)].map((m) => [
      m[1],
      m[2],
    ]);
    expect(options).toEqual([
      ["combined", "All model families"],
      ["GfsEnsemble", "GFS, 31 runs"],
      ["EcmwfEnsemble", "ECMWF, 51 runs"],
    ]);
    expect(html).toMatch(/<option value="combined" selected="">/);
    expect(html).toMatch(/role="status">From all model families, 82 runs\.</);
    expect(html).toMatch(/<label for="([^"]+)">Likely range based on<\/label><select id="\1"/);
  });

  it("GivenTheKey_WhenBandsAreReady_ThenItNamesBothBandsTheMiddleAndTheModelLinesBesideTheirSamples", () => {
    const html = field(ready);
    const key = html.slice(html.indexOf('aria-label="Key to the likely range"'));
    const items = key.slice(0, key.indexOf("</ul>")).split("<li>").slice(1);
    expect(items.map((item) => plain(item))).toEqual([
      "Most likely: half of the runs land here",
      "Possible: 8 in 10 runs",
      "Middle run",
      "Each model&#x27;s main forecast",
    ]);
    // Each name sits by the mark the charts draw: the inner band is the 25th to the 75th.
    for (const [i, mark] of ["band-inner", "band-outer", "band-middle", "line-sample"].entries()) {
      expect(items[i]).toMatch(new RegExp(`^<(span|svg) class="(swatch )?${mark}"`));
    }
  });

  it("GivenEachLayerSwitchedOff_WhenDrawn_ThenThatLayerLeavesEveryChartAndTheLayoutStays", () => {
    const both = field(ready);
    const noLines = field(ready, { lines: false });
    const noBands = field(ready, { bands: false });
    const neither = field(ready, { lines: false, bands: false });
    for (const html of [noLines, noBands, neither]) {
      expect(layout(html)).toEqual(layout(both));
      expect(headings(html)).toEqual(headings(both));
    }
    for (const html of [noLines, neither]) {
      for (const heading of ["Snow total", "Snow depth", "Temperature"]) {
        expect(row(html, heading)).not.toContain('class="line model-');
        expect(row(html, heading)).not.toContain('class="range"');
      }
      expect(plain(row(html, "Temperature"))).toContain("Model lines are off.");
    }
    expect(row(noLines, "Snow total")).toContain('class="band-outer"');
    for (const html of [noBands, neither]) {
      expect(row(html, "Snow total")).not.toContain("band-");
      expect(row(html, "Wind gusts")).not.toContain("band-");
    }
    // With the bands off, the snow total is the models' chart as before: shading and middle line.
    expect(row(noBands, "Snow total")).toContain('class="range"');
    expect(row(noBands, "Snow total")).toContain('class="middle"');
  });

  it("GivenTheStake_WhenBandsAreOn_ThenReadsTheLikelyRangeAndWithLinesOnTheModelRange", () => {
    const band = readyView!.ensembles[0]!.snowTotal[35]!;
    const f = (v: number) => v.toFixed(1);
    const likely = `Most likely ${f(band.innerLow)}–${f(band.innerHigh)}″`;
    const both = visible(row(field(ready, {}, false), "Snow total"));
    expect(plain(row(field(ready, {}, false), "Snow total"))).toContain(
      `${f(band.innerLow)} to ${f(band.innerHigh)} inches`,
    );
    expect(both).toContain(likely);
    expect(both).toMatch(/Models say \d/);
    const bandsOnly = visible(row(field(ready, { lines: false }, false), "Snow total"));
    expect(bandsOnly).toContain(likely);
    expect(bandsOnly).not.toContain("Models say");
    const linesOnly = plain(row(field(ready, { bands: false }, false), "Snow total"));
    expect(linesOnly).not.toMatch(/most likely/i);
    expect(linesOnly).toContain("(dotted)");
    // The card beside the stake says the same.
    const card = field(ready, {}, false, 936).split('<div class="stake-card"')[1]!;
    expect(visible(card)).toContain(likely);
  });

  it("GivenOneEnsembleChosen_WhenDrawn_ThenTheBandsAndChanceRowsAreItsAloneAndItIsNamed", () => {
    const p = structuredClone(sampleProbabilities(forecast));
    p.models[0]!.hourly.snowTotal = p.models[0]!.hourly.snowTotal.map((s) =>
      s ? { ...s, p25: 0.4, p75: 0.6 } : null,
    );
    p.models[0]!.daily[0]!.snow[0]!.chance = 12;
    const panel = probabilityPanel({ ok: true, probabilities: p }, view.hourly.times);
    const html = field(panel, { ensemble: "GfsEnsemble" }, false);
    expect(html).toMatch(/<option value="GfsEnsemble" selected="">/);
    expect(html).toMatch(/role="status">From GFS, 31 runs\.</);
    expect(visible(row(html, "Snow total"))).toContain("Most likely 0.4–0.6″");
    const chances = plain(html.slice(html.indexOf('class="chance-rows"')));
    expect(chances).toContain("Thu Feb 19: 12%");
    expect(plain(row(html, "Chance of snow by day"))).toContain("From GFS.");
  });

  it("GivenChancesFromAnotherTime_WhenOverAnHourApart_ThenTheirOwnTimeShows", () => {
    // The sample forecast is from 5:00 PM MST.
    const from = (fetchedAt: string) => {
      const probabilities = { ...sampleProbabilities(forecast), fetchedAt };
      const zone = view.timeZone;
      return plain(
        field(
          probabilityPanel({ ok: true, probabilities }, view.hourly.times, view.forecastAt, zone),
        ),
      );
    };
    expect(from("2026-02-19T21:00:00Z")).toContain("Chances from Thu, Feb 19, 2:00 PM MST");
    expect(from("2026-02-19T23:30:00Z")).not.toContain("Chances from");
  });

  it("GivenTheChances_WhenReady_ThenThreeRowsOf1612InchesHaveACellPerDayAlignedWithTheDayBand", () => {
    const html = field(ready);
    const rows = html.slice(html.indexOf('class="chance-rows"'));
    const labels = [...rows.matchAll(/<p class="chance-label">(.*?)<\/p>/g)].map((m) =>
      visible(m[1]!),
    );
    expect(labels).toEqual(["1″ or more", "6″ or more", "12″ or more"]);
    expect(rows).toContain('aria-label="Chance of 1 inch or more"');
    // The chance rows sit right under the stake row with its day band.
    expect(html.indexOf('class="day-band"')).toBeLessThan(html.indexOf('class="chance-rows"'));
    expect(html.indexOf('class="chance-rows"')).toBeLessThan(html.indexOf(">Snow total<"));
    const basis = (part: string) => [...part.matchAll(/flex-basis:([^"]*)"/g)].map((m) => m[1]);
    const band = html.slice(html.indexOf('class="day-band"'), html.indexOf("</ol>"));
    const firstRow = rows.slice(0, rows.indexOf("</ol>"));
    expect(basis(firstRow)).toEqual(basis(band));
    expect(basis(firstRow)).toHaveLength(dayCells(view.hourly.times).length);
    const text = plain(rows);
    expect(text).toContain("Thu Feb 19: 81%");
    expect(text).toContain("&lt;1%under 1%");
    // A day the ensembles don't cover fully shows a dash, heard as "no data", and no bar.
    const last = dayCells(view.hourly.times).at(-1)!.date;
    const lastDay = readyView!.ensembles[0]!.days.find((d) => d.date === last);
    if (!lastDay || lastDay.chances[0] === null) expect(text).toContain("—no data");
    expect(rows).toContain('class="chance-bar"');
    expect(rows).not.toMatch(/danger/);
    expect(plain(html)).toContain("about 25 km across, so they can miss local mountain effects");
  });

  it("GivenChances_WhenDrawn_ThenTheHelpSaysTheMembersAreAnchoredToTheirParentModel", () => {
    const html = field(ready);
    expect(plain(html)).toContain("anchored to their parent model");
  });

  it("GivenTheChancesFailed_WhenDrawn_ThenTheLinesShowAndTheBandControlsAreOffWithAMessage", () => {
    for (const result of [
      { ok: false, failure: "unavailable" },
      { ok: false, failure: "daily_limit" },
      null,
    ] as (ProbabilityResult | null)[]) {
      const panel = probabilityPanel(result, view.hourly.times);
      const html = field(panel);
      expect(plain(html)).toContain("The model lines still show.");
      expect(html).toMatch(/type="checkbox"[^>]*disabled=""[^>]*\/>Show the likely range/);
      expect(html).toMatch(/<select[^>]*disabled=""/);
      expect(html).toMatch(/type="checkbox" checked=""[^>]*\/>Model lines/);
      expect(html).toContain('class="line model-nbm"');
      expect(html).not.toContain('band-outer"');
      expect(html).not.toContain("chance-rows");
      expect(layout(html)).toEqual(layout(field(ready)));
    }
  });

  it("GivenProbabilitiesForOtherHours_WhenPaired_ThenSaysTheyDidntLineUp", () => {
    const p = sampleProbabilities(forecast);
    const panel = probabilityPanel(
      { ok: true, probabilities: { ...p, times: p.times.slice(1) } },
      view.hourly.times,
    );
    expect(panel).toMatchObject({ status: "failed" });
    expect(plain(field(panel))).toContain("It starts at another hour than this forecast.");
  });

  it("GivenNoPanel_WhenDrawn_ThenThereAreNoLayerControlsAndTheLinesShowWhateverWasSaved", () => {
    const html = field(undefined, { lines: false });
    expect(html).not.toContain("layer-controls");
    expect(row(html, "Snow total")).toContain('class="line model-nbm"');
  });

  it("GivenAnEnsembleWithNoGusts_WhenChosen_ThenTheGustRowHasNoBandsAndSaysWhy", () => {
    const p = structuredClone(sampleProbabilities(forecast));
    p.models[1]!.hourly.gust = p.models[1]!.hourly.gust.map(() => null);
    const panel = probabilityPanel({ ok: true, probabilities: p }, view.hourly.times);
    const html = field(panel, { ensemble: "EcmwfEnsemble" });
    expect(row(html, "Wind gusts")).not.toContain("band-");
    expect(row(html, "Wind gusts")).toContain('class="line model-');
    expect(plain(row(html, "Wind gusts"))).toContain(
      "ECMWF sends no gusts, so this row has no likely range.",
    );
    expect(row(html, "Snow total")).toContain('class="band-outer"');
    expect(layout(html)).toEqual(layout(field(ready)));
  });

  it("GivenTemperatureBands_WhenOn_ThenTheySitBehindTheLinesInPlaceOfTheShading", () => {
    const band = readyView!.ensembles[0]!.temperature[35]!;
    const likely = `Most likely ${Math.round(band.innerLow)} to ${Math.round(band.innerHigh)}°F`;
    const html = field(ready, {}, false, 936);
    const temperature = row(html, "Temperature");
    const chart = temperature.slice(temperature.indexOf('<div class="plot'));
    const marks = [
      'class="band-outer"',
      'class="band-inner"',
      'class="band-middle"',
      'class="freezing rim"',
      'class="freezing"',
      'class="feels-like rim"',
      'class="feels-like"',
      'class="line model-',
    ].map((mark) => chart.indexOf(mark));
    expect(marks.every((at) => at >= 0)).toBe(true);
    expect([...marks].sort((a, b) => a - b)).toEqual(marks);
    expect(temperature).not.toContain('class="range"');
    // The reading column and the stake's card say the likely range beside the models' own.
    expect(visible(temperature).split(likely)).toHaveLength(3);
    expect(visible(temperature)).toMatch(/Models say \d/);
    const bandsOnly = row(field(ready, { lines: false }, false, 936), "Temperature");
    expect(bandsOnly).toContain('class="band-outer"');
    expect(bandsOnly).toContain('class="dot band-dot"');
    expect(visible(bandsOnly).split(likely)).toHaveLength(3);
  });

  it("GivenTheBandsSwitchedOff_WhenDrawn_ThenTheTemperatureChartIsTheModelsOwnOnTheSameScale", () => {
    const on = row(field(ready), "Temperature");
    const off = row(field(ready, { bands: false }), "Temperature");
    expect(off).not.toContain("band-");
    expect(off).not.toContain(" rim");
    expect(off).toContain('class="range"');
    expect(plain(off)).not.toMatch(/most likely/i);
    // The same model line in the same place: the scale did not move.
    const line = (html: string) => /class="line model-nbm" d="([^"]+)"/.exec(html)![1];
    expect(line(off)).toBe(line(on));
  });

  it("GivenABandColderThanEveryModel_WhenDrawn_ThenTheTemperatureScaleTakesItIn", () => {
    const p = structuredClone(sampleProbabilities(forecast));
    p.combined.hourly.temperature = p.combined.hourly.temperature!.map(
      (s) => s && { ...s, p10: -38 },
    );
    const panel = probabilityPanel({ ok: true, probabilities: p }, view.hourly.times);
    const temperature = row(field(panel), "Temperature");
    const outer = /class="band-outer" d="([^"]+)"/.exec(temperature)![1]!;
    const heights = [...outer.matchAll(/,(-?[\d.]+)/g)].map((m) => Number(m[1]));
    expect(Math.max(...heights)).toBeLessThanOrEqual(128);
    expect(Math.min(...heights)).toBeGreaterThanOrEqual(0);
  });

  it("GivenAnEnsembleWithNoTemperature_WhenChosen_ThenTheRowHasNoBandsAndSaysWhy", () => {
    const p = structuredClone(sampleProbabilities(forecast));
    p.models[1]!.hourly.temperature = p.models[1]!.hourly.temperature!.map(() => null);
    const panel = probabilityPanel({ ok: true, probabilities: p }, view.hourly.times);
    const temperature = row(field(panel, { ensemble: "EcmwfEnsemble" }), "Temperature");
    expect(temperature).not.toContain("band-");
    expect(temperature).toContain('class="range"');
    expect(plain(temperature)).toContain(
      "ECMWF sends no temperature, so this row has no likely range.",
    );
    expect(plain(row(field(panel), "Temperature"))).toContain(
      "The likely temperatures come from GFS only.",
    );
    expect(plain(row(field(panel, { bands: false }), "Temperature"))).not.toContain("come from");
  });

  it("GivenThePageIsWaiting_WhenItFirstRenders_ThenTheLinesShowAndTheBandsAreLoading", async () => {
    const screen = (probabilities: Promise<ProbabilityResult | null>) => (
      <ForecastScreen
        shown="charts"
        state={{ status: "ready", input, forecast }}
        now={NOW}
        probabilities={probabilities}
      />
    );
    const first = renderToStaticMarkup(screen(new Promise(() => {})));
    expect(plain(first)).toContain("Loading the likely range.");
    expect(first).toContain('class="line model-nbm"');
    expect(first).toMatch(/type="checkbox"[^>]*disabled=""[^>]*\/>Show the likely range/);

    // Once the answer is in, the stream still holds one field and not a second one that would
    // replace it and reset the stake. The browser hands that field the answer.
    for (const answer of [
      Promise.resolve({ ok: false, failure: "unavailable" } as const),
      Promise.reject(new Error("lost")),
    ]) {
      const page = await streamed(screen(answer));
      expect(page.split('class="layer-controls"')).toHaveLength(2);
      expect(page).toContain("<h1>Grand Mesa</h1>");
    }
  });

  it("GivenFourteenDays_WhenTheChanceRowsAreDrawn_ThenCellsDropThePercentSignAndTheNoteSaysSo", () => {
    // At 14 days a 360 px phone gives each day about 23 px, too narrow for "100%".
    const p = structuredClone(sampleProbabilities(forecast));
    p.models[0]!.daily[0]!.snow[0]!.chance = 100;
    const panel = probabilityPanel({ ok: true, probabilities: p }, view.hourly.times);
    const draw = (days: 7 | 14) =>
      renderToStaticMarkup(
        <SnowField
          hourly={view.hourly}
          days={view.fieldDays}
          start={35}
          startAsPhone
          startDays={days}
          probabilities={panel}
          startChoices={{ ensemble: "GfsEnsemble" }}
        />,
      );
    const wide = draw(14);
    // The chance rows alone: the charts below, such as the sky's humidity, write percents too.
    const chances = (html: string) =>
      html.slice(
        html.indexOf('class="chance-rows"'),
        html.indexOf('<div class="field-row', html.indexOf('class="chance-rows"')),
      );
    const rows = chances(wide);
    expect(rows).toContain('class="chance-cells short"');
    expect(rows).toContain('<span aria-hidden="true">100</span>');
    expect(visible(rows)).not.toContain("%");
    // A screen reader still hears the whole value.
    expect(plain(rows)).toContain("100%");
    expect(plain(row(wide, "Chance of snow by day"))).toContain("The numbers are percent.");
    const week = draw(7);
    expect(week).not.toContain('class="chance-cells short"');
    expect(visible(chances(week))).toContain("100%");
    expect(week).not.toContain("The numbers are percent.");
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(css).toMatch(/\.chance-cells\.short li \{[^}]*padding: 0;/);
  });

  it("GivenA360PxScreen_WhenBandsShow_ThenChartsAndChanceRowsFitInLightAndDark", () => {
    const html = field(ready);
    const widths = [...html.matchAll(/<svg width="(\d+)"/g)].map((m) => Number(m[1]));
    expect(Math.max(...widths)).toBeLessThanOrEqual(328);
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    // The controls wrap, the select can shrink, and each day's cell clips rather than widens.
    expect(css).toMatch(/\.layer-controls \{[^}]*flex-wrap: wrap;/);
    expect(css).toMatch(/\.ensemble-select \{[^}]*max-width: 100%;/);
    expect(css).toMatch(/\.chance-cells li \{[^}]*min-width: 0;[^}]*overflow: hidden;/);
    // The chance rows use the field's own colours, which are the same in both themes.
    const rules = css.slice(css.indexOf(".chance-rows {"), css.indexOf("/* end chance rows */"));
    expect(rules).toContain("var(--on-field)");
    expect(rules).not.toMatch(/#[0-9a-f]{3,6}\b|danger/);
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

  it("GivenTheChosenEnsembleIsGone_WhenTheSavedChoiceIsRestored_ThenAllTogetherShows", () => {
    expect(pickEnsemble(readyView!, "Gone").id).toBe("combined");
    expect(field(ready, { ensemble: "Gone" })).toMatch(/<option value="combined" selected="">/);
  });
});

/** What a reader sees and what a screen reader says: the text, and the labels on the controls. */
const said = (html: string) =>
  [
    plain(html),
    ...[...html.matchAll(/(?:aria-label|aria-valuetext|title)="([^"]*)"/g)].map((m) => m[1]),
  ].join("\n");

describe("the likely range in plain words (MEDI-654)", () => {
  /** The sample with nothing but GFS gusts and temperatures, and a factor on GFS alone. */
  const uneven = () => {
    const p = structuredClone(sampleProbabilities(forecast));
    const [gfs, ecmwf] = p.models;
    ecmwf!.hourly.gust = ecmwf!.hourly.gust.map(() => null);
    ecmwf!.hourly.temperature = ecmwf!.hourly.temperature!.map(() => null);
    p.adjustment = { stationName: "Red Mountain Pass" };
    gfs!.adjustmentFactor = 1.3;
    for (const model of [gfs!, p.combined]) {
      for (const day of model.daily) day.adjustedSnow = day.snow;
      model.hourly.adjustedSnowTotal = model.hourly.snowTotal;
    }
    return p;
  };
  const panelOf = (p: ApiProbabilities) =>
    probabilityPanel({ ok: true, probabilities: p }, view.hourly.times);

  it("GivenAnyAnswerAndChoice_WhenTheChartsShow_ThenNoJargonIsShownOrReadOut", () => {
    const none = uneven();
    for (const m of [...none.models, none.combined]) {
      m.hourly.gust = m.hourly.gust.map(() => null);
      m.hourly.temperature = [];
    }
    const failures = (["unavailable", "daily_limit", "not_covered", "signed_out"] as const).map(
      (failure) => probabilityPanel({ ok: false, failure }, view.hourly.times),
    );
    const panels: ProbabilityPanel[] = [
      { status: "loading" },
      { status: "retrying" },
      ...failures,
      probabilityPanel({ ok: false, failure: "rate_limited", retryAfterSeconds: 9 }, []),
      panelOf({ ...uneven(), times: [] }),
      panelOf({ ...uneven(), times: uneven().times.slice(1) }),
      ready,
      panelOf(uneven()),
      panelOf(none),
    ];
    for (const panel of panels) {
      for (const ensemble of [null, "GfsEnsemble", "EcmwfEnsemble"]) {
        for (const bands of [true, false]) {
          const html = field(panel, { ensemble, bands }, false, 936);
          expect(said(html)).not.toMatch(/chance bands?|ensemble|percentile|all models/i);
          expect(said(html)).toContain("Show the likely range");
        }
      }
    }
    for (const shown of ["overview", "charts"] as const) {
      const page = renderToStaticMarkup(
        <ForecastScreen shown={shown} state={{ status: "ready", input, forecast }} now={NOW} />,
      );
      expect(said(page)).not.toMatch(/chance bands?|ensemble|percentile/i);
    }
  });

  it("GivenTheRange_WhenReady_ThenHowToReadThisSitsOpenByTheSnowTotalWithTheAnswersRuns", () => {
    const html = field(ready);
    const snow = row(html, "Snow total");
    expect(snow).toMatch(/<details class="how-to-read" open=""><summary>How to read this</);
    expect(plain(snow)).toContain("Medi collects 82 of those runs.");
    expect(html.split("Medi collects")).toHaveLength(2);
    // One family chosen, or the bands off, changes none of it.
    for (const choices of [{ ensemble: "GfsEnsemble" }, { bands: false }]) {
      expect(plain(row(field(ready, choices), "Snow total"))).toContain("Medi collects 82 of");
    }
    expect(field({ status: "loading" })).not.toContain("Medi collects");
  });

  it("GivenClosedCharts_WhenTheRangeIsReady_ThenHowToReadThisIsByTheFirstOpenOneThatHasIt", () => {
    const closed = (startClosed: ChartId[], panel = ready, ensemble: string | null = null) =>
      renderToStaticMarkup(
        <SnowField
          hourly={view.hourly}
          days={view.fieldDays}
          start={35}
          startClosed={startClosed}
          probabilities={panel}
          startChoices={{ ensemble }}
        />,
      );
    expect(row(closed(["snow"]), "Temperature")).toContain("Medi collects");
    expect(row(closed(["snow", "temperature"]), "Wind gusts")).toContain("Medi collects");
    expect(closed(["snow", "temperature", "wind"])).not.toContain("Medi collects");
    // ECMWF sends no temperature or gusts here, so no open chart has its range.
    expect(closed(["snow"], panelOf(uneven()), "EcmwfEnsemble")).not.toContain("Medi collects");
  });
});

describe("adjusted chances", () => {
  const api = structuredClone(sampleProbabilities(forecast));
  api.adjustment = { stationName: "Red Mountain Pass" };
  for (const model of api.models) model.adjustmentFactor = 1.3;
  for (const model of [...api.models, api.combined]) {
    for (const day of model.daily) {
      day.adjustedSnow = day.snow.map((c) => ({ ...c, chance: c.chance === null ? null : 91 }));
    }
    model.hourly.adjustedSnowTotal = model.hourly.snowTotal.map((s) =>
      s ? { p10: 11, p25: 12.1, p50: 13, p75: 14.6, p90: 40, members: s.members } : null,
    );
  }
  const panel = probabilityPanel({ ok: true, probabilities: api }, view.hourly.times);

  it("GivenAFactor_WhenDrawn_ThenRawRowsStayFirstAndAdjustedRowsAreLabelledAndExplained", () => {
    const chances = row(field(panel), "Chance of snow by day");
    const at = chances.indexOf(">Adjusted for terrain<");
    expect(chances.indexOf(">Raw<")).toBeGreaterThan(0);
    expect(chances.indexOf(">Raw<")).toBeLessThan(at);
    const raw = chances.slice(0, at);
    const adjusted = chances.slice(at);
    expect(plain(raw)).toContain("Thu Feb 19: 81%");
    expect(plain(raw)).not.toContain("91%");
    expect(adjusted).toContain('class="chance-rows adjusted"');
    expect(adjusted).toContain('aria-label="Adjusted chance of 6 inches or more"');
    expect(plain(adjusted)).toContain("Thu Feb 19: 91%");
    expect(plain(adjusted)).toContain("multiplied by its model&#x27;s factor (× 1.30)");
    expect(plain(adjusted)).toContain("from Red Mountain Pass");
  });

  const ADJUSTED = "Snow total, adjusted for terrain";

  it("GivenAFactor_WhenDrawn_ThenTheAdjustedBandsHaveALabelledRowUnderTheRawOnes", () => {
    const html = field(panel, {}, false, 936);
    const snow = row(html, "Snow total");
    const adjusted = row(html, ADJUSTED);
    const band = readyView!.ensembles[0]!.snowTotal[35]!;
    // The raw row keeps its raw bands and the model lines.
    expect(visible(snow)).toContain(
      `Most likely ${band.innerLow.toFixed(1)}–${band.innerHigh.toFixed(1)}″`,
    );
    expect(visible(snow)).not.toContain("12.1–14.6″");
    expect(snow).toContain('class="line model-');
    // The adjusted row comes next, with its own bands, reading and stake card, and no model lines.
    expect(headings(html).indexOf(ADJUSTED)).toBeGreaterThan(-1);
    expect(html.indexOf(`>${ADJUSTED}<`)).toBeLessThan(html.indexOf(">Snowfall per 6 hours<"));
    expect(adjusted.split("12.1–14.6″")).toHaveLength(3);
    expect(adjusted).toContain('class="band-outer"');
    expect(adjusted).not.toContain('class="line model-');
    expect(plain(adjusted)).toContain("same runs as the adjusted chances of snow by day");
    // Gusts are never adjusted: the same bands as without a factor.
    expect(row(html, "Wind gusts")).toBe(row(field(ready, {}, false, 936), "Wind gusts"));
  });

  it("GivenAFactor_WhenDrawn_ThenTheRawAndAdjustedChartsShareOneScale", () => {
    const html = field(panel, {}, false, 936);
    const ticks = (heading: string) => {
      const chart = row(html, heading);
      return [...chart.matchAll(/<text[^>]*class="tick"[^>]*>[^<]*</g)].map((m) => m[0]);
    };
    expect(ticks("Snow total").length).toBeGreaterThan(1);
    expect(ticks("Snow total")).toEqual(ticks(ADJUSTED));
  });

  it("GivenBandsSwitchedOff_WhenDrawn_ThenTheAdjustedRowStaysAndSaysSo", () => {
    const on = field(panel, {}, false, 936);
    const off = field(panel, { bands: false }, false, 936);
    expect(layout(off)).toEqual(layout(on));
    expect(headings(off)).toEqual(headings(on));
    expect(row(off, ADJUSTED)).not.toContain("band-");
    expect(plain(row(off, ADJUSTED))).toContain("The likely range is off.");
  });

  it("GivenTheSnowTotalClosed_WhenDrawn_ThenTheAdjustedBandsCloseWithIt", () => {
    const html = renderToStaticMarkup(
      <SnowField
        hourly={view.hourly}
        days={view.fieldDays}
        start={35}
        startClosed={["snow"]}
        probabilities={panel}
      />,
    );
    expect(html).toContain(">Snow total<");
    expect(html).not.toContain(ADJUSTED);
  });

  it("GivenNoFactor_WhenDrawn_ThenOnlyTheRawRowsShow", () => {
    const html = field(ready);
    expect(html).not.toContain("Adjusted for terrain");
    expect(html).not.toContain(ADJUSTED);
    expect(html).not.toContain(">Raw<");
    expect(html.match(/class="chance-rows/g)).toHaveLength(1);
  });
});

// Days 8 to 14 on the forecast page (MEDI-342): the 14-day strip shows the ensembles' chance and
// range past day 7, and the snow total chart goes on as chance bands while every other chart keeps
// its model lines.
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { SnowField, type ProbabilityPanel } from "./charts";
import { DayStrip } from "./day-strip-view";
import type { ApiForecast, Value } from "./forecast";
import { ForecastScreen, probabilityPanel } from "./forecast-screen";
import { addDays, SKILL_NOTE } from "./long-range";
import { sampleForecast, sampleProbabilities } from "./sample";
import { buildForecastView } from "./view";

const plain = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replaceAll("&#x27;", "'");
/** What a sighted reader sees: the text without the words only screen readers get. */
const visible = (html: string) =>
  html
    .replace(/<span class="visually-hidden">[^<]*<\/span>/g, "")
    .split(/<[^>]*>/)
    .join("")
    .replaceAll("&#x27;", "'");

/**
 * Fourteen days from Monday 2026-12-28 for two models, each with 0.1″ of snow an hour. NBM runs all
 * 14 days; ECMWF stops at the end of day 10.
 */
function fourteenDays(): ApiForecast {
  const base = sampleForecast();
  const dates = Array.from({ length: 14 }, (_, d) => addDays("2026-12-28", d));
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
    hourly: { times, models: [model("NcepNbmConus", false), model("EcmwIfs", true)] },
    daily: {
      dates,
      models: [daily("NcepNbmConus", false), daily("EcmwIfs", true)],
      sunrise: dates.map((d) => `${d}T07:20:00-07:00`),
      sunset: dates.map((d) => `${d}T16:50:00-07:00`),
    },
  };
}

const forecast = fourteenDays();
// Noon UTC on Monday is 5 AM at the point: Monday is day 1, Sunday January 3 is day 7.
const NOW = new Date("2026-12-28T12:00:00Z");
const view = buildForecastView(forecast, NOW);
// The sample's ensembles cover every day but the last.
const ready = probabilityPanel(
  { ok: true, probabilities: sampleProbabilities(forecast) },
  view.hourly.times,
);
const failed: ProbabilityPanel = { status: "failed", message: "Medi couldn't load them." };

const cards = (html: string) => html.split('<button type="button" class="day-card"').slice(1);
const strip = (panel?: ProbabilityPanel) =>
  renderToStaticMarkup(<DayStrip cards={view.dayCards} note={view.stripNote} startPanel={panel} />);

describe("the 14-day strip past day 7", () => {
  it("GivenTheEnsembles_WhenTheStripShows_ThenDaysOneToSevenKeepTheirSingleTotal", () => {
    const shown = cards(strip(ready)).slice(0, 7);
    expect(shown).toHaveLength(7);
    for (const card of shown) {
      expect(visible(card)).toContain("2″");
      expect(card).not.toContain("chance of");
    }
  });

  it("GivenTheEnsembles_WhenTheStripShows_ThenDaysEightToFourteenShowTheChanceAndTheRangeOnly", () => {
    const late = cards(strip(ready)).slice(7, 13);
    expect(late).toHaveLength(6);
    for (const card of late) {
      const text = visible(card);
      expect(text).toMatch(/\d+% chance of 1″ or more/);
      expect(text).toMatch(/\d+(\.\d)?–\d+(\.\d)?″/);
      expect(text).not.toContain("2″");
      expect(plain(card)).toContain("in 8 of 10 ensemble runs.");
    }
  });

  it("GivenTheEnsemblesHaveNoDataForADay_WhenTheStripShows_ThenItsChanceIsUnavailableWithNoModelTotal", () => {
    const last = cards(strip(ready))[13]!;
    expect(visible(last)).toContain("Chance unavailable");
    expect(visible(last)).not.toMatch(/\d″/);
    for (const card of cards(strip(failed)).slice(7)) {
      expect(visible(card)).toContain("Chance unavailable");
      expect(visible(card)).not.toMatch(/\d″/);
    }
  });

  it("GivenTheEnsemblesAreLoading_WhenTheStripShows_ThenLateDaysSaySoWithNoModelTotal", () => {
    for (const card of cards(strip({ status: "loading" })).slice(7)) {
      expect(visible(card)).toContain("Loading chance");
    }
  });

  it("GivenDaysPastSeven_WhenTheStripShows_ThenOneLineSaysSkillPastAWeekIsLow", () => {
    const html = strip(ready);
    expect(html.split('class="note quiet skill-note"')).toHaveLength(2);
    expect(visible(html)).toContain(SKILL_NOTE);
    expect(SKILL_NOTE).toMatch(/skill is low past a week/);
  });

  it("GivenOnlySevenDays_WhenTheStripShows_ThenThereIsNoSkillLine", () => {
    const short = buildForecastView(forecast, new Date("2027-01-04T12:00:00Z"));
    const html = renderToStaticMarkup(
      <DayStrip cards={short.dayCards.slice(0, 7)} note={short.stripNote} />,
    );
    expect(html).not.toContain("skill-note");
  });

  it("GivenThePage_WhenTheEnsemblesAreOnTheirWay_ThenTheStripWaitsForThemAndThePageShowsTheSkillLineOnce", () => {
    const html = renderToStaticMarkup(
      <ForecastScreen
        state={{ status: "ready", input: { latitude: "39.1", longitude: "-107.6" }, forecast }}
        now={NOW}
        probabilities={new Promise(() => {})}
      />,
    );
    expect(html.split("skill-note")).toHaveLength(2);
    expect(visible(html)).toContain("Loading chance");
  });
});

const field = (panel: ProbabilityPanel | undefined, start: number, phone = false) =>
  renderToStaticMarkup(
    <SnowField
      hourly={view.hourly}
      days={view.fieldDays}
      start={start}
      nights={view.nights}
      startAsPhone={phone}
      startDays={14}
      probabilities={panel}
      skillHours={view.skillHours}
    />,
  );

/** The markup of one row, from its heading to the next row's. */
const row = (html: string, heading: string) => {
  const start = html.indexOf(`>${heading}<`);
  const end = html.indexOf('<div class="field-row', start);
  return html.slice(start, end < 0 ? undefined : end);
};

/** How far right the first path with this class reaches, in px. */
const lastX = (html: string, className: string) => {
  const d = html.match(new RegExp(`<path class="${className}"[^>]* d="([^"]+)"`))?.[1] ?? "";
  const xs = [...d.matchAll(/[ML]([\d.]+),/g)].map((m) => Number(m[1]));
  return xs.length ? Math.max(...xs) : -1;
};

describe("the hourly charts past day 7", () => {
  const DAY_EIGHT = 7 * 24;
  const DAY_NINE_NOON = 8 * 24 + 12;

  it("GivenTheFourteenDayRange_WhenShown_ThenEveryChartDrawsAllFourteenDays", () => {
    expect(view.skillHours).toBe(DAY_EIGHT);
    const html = field(ready, 30);
    expect(html).toContain(`max="${14 * 24 - 1}"`);
    const charts = [...html.matchAll(/<svg width="(\d+)" height="(\d+)"/g)];
    expect(charts.length).toBeGreaterThanOrEqual(4);
    // Temperature and wind keep NBM's line to the last hour.
    const temperature = row(html, "Temperature");
    const wind = row(html, "Wind gusts");
    const width = Number(charts[0]![1]);
    expect(lastX(temperature, "line model-nbm")).toBeGreaterThan(width * 0.95);
    expect(wind).toContain("<path");
  });

  it("GivenTheSnowTotalChart_WhenItPassesDaySeven_ThenEachModelLineEndsThereAndTheBandsGoOn", () => {
    const html = field(ready, 30);
    const snow = row(html, "Snow total");
    const width = Number(html.match(/<svg width="(\d+)"/)![1]);
    const end = lastX(snow, "line model-nbm");
    // Day 7 ends halfway across 14 days.
    expect(end).toBeGreaterThan(width * 0.45);
    expect(end).toBeLessThan(width * 0.52);
    expect(lastX(snow, "band-outer")).toBeGreaterThan(width * 0.95);
    expect(plain(snow)).toContain("Chances only past day 7");
    // One label at day 7 in place of an "ends" label per model.
    expect(plain(snow)).not.toContain("NBM ends");
  });

  it("GivenTheOtherCharts_WhenTheyPassDaySeven_ThenEachModelLineRunsAsFarAsItsData", () => {
    const html = field(ready, 30);
    const temperature = row(html, "Temperature");
    const width = Number(html.match(/<svg width="(\d+)"/)![1]);
    // ECMWF stops at the end of day 10, past day 7; NBM runs to day 14.
    const ecmwf = lastX(temperature, "line model-ecmwf");
    expect(ecmwf).toBeGreaterThan(width * 0.7);
    expect(ecmwf).toBeLessThan(width * 0.75);
  });

  it("GivenTheStakePastDaySeven_WhenRead_ThenTheSnowTotalIsTheBandsRangeWithNoModelTotal", () => {
    const html = field(ready, DAY_NINE_NOON);
    const snow = row(html, "Snow total");
    expect(visible(snow)).toMatch(/Likely \d+\.\d–\d+\.\d″/);
    expect(visible(snow)).toContain(
      "Past day 7 this chart shows only the ensembles' chance bands.",
    );
    expect(visible(snow)).not.toMatch(/NBM \d/);
    // The temperature reading keeps each model's value.
    expect(visible(row(html, "Temperature"))).toMatch(/NBM\s*20°F/);
  });

  it("GivenTheStakeInsideDaySeven_WhenRead_ThenTheSnowTotalKeepsEachModelsTotal", () => {
    const snow = row(field(ready, 30), "Snow total");
    expect(visible(snow)).toMatch(/NBM\s*\d+(\.\d)?″/);
    expect(visible(snow)).not.toContain("Past day 7");
  });

  it("GivenNoEnsembleData_WhenTheStakeIsPastDaySeven_ThenTheChanceIsUnavailableWithNoModelTotal", () => {
    const all = row(field(failed, DAY_NINE_NOON), "Snow total");
    // The reading beside the chart, without the chart's tick labels.
    const snow = all.slice(0, all.indexOf('<div class="plot'));
    expect(visible(snow)).toContain("which are unavailable for this hour");
    expect(visible(snow)).not.toMatch(/NBM \d/);
    expect(visible(snow)).not.toMatch(/\d″/);
  });

  it("GivenTheSnowfallChart_WhenItPassesDaySeven_ThenItsBarsEndThere", () => {
    const html = field(ready, 30);
    const snowfall = row(html, "Snowfall per 6 hours");
    const width = Number(html.match(/<svg width="(\d+)"/)![1]);
    const xs = [...snowfall.matchAll(/<rect class="bar-(?:low|high)" x="([\d.]+)"/g)].map((m) =>
      Number(m[1]),
    );
    expect(xs.length).toBeGreaterThan(0);
    expect(Math.max(...xs)).toBeLessThan(width * 0.52);
  });

  it("GivenTheStakePastDaySeven_WhenRead_ThenTheSnowfallReadingHasNoModelSnowOrWater", () => {
    const all = row(field(ready, DAY_NINE_NOON), "Snowfall per 6 hours");
    const reading = visible(all.slice(0, all.indexOf('<div class="plot')));
    expect(reading).toContain("Past day 7 this chart shows no model snowfall");
    expect(reading).not.toMatch(/\d″/);
    expect(reading).not.toContain("of water");
    // Inside day 7 the reading keeps the models' range.
    const early = row(field(ready, 30), "Snowfall per 6 hours");
    expect(visible(early.slice(0, early.indexOf('<div class="plot')))).toMatch(
      /\d\.\d–?\d*\.?\d*″/,
    );
  });

  it("GivenBandsSwitchedOff_WhenTheStakeIsPastDaySeven_ThenItSaysTheBandsAreOff", () => {
    const html = renderToStaticMarkup(
      <SnowField
        hourly={view.hourly}
        days={view.fieldDays}
        start={DAY_NINE_NOON}
        startAsPhone={false}
        startDays={14}
        probabilities={ready}
        startChoices={{ bands: false }}
        skillHours={view.skillHours}
      />,
    );
    expect(visible(row(html, "Snow total"))).toContain("the chance bands, which are off");
  });
});

describe("the model count on long-range cards (review of MEDI-342)", () => {
  const plain = (html: string) => html.split(/<[^>]*>/).join("");

  it("GivenACardPastDaySevenWithNoCoveringModel_WhenDrawn_ThenItNeverReadsZeroOfNModels", () => {
    const late = view.dayCards.filter((c) => c.longRange);
    expect(late.length).toBeGreaterThan(0);
    const cards = view.dayCards.map((c) => (c.longRange ? { ...c, models: 0 } : c));
    const text = plain(renderToStaticMarkup(<DayStrip cards={cards} note={view.stripNote} />));
    expect(text).not.toMatch(/0 of \d+ models/);
    expect(text.split("No model reaches this day").length - 1).toBe(late.length);
  });

  it("GivenACardPastDaySevenWithModels_WhenDrawn_ThenTheCountNamesSkyTempsAndGusts", () => {
    const text = plain(strip());
    expect(text).toContain("Sky, temps, gusts: ");
    // Days 1 to 7 keep the plain count.
    const first = view.dayCards[0]!;
    expect(text).toContain(`${first.models} of ${first.of} models`);
  });
});

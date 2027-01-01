// Days 8 to 14 on the forecast page (MEDI-619): the day cards and every chart show each model's snow
// for as long as the model runs, like days 1 to 7, and nothing says snow is hidden past day 7.
import { readFileSync } from "node:fs";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { SnowField, type ProbabilityPanel } from "./charts";
import { DayStrip } from "./day-strip-view";
import type { ApiForecast, HourlyForecast, Value } from "./forecast";
import { ForecastScreen } from "./forecast-screen";
import { LIGHTS } from "./light";
import { addDays } from "./long-range";
import { probabilityPanel } from "./probability-panel";
import { sampleForecast, sampleProbabilities } from "./sample";
import { buildForecastView } from "./view";

// The area page's header and sub nav read the app router, which only Next.js mounts.
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {}, replace: () => {} }),
}));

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
// Noon UTC on Monday is 5 AM at the point: Monday is day 1, Monday January 4 is day 8.
const NOW = new Date("2026-12-28T12:00:00Z");
const view = buildForecastView(forecast, NOW);
// The sample's ensembles cover every day but the last.
const ready = probabilityPanel(
  { ok: true, probabilities: sampleProbabilities(forecast) },
  view.hourly.times,
);
const failed: ProbabilityPanel = { status: "failed", message: "Medi couldn't load them." };

const cards = (html: string) => html.split('<div class="day-card"').slice(1);
const strip = renderToStaticMarkup(
  <DayStrip cards={view.dayCards} sun={view.sunTimes} chosen={null} query="" />,
);

/** Words that would say snow is hidden, or worth less, past day 7. */
const HIDDEN = /past day 7|chances only|forecast skill|chance unavailable|loading chance/i;

describe("the 14-day strip on days 8 to 14", () => {
  it("GivenFourteenDays_WhenTheStripShows_ThenEveryCardHasASnowAmountABarATypeAndAModelCount", () => {
    const shown = cards(strip);
    expect(shown).toHaveLength(14);
    shown.forEach((card, d) => {
      expect(visible(card)).toContain("2″");
      expect(card).toMatch(/style="left:[\d.]+%;width:[\d.]+%"/);
      expect(card).toContain('class="snow-type-word"');
      // ECMWF stops at the end of day 10.
      expect(visible(card)).toContain(`${d < 10 ? 2 : 1} of 2 models`);
    });
  });

  it("GivenFourteenDays_WhenTheStripShows_ThenNoCardHasAChanceAndNothingSaysSnowIsHidden", () => {
    expect(visible(strip)).not.toContain("chance of");
    expect(visible(strip)).not.toMatch(HIDDEN);
  });

  it("GivenThePage_WhenTheEnsemblesAreOnTheirWay_ThenEveryCardShowsItsSnowAndNothingSaysItIsHidden", () => {
    const html = renderToStaticMarkup(
      <ForecastScreen
        state={{ status: "ready", input: { latitude: "39.1", longitude: "-107.6" }, forecast }}
        now={NOW}
        probabilities={new Promise(() => {})}
      />,
    );
    expect(cards(html)).toHaveLength(14);
    for (const card of cards(html)) expect(visible(card)).toContain("2″");
    expect(visible(html)).not.toMatch(HIDDEN);
  });
});

const field = (panel: ProbabilityPanel | undefined, start: number, choices = {}) =>
  renderToStaticMarkup(
    <SnowField
      hourly={view.hourly}
      days={view.fieldDays}
      start={start}
      nights={view.nights}
      startAsPhone={false}
      startWidth={936}
      startDays={14}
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

/** How far right the first path with this class reaches, in px. */
const lastX = (html: string, className: string) => {
  const d = html.match(new RegExp(`<path class="${className}"[^>]* d="([^"]+)"`))?.[1] ?? "";
  const xs = [...d.matchAll(/[ML]([\d.]+),/g)].map((m) => Number(m[1]));
  return xs.length ? Math.max(...xs) : -1;
};

/** The reading beside a chart, without the chart's own labels. */
const reading = (html: string, heading: string) => {
  const all = row(html, heading);
  return visible(all.slice(0, all.indexOf('<div class="plot')));
};

describe("the hourly charts on days 8 to 14", () => {
  const DAY_NINE_NOON = 8 * 24 + 12;
  const DAY_TWELVE_NOON = 11 * 24 + 12;
  const HOURS = 14 * 24;
  /** Hour `h` in px on the 14-day time scale. */
  const xAt = (html: string, h: number) =>
    (h / HOURS) * Number(html.match(/<svg width="(\d+)"/)![1]);

  it("GivenTheFourteenDayRange_WhenShown_ThenEachSnowTotalLineRunsAsFarAsItsModel", () => {
    for (const panel of [ready, failed, undefined]) {
      const html = field(panel, 30);
      expect(html).toContain(`max="${HOURS - 1}"`);
      const snow = row(html, "Snow total");
      expect(lastX(snow, "line model-nbm")).toBeCloseTo(xAt(html, HOURS - 1), 0);
      // ECMWF stops at the end of day 10, and says so there.
      expect(lastX(snow, "line model-ecmwf")).toBeCloseTo(xAt(html, 239), 0);
      expect(visible(snow)).toContain("ECMWF ends");
      expect(visible(snow)).not.toContain("NBM ends");
    }
  });

  it("GivenTheEnsembles_WhenTheSnowTotalChartShows_ThenTheLikelyRangeStillRunsToDayFourteen", () => {
    const html = field(ready, 30);
    expect(lastX(row(html, "Snow total"), "band-outer")).toBeGreaterThan(xAt(html, 13 * 24));
  });

  it("GivenTheFourteenDayRange_WhenShown_ThenTheSnowfallBarsRunToTheLastBlock", () => {
    const html = field(ready, 30);
    const xs = (bar: string) =>
      [
        ...row(html, "Snowfall per 6 hours").matchAll(
          new RegExp(`<rect class="${bar}" x="([\\d.]+)"`, "g"),
        ),
      ].map((m) => Number(m[1]));
    for (const bar of ["bar-high", "bar-low"]) {
      // Four 6-hour blocks a day.
      expect(xs(bar)).toHaveLength(14 * 4);
      expect(Math.max(...xs(bar))).toBeCloseTo(xAt(html, HOURS - 6) + 1, 0);
    }
  });

  it("GivenTheStakeOnDayNine_WhenRead_ThenTheSnowTotalHasEachModelTheLikelyRangeAndTheWater", () => {
    const html = field(ready, DAY_NINE_NOON);
    const snow = reading(html, "Snow total");
    // 0.1″ an hour for 205 hours.
    expect(snow).toMatch(/NBM\s*20\.5″/);
    expect(snow).toMatch(/ECMWF\s*20\.5″/);
    expect(snow).toContain("Most likely 20.5″");
    expect(snow).toContain("Lowest to highest model");
    expect(snow).toContain("average of the models: 0.01″");
    // The stake's card on the chart has the same totals.
    const plot = row(html, "Snow total");
    expect(visible(plot.slice(plot.indexOf('class="stake-card"')))).toContain("NBM20.5″");
  });

  it("GivenTheStakeOnDayNine_WhenRead_ThenTheSnowfallReadingHasTheModelsRangeAndItsWater", () => {
    const snowfall = reading(field(ready, DAY_NINE_NOON), "Snowfall per 6 hours");
    expect(snowfall).toContain("0.6″");
    expect(snowfall).toContain("Water in it: about 0.06″");
  });

  it("GivenTheStakePastAModelsLastHour_WhenRead_ThenThatModelHasADashAndTheOthersTheirTotal", () => {
    const snow = reading(field(ready, DAY_TWELVE_NOON), "Snow total");
    expect(snow).toMatch(/NBM\s*27\.7″/);
    expect(snow).toMatch(/ECMWF\s*—/);
  });

  it("GivenAnyLayersAndChances_WhenTheStakeIsPastDaySeven_ThenNothingSaysSnowIsHidden", () => {
    const states: [ProbabilityPanel | undefined, object][] = [
      [ready, {}],
      [ready, { bands: false }],
      [ready, { lines: false }],
      [ready, { lines: false, bands: false }],
      [failed, {}],
      [undefined, {}],
    ];
    for (const [panel, choices] of states) {
      expect(visible(field(panel, DAY_NINE_NOON, choices))).not.toMatch(HIDDEN);
    }
  });
});

/**
 * The same 14 days with everything a readout can do as the stake moves (MEDI-620): numbers from one
 * digit to three, dry, snowy and rainy hours, every compass point, hours the point's own values
 * miss, and an ensemble with holes. ECMWF still stops at the end of day 10.
 */
function changing(hourly: HourlyForecast): HourlyForecast {
  const each = <T,>(pick: (i: number) => T) => hourly.times.map((_, i) => pick(i));
  const gap = (every: number, pick: (i: number) => number) =>
    each((i) => (i % every === 1 ? null : pick(i)));
  return {
    ...hourly,
    models: hourly.models.map((m, k) => ({
      ...m,
      snowTotal: m.snowTotal.map((v, i) => (v === null ? null : (k + 1) * i * 0.33)),
      hours: m.hours.map((h, i) =>
        h.temperature === null
          ? h
          : {
              ...h,
              temperature: 40 - (i % 60),
              snowfall: i % 48 < 24 ? 0 : 0.7 * (k + 1),
              rainWater: i % 72 < 12 ? 0.04 : 0,
              gust: i % 5 === 1 ? null : i % 110,
              freezingLevel: i % 7 === 1 || i > 200 ? null : 8800 + (i % 30) * 100,
              snowDepth: i % 9 === 1 ? null : i,
            },
      ),
    })),
    snowTotal: hourly.snowTotal.map((s, i) =>
      s === null ? null : { ...s, low: i * 0.33, middle: i * 0.5, high: i * 0.66 },
    ),
    temperature: gap(11, (i) => i).map((i) =>
      i === null ? null : { low: 40 - (i % 60), middle: 41 - (i % 60), high: 42 - (i % 60) },
    ),
    water: gap(4, (i) => (i % 48 < 24 ? 0 : 0.12)),
    snowWater: gap(4, (i) => (i % 48 < 24 ? 0 : 0.1)),
    rainWater: gap(13, (i) => (i % 72 < 36 ? 0.02 : 0)),
    snowRatio: gap(17, (i) => 6 + (i % 14) * 1.1),
    wind: gap(6, (i) => i % 105),
    direction: gap(8, (i) => i * 45),
    feelsLike: gap(5, (i) => 30 - (i % 60)),
    cloudLow: gap(3, (i) => i % 101),
    cloudMid: gap(3, (i) => (i * 7) % 101),
    cloudHigh: gap(3, () => 0),
    precipChance: gap(9, (i) => i % 101),
    humidity: gap(10, (i) => i % 101),
    visibility: gap(7, (i) => (i % 24) * 2400),
    weatherCode: each((i) => (i % 50 === 0 ? 95 : i % 31 === 0 ? 45 : null)),
  };
}

describe("the readings as the stake moves (MEDI-620)", () => {
  const hourly = changing(view.hourly);
  const lights = [...LIGHTS, "night", null] as const;
  const light = { hours: hourly.times.map((_, i) => lights[i % lights.length]!), days: [] };
  const holes = (panel: ProbabilityPanel): ProbabilityPanel => {
    if (panel.status !== "ready") return panel;
    const cut = <T,>(bands: (T | null)[]) => bands.map((b, i) => (i % 12 === 1 ? null : b));
    const ensembles = panel.view.ensembles.map((e) => ({
      ...e,
      snowTotal: cut(e.snowTotal),
      gust: cut(e.gust),
      temperature: cut(e.temperature),
    }));
    return { status: "ready", view: { ...panel.view, ensembles } };
  };

  /** Each chart's reading column at one hour, without the pinned date and time (MEDI-423). */
  const readings = (start: number, panel?: ProbabilityPanel, choices = {}, phone = false) =>
    renderToStaticMarkup(
      <SnowField
        hourly={hourly}
        days={view.fieldDays}
        start={start}
        startAsPhone={phone}
        startDays={14}
        startClosed={[]}
        light={light}
        probabilities={panel}
        startChoices={choices}
        elevation={view.elevation}
      />,
    )
      .split('<div class="reading">')
      .slice(2)
      .map((part) => part.slice(0, part.indexOf('<div class="plot')));

  const NOW_TEXT = /<span class="held-now">(.*?)<\/span>(?=<span class="held-longest")/g;
  /** What the stake's hour may change: a held readout's own text and a model row's value. */
  const frameOf = (reading: string) =>
    reading.replace(NOW_TEXT, "").replace(/<span class="stake-value">.*?<\/li>/g, "");

  /**
   * A stand-in for the line count, which only a browser can measure: true when `text`'s words match
   * some of `longest`'s words, in order, each with no more letters. It counts letters, not drawn
   * width, so a new wording with wider letters could pass here and still wrap. One word always
   * passes, since it takes one line. Check a new wording by hand in a browser, at 360 and 1280 px.
   */
  const fits = (text: string, longest: string) => {
    const words = text.split(/\s+/).filter(Boolean);
    if (words.length <= 1 && !/[–-]/.test(text)) return true;
    const room = longest.split(" ");
    return words.every((word) => {
      const at = room.findIndex((r) => r.length >= word.length);
      if (at < 0) return false;
      room.splice(0, at + 1);
      return true;
    });
  };

  const states: [string, ProbabilityPanel | undefined, object, boolean][] = [
    ["lines and bands", holes(ready), {}, false],
    ["lines and bands on a phone", holes(ready), {}, true],
    ["lines only", holes(ready), { bands: false }, false],
    ["bands only", holes(ready), { lines: false }, false],
    ["neither", holes(ready), { lines: false, bands: false }, false],
    ["no chances", failed, {}, false],
  ];

  // Every 11th hour across the 14 days, so the changing data's gaps all come up, with the hours each
  // side of day 7's end and of ECMWF's last hour, and the last one. A draw takes about 20 ms, and up
  // to 170 ms on a busy CI runner, so not every hour is drawn, and each test takes at most 8 of them
  // to stay well inside the 5-second limit. Every test compares with hour 0, so with each other.
  const last = hourly.times.length - 1;
  const every11th = Array.from({ length: Math.ceil(last / 11) }, (_, i) => i * 11);
  const stops = [...new Set([...every11th, 167, 168, 239, 240, last])].sort((a, b) => a - b);
  const STOPS_PER_TEST = 8;
  const cases = states.flatMap(([name, ...state]) =>
    Array.from({ length: Math.ceil(stops.length / STOPS_PER_TEST) }, (_, i) => {
      const hours = stops.slice(i * STOPS_PER_TEST, (i + 1) * STOPS_PER_TEST);
      return [name, hours[0]!, hours.at(-1)!, hours, ...state] as const;
    }),
  );

  it.each(cases)(
    "GivenTheStakeMovedAcross14Days_WhenDrawnWith_%s_FromHour%iTo%i_ThenOnlyHeldTextAndValuesChange",
    (_, _from, _to, hours, panel, choices, phone) => {
      const first = readings(0, panel, choices, phone).map(frameOf);
      expect(first.length).toBeGreaterThanOrEqual(8);
      for (const hour of hours) {
        const now = readings(hour, panel, choices, phone);
        expect(now.map(frameOf)).toEqual(first);
        for (const held of now
          .join("")
          .matchAll(
            /<span class="held-now">(.*?)<\/span>((?:<span class="held-longest"[^>]*><\/span>)+)/g,
          )) {
          const text = visible(held[1]!);
          const longest = [...held[2]!.matchAll(/data-text="([^"]*)"/g)].map((m) =>
            m[1]!.replaceAll("&#x27;", "'"),
          );
          expect(
            longest.some((l) => fits(text, l)),
            `hour ${hour}: "${text}" may take more lines than ${JSON.stringify(longest)}`,
          ).toBe(true);
        }
      }
    },
  );

  it("GivenModelsWithNoValueAtTheHour_WhenRead_ThenEachKeepsItsRowWithADash", () => {
    // Noon on day 11: ECMWF's run has ended.
    const html = readings(10 * 24 + 12, holes(ready)).join("");
    const lists = html.split('<ul class="model-readings">').slice(1);
    const rows = lists.map((list) =>
      [...list.slice(0, list.indexOf("</ul>")).matchAll(/<li>(.*?)<\/li>/g)].map((m) =>
        visible(m[1]!),
      ),
    );
    // Snow total, temperature, freezing level, gusts and depth.
    expect(rows).toHaveLength(5);
    const [snow, temperature, freezing, gusts, depth] = rows;
    expect(snow).toEqual([expect.stringMatching(/^NBM \d+\.\d″$/), "ECMWF —"]);
    expect(temperature).toEqual([expect.stringMatching(/^NBM -?\d+°F$/), "ECMWF —"]);
    expect(freezing).toEqual(["NBM —", "ECMWF —"]);
    expect(gusts).toEqual([expect.stringMatching(/^NBM \d+ mph$/), "ECMWF —"]);
    expect(depth).toEqual([expect.stringMatching(/^NBM \d+″$/), "ECMWF —"]);
  });

  it("GivenTheStyles_WhenANumberChanges_ThenItsColumnKeepsItsWidthAndItsBlockItsHeight", () => {
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    const rule = (selector: string) => {
      const start = css.indexOf(`\n${selector} {`);
      expect(start).toBeGreaterThan(-1);
      return css.slice(start, css.indexOf("}", start));
    };
    // The longest text lies unseen in the same grid cell as the text shown, so the taller sets the
    // height.
    expect(rule(".held")).toContain("display: grid;");
    expect(rule(".held")).toContain("font-variant-numeric: tabular-nums;");
    expect(rule(".held > *")).toContain("grid-area: 1 / 1;");
    expect(rule(".held-longest")).toContain("visibility: hidden;");
    expect(rule(".held-longest::before")).toContain("content: attr(data-text);");
    const value = rule(".model-readings .stake-value");
    for (const line of [
      "flex: none;",
      "width: 4.5rem;",
      "font-variant-numeric: tabular-nums;",
      "text-align: right;",
      "white-space: nowrap;",
    ]) {
      expect(value).toContain(line);
    }
  });
});

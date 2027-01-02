import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { AccountUnits } from "../../components/account-units";
import { toApiSnowSeason } from "../../lib/medi-api-client";
import { length, measureIn, type Measured, type UnitSystem } from "../../lib/units";
import { roundDomain } from "./chart-geometry";
import { SnowField } from "./charts";
import { barNote, barTop, snowBar, snowRangeText, toDayCards } from "./day-strip";
import { leanText } from "./forecast-accuracy";
import { visibilityText } from "./hourly-charts";
import { changeText, depthChart, whereText } from "./measured-depth";
import { noPlacesText, noStationsText } from "./nearby";
import { chanceRows, probabilityPanel, SNOW_THRESHOLDS } from "./probabilities";
import { textOf } from "./rendered-text";
import { distanceWords } from "./avalanche-reports";
import { sampleForecast, sampleProbabilities } from "./sample";
import { seasonChart } from "./season-snowpack";
import { sampleSeasonBody } from "./season-sample";
import { stakeMathText } from "./snow-math";
import { depthDomain, poleMarks, snowTicks, snowTop, temperatureScale } from "./stake";
import { buildForecastView } from "./view";

// The forecast page's charts and sentences in metric (MEDI-898). The data stays in the API's inches, °F,
// mph and feet; only the scales are picked in the reader's unit, so every tick is a round number of it.

const inMetric = (kind: Measured, values: number[]) =>
  values.map((v) => Number(measureIn(kind, v, "metric").toFixed(6)));
const inches = (cm: number) => cm / 2.54;

describe("metric scales", () => {
  it.each([
    [3, 25, [10, 20]],
    [25, 25, [10, 20]],
    [26, 30, [10, 20, 30]],
    [48, 50, [25, 50]],
    [121, 125, [50, 100]],
    [610, 610, [100, 200, 300, 400, 500, 600]],
  ])("GivenAStormOf %s cm_ThenTheSnowScaleAndItsTicksAreRoundCentimetres", (cm, top, ticks) => {
    const scale = snowTop([inches(cm)], "metric");
    expect(inMetric("snow", [scale])).toEqual([top]);
    expect(inMetric("snow", snowTicks(scale, "metric"))).toEqual(ticks);
    const marks = inMetric("snow", poleMarks(scale, "metric"));
    expect(marks.slice(0, 2)).toEqual([0, 5]);
    expect(marks.at(-1)).toBe(top);
  });

  it("GivenInches_ThenTheSnowScaleAndThePoleAreAsBefore", () => {
    expect([snowTop([3]), snowTop([13])]).toEqual([10, 14]);
    expect([snowTicks(10), snowTicks(24)]).toEqual([
      [5, 10],
      [10, 20],
    ]);
    expect(poleMarks(10)).toEqual([0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10]);
  });

  it("GivenADepth_ThenRoundCentimetresFromZero", () => {
    expect(inMetric("snow", depthDomain([inches(8)], "metric").ticks)).toEqual([0, 10, 20, 30]);
    expect(inMetric("snow", depthDomain([inches(140)], "metric").ticks)).toEqual([0, 50, 100, 150]);
  });

  it.each([
    [
      [14, 41],
      [-10, 5],
      [-5, 5],
    ],
    [
      [-13, 20],
      [-25, 0],
      [-20, -10],
    ],
    [
      [33, 70],
      [0, 25],
      [10, 20],
    ],
    // Just under freezing, the only gridline clear of the freezing line is the bottom one.
    [[23, 30], [-5, 0], [-5]],
  ])("GivenTemperaturesOf %s °F_ThenFivesOfCelsiusAndNoTickOnFreezing", (values, domain, ticks) => {
    const scale = temperatureScale(values, "metric");
    expect(inMetric("temperature", scale.domain)).toEqual(domain);
    expect(inMetric("temperature", scale.ticks)).toEqual(ticks);
  });

  it("GivenFahrenheit_ThenWholeTensAndTicksClearOfFreezingAsBefore", () => {
    expect(temperatureScale([9, 41])).toEqual({ domain: [0, 50], ticks: [20] });
  });

  it.each([
    ["speed", 0, 42, [0, 50, 100]],
    ["elevation", 9000, 12000, [2500, 3000, 3500, 4000]],
  ] as const)("GivenA %s Scale_ThenItsTicksAreRoundInMetric", (kind, min, max, ticks) => {
    expect(inMetric(kind, roundDomain(kind, min, max, 3, "metric").ticks)).toEqual(ticks);
  });

  it("GivenASeason_ThenRoundMillimetres", () => {
    const labels = seasonChart(toApiSnowSeason(sampleSeasonBody())!, "metric").grid.map(
      (line) => line.label,
    );
    expect(labels[0]).toBe("0");
    expect(labels.at(-1)).toMatch(/^\d+00 mm$/);
    for (const label of labels) expect(Number.parseInt(label, 10) % 100).toBe(0);
  });

  it("GivenAStations30Days_ThenRoundCentimetres", () => {
    const days = Array.from({ length: 30 }, (_, i) => ({ date: `2026-12-${i + 1}`, depth: 44 }));
    expect(depthChart(days, "metric")!.grid.map((line) => line.label)).toEqual([
      "50",
      "100",
      "150 cm",
    ]);
  });
});

describe("the 14-day strip's bar in metric", () => {
  const spread = (low: number, high: number) => ({ low, middle: high, high });

  it("GivenLittleSnow_ThenTheBarRunsFrom0To25Cm", () => {
    const top = barTop([spread(0, 3)], "metric");
    expect(length(top, { system: "metric" })).toBe("25 cm");
    expect(barNote(top, "metric")).toContain("0 to 25 cm.");
    expect(snowBar(spread(0, inches(12.5)), top)!.high).toBeCloseTo(50, 6);
  });

  it("GivenABigDay_ThenTheTopIsTheNextFiveCentimetres", () => {
    expect(inMetric("snow", [barTop([spread(1, inches(61))], "metric")])).toEqual([65]);
  });

  it("GivenADayUnderTheNoSnowLimit_ThenTheRuleStaysInInches", () => {
    expect(snowRangeText(spread(0, 0.29), "metric")).toBe("No snow");
    expect(snowRangeText(spread(0, 0.3), "metric")).toBe("0–0.8 cm");
    const cards = (units: UnitSystem) =>
      toDayCards(sampleForecast(), units).map((c) => c.snowText === "No snow");
    expect(cards("metric")).toEqual(cards("imperial"));
  });
});

describe("sentences in metric", () => {
  it("GivenTheChances_ThenTheApis1And6And12InchesAreCalled2Point5And15And30Cm", () => {
    const days = [{ date: "2026-02-19", chances: [80, 40, 1] }];
    const rows = chanceRows(days, ["2026-02-19"], "metric");
    expect(rows.map((r) => r.label)).toEqual(["2.5 cm or more", "15 cm or more", "30 cm or more"]);
    expect(rows.map((r) => r.atLeast)).toEqual([...SNOW_THRESHOLDS]);
    expect(rows.map((r) => r.cells[0]!.chance)).toEqual([80, 40, 1]);
  });

  it("GivenTheHoursWater_ThenTheWorkedExampleAddsUp", () => {
    // 1.3 mm at 14.4 is 18.7 mm of snow.
    expect(stakeMathText(0.05, 0.05, 0, 14.4, "metric")).toBe(
      "This hour's snow, average of the models: 2 cm. Water in it: 1.3 mm, at 14.4 to 1",
    );
  });

  it("GivenAStation_ThenTheGapIsBetweenTheTwoHeightsShown", () => {
    const station = { id: "1", name: "Pass", url: "", distance: 0.5, elevation: 11060 };
    expect(whereText(station as never, 11122, "metric")).toBe(
      "0.8 km away at 3,371 m, 19 m below this point",
    );
    expect(changeText(41, 44, "metric")).toBe("Up 8 cm in 7 days");
    expect(changeText(44, 44, "metric")).toBe("No change in 7 days");
  });

  it("GivenDistances_ThenKilometres", () => {
    expect([0.3, 0.7, 12.4].map((miles) => distanceWords(miles, "metric"))).toEqual([
      "Under 1 km away",
      "1.1 km away",
      "20.0 km away",
    ]);
    expect([60_000, 10_560, 2_000, 800].map((ft) => visibilityText(ft, "metric"))).toEqual([
      "16 km or more",
      "3 km",
      "0.6 km",
      "0.2 km",
    ]);
    expect(noPlacesText("metric")).toContain("within 16 km of this point");
    const none = { stations: [], attributions: [], unavailable: [], sourceFailed: false };
    expect(noStationsText(none, "metric")).toContain("within 24 km of this point");
    expect(noStationsText(none)).toContain("within 15 miles of this point");
  });

  it("GivenAModelsLean_ThenMillimetres", () => {
    expect(leanText(0.02, "metric")).toBe("Too much by 0.5 mm");
    expect(leanText(0.002, "metric")).toBe("About right");
  });
});

describe("the charts drawn in metric", () => {
  const view = buildForecastView(
    sampleForecast(),
    new Date("2026-02-19T12:00:00Z"),
    null,
    "metric",
  );
  const panel = probabilityPanel(
    { ok: true, probabilities: sampleProbabilities(sampleForecast()) },
    view.hourly.times,
  );
  const draw = (hour: number, units: UnitSystem = "metric") =>
    renderToStaticMarkup(
      <AccountUnits units={units}>
        <SnowField
          hourly={view.hourly}
          days={view.fieldDays}
          start={hour}
          startAsPhone={false}
          startWidth={936}
          startDays={7}
          startClosed={[]}
          elevation={view.elevation}
          probabilities={panel}
        />
      </AccountUnits>,
    );
  const html = draw(35);
  const ticks = [
    ...html.matchAll(/<text class="tick" x="[\d.]+" y="(-?[\d.]+)"[^>]*>([^<]+)</g),
  ].map((m) => ({ y: Number(m[1]) + 5, text: m[2]! }));

  it("GivenEveryChart_ThenItsTicksAreRoundAndInMetric", () => {
    const tops = ticks.filter(({ text }) => /\D$/.test(text)).map(({ text }) => text);
    expect(tops.map((text) => text.replace(/^-?[\d,]+\s?/, ""))).toEqual(
      expect.arrayContaining(["cm", "°C", "m", "km/h"]),
    );
    for (const { text } of ticks) {
      const number = Number(text.replace(/[^\d.-]/g, ""));
      expect(Number.isInteger(number), text).toBe(true);
    }
    expect(html).toContain("Freezing, 0°C");
    expect(html).not.toMatch(/″|°F|mph|\d ft\b/);
  });

  it("GivenTheSnowChart_ThenItsTicksSitWhereTheDataDoes", () => {
    const svg = html.slice(html.indexOf('class="pole"'), html.indexOf("Snowfall per 6 hours"));
    const dots = [...svg.matchAll(/<circle class="dot model-(\w+)" cx="[\d.]+" cy="([\d.]+)"/g)];
    const [low, high] = ticks.slice(0, 2);
    const perCm =
      (high!.y - low!.y) / (Number.parseFloat(high!.text) - Number.parseFloat(low!.text));
    const zero = low!.y - perCm * Number.parseFloat(low!.text);
    expect(dots.length).toBeGreaterThan(3);
    for (const [, key, cy] of dots) {
      const total = view.hourly.models.find((m) => m.key === key)!.snowTotal[35]!;
      expect((Number(cy) - zero) / perCm).toBeCloseTo(total * 2.54, 1);
    }
  });

  it("GivenTheStakeAtAnyHour_ThenEveryReadingHasRoomInItsLongestText", () => {
    const visible = (markup: string) =>
      textOf(markup, (_, tag) => tag === '<span class="visually-hidden">').replaceAll(
        "&#x27;",
        "'",
      );
    for (const hour of [0, 17, 35, 60, 101, 167]) {
      for (const held of draw(hour).matchAll(
        /<span class="held-now">((?:(?!held-now).)*?)<\/span>((?:<span class="held-longest"[^>]*><\/span>)+)/g,
      )) {
        const text = visible(held[1]!);
        const room = [...held[2]!.matchAll(/data-text="([^"]*)"/g)].map((m) => m[1]!.length);
        expect(text.length, `hour ${hour}: ${text}`).toBeLessThanOrEqual(Math.max(...room));
      }
    }
  });
});

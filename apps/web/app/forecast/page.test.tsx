import { readdirSync, readFileSync } from "node:fs";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { DangerBlock } from "./avalanche";
import { ModelCard, SnowField, StakeCard } from "./charts";
import ForecastPage, { metadata } from "./page";
import { AI_PLACEHOLDER, buildForecastView, formatTime, SAMPLE } from "./sample";
import { readingsAt } from "./stake";

const html = renderToStaticMarkup(<ForecastPage />);
const text = html.split(/<[^>]*>/).join("");

describe("ForecastPage", () => {
  it("GivenTheSample_WhenRendered_ThenShowsEverySectionInDesignOrder", () => {
    const headings = [...html.matchAll(/<h2 id="[^"]+">([^<]+)<\/h2>/g)].map((m) => m[1]);
    expect(headings).toEqual([
      "Avalanche danger",
      "Snow, hour by hour",
      "From the avalanche center",
      "Avalanche problems",
      "Snow by model",
      "Forecast discussion",
      "Sources",
    ]);
    expect(html).toContain("<h1>Grand Mesa</h1>");
    expect(text).toContain("models disagree on how much");
    expect(metadata.title).toContain("sample");
  });

  it("GivenTheFirstRender_WhenNoScriptHasRun_ThenTheStakeShowsFriday11PmReadings", () => {
    expect(html).toMatch(/<input[^>]*type="range"[^>]*aria-valuetext="Friday 11 PM"/);
    expect(html).toMatch(/<input[^>]*value="47"/);
    expect(html).toMatch(/<label class="row-heading" for="[^"]+">Snow stake hour<\/label>/);
    for (const reading of ["NBM 8.5", "ECMWF 4.6", "GEM 3.5", "GFS 3.1"]) {
      expect(text).toContain(reading);
    }
    expect(text).toContain("All models 2.1–8.5, middle 3.5");
    for (const reading of ["NBM 32°F", "ECMWF 35°F", "GEM 33°F", "GFS 29°F"]) {
      expect(text).toContain(reading);
    }
    expect(text).toContain("6 mph");
    expect(text).toContain("From the northwest, gusts 11");
  });

  it("GivenTheSample_WhenRendered_ThenShowsDangerQuoteAndSources", () => {
    expect(text).toContain("4 High, Above treeline");
    expect(text).toContain("3 Considerable, Below treeline");
    expect(text).toContain(
      "Colorado Avalanche Information Center. Expires Fri, Feb 20, 4:30 PM MST.",
    );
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
    expect(text).toContain("Weaker flow has set up across the region");
    expect(text).toContain("a glimmer of hope remains for more precip.");
    expect(text).toContain("Tomorrow: 3 Considerable above, near and below treeline.");
    expect(text).toContain("Ben Pritchett, Colorado Avalanche Information Center, Grand Mesa.");
    expect(text).toContain(AI_PLACEHOLDER);
    expect(text).toContain("Sample data");
    expect(text).toContain("Forecast elevation: 2,744 ft");
    expect(text).toContain("CC BY 4.0");
  });

  it("GivenTheSnowByModelTable_WhenRendered_ThenFridayMatchesTheDomainRoundedOnce", () => {
    const rows: Record<string, string[]> = Object.fromEntries(
      [...html.matchAll(/<tr><th scope="row">([^<]+)<\/th>(.*?)<\/tr>/g)].map((m) => [
        m[1]!,
        [...m[2]!.matchAll(/<td>(.*?)<\/td>/g)].map((c) => c[1]!.split(/<[^>]*>/).join("")),
      ]),
    );
    const friday = Object.fromEntries(Object.entries(rows).map(([k, v]) => [k, v[1]]));
    expect(friday).toEqual({
      NBM: "7.9",
      ECMWF: "4.2",
      GEM: "3.3",
      GFS: "3.1",
      GraphCast: "0.7",
      AIFS: "2.3",
      NAM: "3.1",
    });
    // NAM's run ends early Sunday: a dash that reads "no data", never 0.
    expect(rows.NAM!.slice(3)).toEqual(["—no data", "—no data"]);
  });

  it("GivenTheSample_WhenRendered_ThenLoadsNothingFromAnotherSite", () => {
    // Only plain links may point elsewhere: no scripts, styles, images or frames.
    expect(html).not.toMatch(/<(script|link|img|iframe|source|video|audio)\b/);
    expect(html).not.toMatch(/\bsrc="/);
    expect(html).not.toMatch(/url\(https?:/);
  });

  it("GivenNamMissingAfterItsRun_WhenRendered_ThenNothingShowsItAsZero", () => {
    expect(text).not.toMatch(/NAM 0/);
    expect(text).not.toMatch(/NaN|Infinity|undefined/);
  });

  it("GivenThePhoneServerRender_WhenRendered_ThenChartsFitTheColumnAndSetNoFontSizes", () => {
    const widths = [...html.matchAll(/<svg width="(\d+)"/g)].map((m) => Number(m[1]));
    expect(Math.max(...widths.filter((w) => w !== 150))).toBeLessThanOrEqual(328);
    expect(html).not.toMatch(/font-size/);
  });

  it("GivenTheDrawings_WhenRendered_ThenScreenReadersSkipThem", () => {
    const svgs = [...html.matchAll(/<svg[^>]*>/g)].map((m) => m[0]);
    expect(svgs.length).toBeGreaterThan(5);
    for (const svg of svgs) expect(svg).toContain('aria-hidden="true"');
  });
});

describe("snow field", () => {
  const view = buildForecastView(SAMPLE);

  it("GivenTheSnowChart_WhenDrawn_ThenLayersGoRangeSolidMiddleModelsNbmLastThenStake", () => {
    const out = renderToStaticMarkup(
      <SnowField hourly={view.hourly} days={view.days} start={47} />,
    );
    const snow = out.slice(out.indexOf(">Snow total<"), out.indexOf(">Temperature<"));
    const order = [
      'class="range"',
      'class="solid"',
      'class="middle"',
      'class="line model-gfs"',
      'class="line model-gem"',
      'class="line model-ecmwf"',
      'class="line model-nbm"',
      'class="pole"',
      'class="dot model-nbm"',
    ].map((mark) => snow.indexOf(mark));
    expect(order.every((at) => at >= 0)).toBe(true);
    expect([...order].sort((a, b) => a - b)).toEqual(order);
    expect(snow).toContain("Every model has this");
  });

  it("GivenTheStakeCard_WhenDrawn_ThenNamesEachModelHighestFirstAndSkipsScreenReaders", () => {
    const models = readingsAt(view.hourly, 47).temperature.models;
    const draw = (hour: number) =>
      renderToStaticMarkup(
        <StakeCard frame={{ width: 1000, x: (h) => h * 10, hour }} label="Friday 11 PM">
          <ModelCard models={models} unit="°F" />
        </StakeCard>,
      );
    const out = draw(47);
    expect(out.split(/<[^>]*>/).join("")).toBe("Friday 11 PMECMWF35°FGEM33°FNBM32°FGFS29°F");
    expect(out).toMatch(/^<div class="stake-card" aria-hidden="true"/);
    expect(out).toContain("left:484px");
    expect(draw(95)).toContain("right:64px");
  });

  it("GivenEachWidth_WhenDrawn_ThenEveryChartHasOneCardAndPhonesHaveNone", () => {
    const cards = (hour: number, startAsPhone: boolean) =>
      renderToStaticMarkup(
        <SnowField
          hourly={view.hourly}
          days={view.days}
          start={hour}
          startAsPhone={startAsPhone}
        />,
      )
        .split('<div class="stake-card"')
        .slice(1)
        .map((part) =>
          part
            .slice(part.indexOf(">") + 1, part.indexOf("</div>"))
            .split(/<[^>]*>/)
            .filter(Boolean),
        );
    expect(cards(35, true)).toEqual([]);
    const [snow, temperature, water, wind, ...rest] = cards(35, false);
    expect(rest).toEqual([]);
    expect(snow).toEqual([
      "Friday 11 AM",
      "NBM",
      "5.8 in",
      "ECMWF",
      "3.2 in",
      "GFS",
      "2.2 in",
      "GEM",
      "1.7 in",
    ]);
    expect(temperature).toHaveLength(9);
    expect(water).toEqual(["Friday 11 AM", "0.02 in snow", "0.01 in rain"]);
    expect(wind).toEqual(["Friday 11 AM", "Wind 7 mph", "Gusts 24"]);
  });

  it("GivenNoModelHasAnyValue_WhenDrawn_ThenShowsDashesAndNoBrokenShapes", () => {
    const { hourly } = view;
    const blank = <T,>(values: T[]) => values.map(() => null);
    const out = renderToStaticMarkup(
      <SnowField
        days={view.days}
        start={0}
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
    expect(out).not.toMatch(/NaN|Infinity/);
    expect(out).toContain("gusts not given");
    expect(out).toContain("Direction not given");
    expect(out.match(/no data/g)!.length).toBeGreaterThanOrEqual(8);
    expect(out).not.toContain('class="dot');
  });
});

describe("forecast parts", () => {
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

  it("GivenAnIsoTime_WhenFormatted_ThenReadsInColoradoTime", () => {
    expect(formatTime("2026-02-19T23:30:00+00:00")).toBe("Thu, Feb 19, 4:30 PM MST");
  });
});

describe("fonts", () => {
  it("GivenTheAppFonts_WhenListed_ThenOnlySofiaSansShipsAndNoBarlow", () => {
    const fonts = readdirSync(new URL("../fonts", import.meta.url));
    expect(fonts.sort()).toEqual([
      "OFL.txt",
      "sofia-sans-latin-wght-normal.woff2",
      "sofia-sans-semi-condensed-latin-wght-normal.woff2",
    ]);
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(css).not.toMatch(/barlow/i);
    expect(css).not.toMatch(/url\(https?:|@import/);
  });
});

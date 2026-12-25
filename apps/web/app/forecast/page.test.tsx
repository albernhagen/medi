import { readdirSync, readFileSync } from "node:fs";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import ForecastArea from "../@area/forecast/page";
import { DangerBlock } from "./avalanche";
import { ModelCard, SnowField, StakeCard } from "./charts";
import { Discussion } from "./discussion";
import { discussionSections, type ApiForecast, type ForecastState } from "./forecast";
import { ForecastScreen } from "./forecast-screen";
import ForecastPage, { metadata } from "./page";
import { SAMPLE, sampleForecast } from "./sample";
import { readingsAt } from "./stake";
import { buildForecastView, formatTime } from "./view";

const forecast = sampleForecast();
/** Within the hour after the sample's fetch time, so the page doesn't call the data old. */
const NOW = new Date("2026-02-20T00:30:00Z");
const input = { latitude: "39.11539", longitude: "-107.65840" };

const screen = (state: ForecastState, now = NOW) =>
  renderToStaticMarkup(<ForecastScreen state={state} now={now} />);
const ready = (f: ApiForecast = forecast, now = NOW) =>
  screen({ status: "ready", input, forecast: f }, now);
const plain = (html: string) => html.split(/<[^>]*>/).join("");

const html = ready();
const text = plain(html);

describe("ForecastPage and its area header slot", () => {
  const render = async (respond: () => Promise<Response>) => {
    vi.stubEnv("MEDI_API_URL", "http://api:8080");
    vi.stubGlobal("fetch", vi.fn(respond));
    vi.spyOn(console, "error").mockImplementation(() => {});
    try {
      const searchParams = Promise.resolve(input);
      const page = renderToStaticMarkup(await ForecastPage({ searchParams }));
      return { page: plain(page), area: await ForecastArea({ searchParams }) };
    } finally {
      vi.unstubAllEnvs();
      vi.unstubAllGlobals();
      vi.restoreAllMocks();
    }
  };

  it.each([
    ["times out", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
    ["answers 502", () => Promise.resolve(new Response("{}", { status: 502 }))],
  ])("GivenTheApi %s_WhenBothRender_ThenThePageSaysSoAndTheHeaderIsEmpty", async (_name, api) => {
    const { page, area } = await render(api);
    expect(page).toContain("didn&#x27;t load");
    expect(area).toBeNull();
  });

  it("GivenTheApiAnswers_WhenBothRender_ThenBothNameThePoint", async () => {
    const { page, area } = await render(() =>
      Promise.resolve(new Response(JSON.stringify(sampleForecast()))),
    );
    expect(page).toContain("Grand Mesa");
    expect(area?.props.area.name).toBe("Grand Mesa");
  });
});

describe("ForecastPage", () => {
  it("GivenALiveForecast_WhenRendered_ThenShowsTheFieldTableAndSourcesInDesignOrder", () => {
    const headings = [...html.matchAll(/<h2 id="[^"]+">([^<]+)<\/h2>/g)].map((m) => m[1]);
    expect(headings).toEqual(["Snow, hour by hour", "Snow by model", "Sources"]);
    expect(html).toContain("<h1>Grand Mesa</h1>");
    expect(text).toContain("Mesa County, Colorado, United States");
    expect(text).toContain("models disagree on how much");
    expect(metadata.title).toBe("Forecast | Medi");
  });

  it("GivenTheLivePage_WhenRendered_ThenHasNoSampleDangerRatingPlaceholderOrDiscussion", () => {
    expect(text).not.toMatch(/sample|placeholder|Avalanche|treeline|Considerable|discussion/i);
    expect(html).not.toMatch(/danger-/);
    expect(html).not.toContain("forecast.weather.gov");
    expect(html).not.toContain("avalanche.state.co.us");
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

  it("GivenSevenModels_WhenRendered_ThenTheKeyAndShadingNameThemAll", () => {
    expect(text).toContain(
      "Shading: lowest to highest of NBM, ECMWF, GEM, GFS, GraphCast, AIFS and NAM.",
    );
    expect(text).toContain("Open-Meteo: NBM, ECMWF, GEM, GFS, GraphCast, AIFS and NAM hourly");
  });

  it("GivenOnlySomeModelsCameBack_WhenRendered_ThenNamesOnlyThose", () => {
    const keep = new Set(["NcepNbmConus", "GfsSeamless", "NcepNamConus"]);
    const fewer: ApiForecast = {
      ...forecast,
      models: forecast.models.filter((m) => keep.has(m.id)),
      hourly: {
        ...forecast.hourly,
        models: forecast.hourly.models.filter((m) => keep.has(m.model)),
      },
      daily: { ...forecast.daily, models: forecast.daily.models.filter((m) => keep.has(m.model)) },
    };
    const out = plain(ready(fewer));
    expect(out).toContain("Shading: lowest to highest of NBM, GFS and NAM.");
    expect(out).toContain("Open-Meteo: NBM, GFS and NAM hourly forecasts.");
    expect(out).not.toMatch(/ECMWF|GEM|GraphCast|AIFS|seven/);
    const key = ready(fewer).match(/<ul class="model-key"[^>]*>(.*?)<\/ul>/)![1]!;
    expect(key).toContain("model-nbm");
    expect(key).toContain("model-gfs");
    expect(key).not.toMatch(/model-(ecmwf|gem|other)/);
  });

  it("GivenTheSnowByModelTable_WhenRendered_ThenFridayMatchesTheDomainRoundedOnce", () => {
    const rows: Record<string, string[]> = Object.fromEntries(
      [...html.matchAll(/<tr><th scope="row">([^<]+)<\/th>(.*?)<\/tr>/g)].map((m) => [
        m[1]!,
        [...m[2]!.matchAll(/<td>(.*?)<\/td>/g)].map((c) => plain(c[1]!)),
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
    // NAM's run ends early Sunday: the API marks Sunday partial, so a dash, never the partial sum.
    expect(rows.NAM!.slice(3)).toEqual(["—no data", "—no data"]);
  });

  it("GivenAModelDayMarkedPartial_WhenRendered_ThenItsTotalIsADash", () => {
    const partial: ApiForecast = {
      ...forecast,
      daily: {
        ...forecast.daily,
        models: forecast.daily.models.map((m) =>
          m.model === "NcepNbmConus" ? { ...m, partial: m.partial.map((_, i) => i === 1) } : m,
        ),
      },
    };
    const nbm = ready(partial).match(/<tr><th scope="row">NBM<\/th>(.*?)<\/tr>/)![1]!;
    const cells = [...nbm.matchAll(/<td>(.*?)<\/td>/g)].map((c) => plain(c[1]!));
    expect(cells[1]).toBe("—no data");
    expect(cells[0]).not.toBe("—no data");
  });

  it("GivenAPointOutsideMountainTime_WhenRendered_ThenTimesAreInItsOwnZone", () => {
    const whistler: ApiForecast = {
      ...forecast,
      point: { ...forecast.point, name: "Whistler", timeZone: "America/Vancouver" },
      fetchedAt: "2026-02-19T18:00:00Z",
    };
    const out = plain(ready(whistler, new Date("2026-02-19T20:00:00Z")));
    expect(out).toContain(
      "This data was fetched from Open-Meteo Thu, Feb 19, 10:00 AM PST, more than an hour ago.",
    );
    expect(out).toContain("Times are in America/Vancouver.");
    expect(out).not.toMatch(/MST|America\/Denver/);
  });

  it("GivenFreshData_WhenRendered_ThenSaysNothingAboutItsAge", () => {
    expect(text).not.toContain("more than an hour ago");
  });

  it("GivenForecastData_WhenRendered_ThenCreditsOpenMeteoWithTheLicence", () => {
    expect(text).toContain("Weather data by Open-Meteo.com, CC BY 4.0.");
    expect(html).toContain('<a href="https://open-meteo.com/" rel="noreferrer">Open-Meteo.com</a>');
    expect(html).toContain(
      '<a href="https://creativecommons.org/licenses/by/4.0/" rel="noreferrer">CC BY 4.0</a>',
    );
  });

  it("GivenThePage_WhenRendered_ThenLoadsNothingFromAnotherSite", () => {
    // Only plain links may point elsewhere: no scripts, styles, images or frames.
    expect(html).not.toMatch(/<(script|link|img|iframe|source|video|audio)\b/);
    expect(html).not.toMatch(/\bsrc="/);
    expect(html).not.toMatch(/url\(https?:/);
  });

  it("GivenNamMissingAfterItsRun_WhenRendered_ThenNothingShowsItAsZero", () => {
    expect(text).not.toMatch(/NAM 0/);
    expect(text).not.toMatch(/NaN|Infinity|undefined|null/);
  });

  it("GivenThePhoneServerRender_WhenRendered_ThenChartsFitTheColumnAndSetNoFontSizes", () => {
    const widths = [...html.matchAll(/<svg width="(\d+)"/g)].map((m) => Number(m[1]));
    expect(Math.max(...widths)).toBeLessThanOrEqual(328);
    expect(html).not.toMatch(/font-size/);
  });

  it("GivenAWeekInTheTable_WhenOnAPhone_ThenOnlyFiveDaysShowSoNothingScrollsSideways", () => {
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    const phone = css.slice(css.lastIndexOf("@media (max-width: 700px)"));
    expect(phone).toMatch(/\.snow-table \.day-late \{\s*display: none;/);
  });

  it("GivenTheDrawings_WhenRendered_ThenScreenReadersSkipThem", () => {
    const svgs = [...html.matchAll(/<svg[^>]*>/g)].map((m) => m[0]);
    expect(svgs.length).toBeGreaterThanOrEqual(5);
    for (const svg of svgs) expect(svg).toContain('aria-hidden="true"');
  });
});

describe("other states", () => {
  const failed = (failure: "not_covered" | "daily_limit" | "unavailable") =>
    plain(screen({ status: "failed", input, failure }));

  it("GivenEachFailure_WhenRendered_ThenShowsADifferentMessageAndTheForm", () => {
    const notCovered = failed("not_covered");
    const limit = failed("daily_limit");
    const down = failed("unavailable");
    expect(notCovered).toContain(
      "Medi&#x27;s weather forecast doesn&#x27;t cover this point. It covers the US and Canada only.",
    );
    expect(limit).toContain(
      "Medi has used all of today&#x27;s weather data calls. Try again tomorrow",
    );
    expect(down).toContain(
      "Medi couldn&#x27;t reach the forecast service. Try again in a few minutes",
    );
    expect(new Set([notCovered, limit, down]).size).toBe(3);
    for (const out of [notCovered, limit, down]) {
      expect(out).toContain("Show forecast");
      expect(out).not.toMatch(/Grand Mesa|sample/i);
    }
  });

  it("GivenNoPoint_WhenRendered_ThenShowsTheFormNotTheSample", () => {
    const out = screen({ status: "form", input: { latitude: "", longitude: "" }, errors: {} });
    expect(out).toMatch(/<form [^>]*action="\/forecast" method="get"/);
    expect(plain(out)).not.toMatch(/Grand Mesa|sample|Snow by model/i);
  });

  it("GivenABadPoint_WhenRendered_ThenTheFormShowsTheErrorAndKeepsTheInput", () => {
    const out = screen({
      status: "form",
      input: { latitude: "91", longitude: "-107" },
      errors: { latitude: "Enter a latitude from -90 to 90, for example 39.115." },
    });
    expect(out).toContain('value="91"');
    expect(out).toContain('aria-invalid="true"');
    expect(plain(out)).toContain("Enter a latitude from -90 to 90");
  });

  it("GivenNoModelHasData_WhenRendered_ThenShowsTheEmptyState", () => {
    const empty: ApiForecast = {
      ...forecast,
      models: [],
      hourly: { times: [], models: [] },
      daily: { dates: [], models: [] },
    };
    const out = plain(ready(empty));
    expect(out).toContain("No forecast data");
    expect(out).toContain("No weather model has data for this point right now.");
  });

  it("GivenNoPointInTheAddress_WhenThePageRenders_ThenShowsTheFormWithoutCallingTheApi", async () => {
    const page = await ForecastPage({ searchParams: Promise.resolve({ latitude: ["", "x"] }) });
    const out = renderToStaticMarkup(page);
    expect(out).toContain("<h1>Forecast</h1>");
    expect(out).toMatch(/<form [^>]*action="\/forecast" method="get"/);
  });
});

describe("snow field", () => {
  const view = buildForecastView(forecast, NOW);

  it("GivenTheSnowChart_WhenDrawn_ThenLayersGoRangeSolidMiddleModelsNbmLastThenStake", () => {
    const out = renderToStaticMarkup(
      <SnowField hourly={view.hourly} days={view.fieldDays} start={47} />,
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
          days={view.fieldDays}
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
        days={view.fieldDays}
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

  it("GivenAnIsoTimeAndAZone_WhenFormatted_ThenReadsInThatZone", () => {
    expect(formatTime("2026-02-19T23:30:00+00:00", "America/Denver")).toBe(
      "Thu, Feb 19, 4:30 PM MST",
    );
    expect(formatTime("2026-02-19T23:30:00+00:00", "America/Toronto")).toBe(
      "Thu, Feb 19, 6:30 PM EST",
    );
    expect(formatTime("2026-02-19T23:30:00+00:00", "Not/AZone")).toBe("Thu, Feb 19, 11:30 PM UTC");
  });

  it("GivenTheSampleDiscussion_WhenRendered_ThenShowsEverySectionWordForWord", () => {
    const out = renderToStaticMarkup(
      <Discussion
        discussion={{
          office: "GJT",
          issued: "Thu, Feb 19, 1:25 PM MST",
          url: "https://forecast.weather.gov/product.php?site=GJT&issuedby=GJT&product=AFD",
          sections: discussionSections(SAMPLE.discussion.productText),
        }}
      />,
    );
    expect(out).toContain('<h2 id="discussion-heading">Forecast discussion</h2>');
    expect(plain(out)).toContain("Weaker flow has set up across the region");
    expect(out).toContain("Original discussion");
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

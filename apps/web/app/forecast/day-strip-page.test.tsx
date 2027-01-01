import { readFileSync } from "node:fs";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { SnowField } from "./charts";
import { DayStrip } from "./day-strip-view";
import { toDayCards } from "./day-strip";
import { ForecastScreen } from "./forecast-screen";
import { sampleForecast, withRunEnding } from "./sample";
import { buildForecastView } from "./view";

// The area page's header and sub nav read the app router, which only Next.js mounts.
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {}, replace: () => {} }),
}));

const forecast = sampleForecast();
const NOW = new Date("2026-02-20T00:30:00Z");
const input = { latitude: "39.11539", longitude: "-107.65840" };
const page = (f = forecast) =>
  renderToStaticMarkup(
    <ForecastScreen state={{ status: "ready", input, forecast: f }} now={NOW} />,
  );
const plain = (html: string) => html.split(/<[^>]*>/).join("");
const strip = (html: string) =>
  html.slice(
    html.indexOf('<section id="days" class="day-strip"'),
    html.indexOf("</section>", html.indexOf('<section id="days" class="day-strip"')),
  );
const cards = (html: string) => strip(html).split('<div class="day-card">').slice(1);
/** Whether the card is the stake's day. */
const isMarked = (card: string) => /^<a [^>]*class="day-card-press" aria-current="true"/.test(card);

describe("the 14-day strip on the forecast page", () => {
  const html = page();

  it("GivenAForecast_WhenThePageShows_ThenItHasOneCardPerCoveredDayAfterTheStorm", () => {
    expect(html).toContain('<h2 id="day-strip-heading">14 days, day by day</h2>');
    expect(cards(html)).toHaveLength(forecast.daily.dates.length);
    // After the danger and the storm.
    expect(html.indexOf('class="next-storm"')).toBeLessThan(html.indexOf('class="day-strip"'));
    // What explains it is closed, above the days; the sun's times stay in view.
    expect(strip(html)).toMatch(
      /<h2 [^>]*>[^<]*<\/h2><details class="how-to-read"><summary>How to read this<\/summary><div class="how-to-read-body"><p>Later days have fewer models, so their range narrows because models drop out, not because they agree\.<\/p><p>The bar is that day’s snow: solid to the lowest model, lighter to the highest, and every day is on the same scale, 0 to 10″\.<\/p><\/div><\/details><p class="note quiet sun-times">Today the sun rises at 7:02 AM and sets at 5:48 PM\.<\/p><ol/,
    );
  });

  it("GivenADayCard_WhenShown_ThenItHasTheDateSnowAndBarSkyTempsGustAndModelCount", () => {
    const friday = cards(html).find((c) => c.includes("Friday, February 20"))!;
    const card = toDayCards(forecast).find((c) => c.date === "2026-02-20")!;
    const text = plain(friday);
    expect(text).toContain("Fri");
    expect(text).toContain("Feb 20");
    expect(text).toContain(card.snowText);
    expect(friday).toContain('class="day-card-bar"');
    // From zero: the lighter part to the high end, with the solid part to the low end over it.
    const { low, high } = card.bar!;
    expect(friday).toContain(
      `<span class="day-card-bar-high" style="width:${high}%"></span>` +
        `<span class="day-card-bar-low" style="width:${low}%"></span>`,
    );
    expect(text).toContain("Snow.");
    expect(text).toContain(`High ${Math.round(card.highF!)}°F, low ${Math.round(card.lowF!)}°F.`);
    expect(text).toContain(`Gusts ${Math.round(card.gustMph!)} mph`);
    expect(text).toContain(`${card.models} of ${card.of} models`);
  });

  it("GivenASnowyDay_WhenShown_ThenTheCardHasTheSnowTypeInAButtonOfItsOwnAndNoRatioOrWater", () => {
    const friday = cards(html).find((c) => c.includes("Friday, February 20"))!;
    // The day's link, then the word's button: one inside the other is not valid HTML.
    expect(friday.match(/<\/?(?:a|button)\b/g)).toEqual(["<a", "</a", "<button", "</button"]);
    expect(friday).toMatch(/class="snow-type-word"[^>]*>.*?Dense<\/button>/);
    // The numbers are only the word's hidden description until it is pressed.
    const shown = plain(friday.replace(/<span id="[^"]*" hidden="">[^<]*<\/span>/, ""));
    expect(shown).not.toMatch(/water|to 1/);
    const thursday = cards(html).find((c) => c.includes("Thursday, February 19"))!;
    expect(thursday).not.toContain("snow-type");
  });

  it("GivenACard_WhenReadAloud_ThenItsLinkIsDescribedByTheRestOfTheDay", () => {
    const friday = cards(html).find((c) => c.includes("Friday, February 20"))!;
    const id = /aria-describedby="([^"]+)"/.exec(friday)![1];
    expect(friday).toContain(`<span id="${id}" class="day-card-rest">`);
  });

  it("GivenABigDay_WhenShown_ThenTheSentenceNamesTheScalesNewTop", () => {
    const big = {
      ...forecast,
      daily: {
        ...forecast.daily,
        models: forecast.daily.models.map((m) => ({
          ...m,
          snowfall: m.snowfall.map((v, d) => (d === 1 ? 16 : v)),
        })),
      },
    };
    expect(plain(strip(page(big)))).toContain("every day is on the same scale, 0 to 20″.");
  });

  it("GivenAModelsPartialDay_WhenShown_ThenThatCardCountsOneModelFewer", () => {
    const ended = withRunEnding(forecast, "GfsSeamless", 30);
    const counts = cards(page(ended)).map((c) =>
      plain(c)
        .match(/(\d+) of (\d+) models/)!
        .slice(1),
    );
    const all = String(forecast.models.length);
    expect(counts[0]).toEqual([all, all]);
    expect(counts[1]).toEqual([String(forecast.models.length - 1), all]);
  });

  it("GivenTheStakeStartsOnFriday_WhenThePageShows_ThenOnlyFridaysCardIsMarked", () => {
    const pressed = cards(html).filter(isMarked);
    expect(pressed).toHaveLength(1);
    expect(pressed[0]).toContain("Friday, February 20");
    expect(cards(html)).toHaveLength(forecast.daily.dates.length);
  });

  it("GivenTheStakeOnAnotherDay_WhenTheStripShows_ThenThatDaysCardIsMarked", () => {
    const view = buildForecastView(forecast, NOW);
    const html = renderToStaticMarkup(
      <DayStrip cards={view.dayCards} sun={view.sunTimes} chosen="2026-02-22" query="" />,
    );
    const pressed = cards(html).filter(isMarked);
    expect(pressed).toHaveLength(1);
    expect(pressed[0]).toContain("Sunday, February 22");
  });

  it("GivenAForecast_WhenThePageShows_ThenTheSnowFieldHasNoSnowByDayRow", () => {
    expect(html).not.toContain("Snow by day");
    expect(html).not.toContain("day-ranges");
    const view = buildForecastView(forecast, NOW);
    const field = renderToStaticMarkup(
      <SnowField hourly={view.hourly} days={view.fieldDays} start={0} />,
    );
    expect(field).not.toContain("Snow by day");
  });

  it("GivenNoModelCoversAnyDay_WhenThePageShows_ThenThereIsNoStrip", () => {
    const none = {
      ...forecast,
      daily: {
        ...forecast.daily,
        models: forecast.daily.models.map((m) => ({ ...m, partial: m.partial.map(() => true) })),
      },
    };
    expect(page(none)).not.toContain("day-strip");
  });
});

describe("the strip's layout", () => {
  const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
  const overview = readFileSync(new URL("./overview.css", import.meta.url), "utf8");
  const phone = overview.slice(overview.indexOf("@media (max-width: 700px)"));
  const rule = (media: string, selector: string, sheet = css) => {
    const block = media ? sheet.slice(sheet.indexOf(media)) : sheet;
    const at = block.indexOf(`${selector} {`);
    return block.slice(at, block.indexOf("}", at));
  };

  it("GivenEachWidth_WhenLaidOut_Then7AcrossAboveA1000PxAndOneRowADayOnAPhone", () => {
    expect(rule("", ".day-cards")).toContain("repeat(7, minmax(0, 1fr))");
    expect(rule("", ".forecast .day-cards", phone)).toContain("minmax(0, 1fr);");
    expect(rule("", ".forecast .day-card", phone)).toContain("min-height: 48px");
    // The date and snow give way to the sky and the temperatures, so a row never pushes the page
    // sideways, and the light's long text is left out of the columns' widths (MEDI-661).
    expect(rule("", ".forecast .day-card", phone)).toContain(
      "grid-template-columns: minmax(0, 23fr) minmax(max-content, 12fr) minmax(max-content, 8fr)",
    );
    expect(rule("", ".forecast .day-card-light", phone)).toContain("contain: inline-size");
    expect(rule("", ".day-card")).toContain("overflow-wrap: anywhere");
  });

  // Overview is held to 1,600 px at 1280 px wide (MEDI-707), and a line of their own would break that.
  it("GivenSunTimesAbove1000Px_WhenLaidOut_ThenTheyShareTheHeadingsLineAndAddNoHeight", () => {
    const from = overview.indexOf("@media (min-width: 1001px)");
    const wide = overview.slice(from, overview.indexOf("\n}\n", from));
    expect(from).toBeGreaterThan(overview.indexOf("@media (min-width: 701px)"));
    expect(rule("", ".forecast .day-strip:has(> .sun-times)", wide)).toContain(
      "grid-template-columns: auto minmax(0, 1fr) auto;",
    );
    const sun = rule("", ".forecast .day-strip > .sun-times", wide);
    expect(sun).toContain("grid-column: 3;");
    // As tall as the heading's line, so the row doesn't grow.
    expect(rule("", ".day-strip > h2", overview)).toContain("line-height: 44px");
    expect(sun).toContain("line-height: 44px");
  });

  it("GivenACard_WhenLaidOut_ThenItIsAtLeast44PxTallWithAPressedBorderInTheLinkColour", () => {
    expect(rule("", ".day-card")).toContain("min-height: 44px");
    expect(rule("", '.day-card:has(> [aria-current="true"])')).toContain(
      "border: 2px solid var(--link)",
    );
    // Colours come from the theme tokens, so light and dark both follow.
    expect(rule("", ".day-card")).toContain("color: var(--ink)");
    expect(rule("", ".day-card")).toContain("border: 1px solid var(--rule)");
    // The link covers the whole card.
    expect(rule("", ".day-card-press::after")).toContain("inset: 0");
  });

  it("GivenABar_WhenLaidOut_ThenBothPartsStartAtZeroAndTheRangeIsTheLighterOne", () => {
    expect(rule("", ".day-card-bar > span")).toContain("left: 0;");
    expect(rule("", ".day-card-bar > span")).toContain("background: var(--link);");
    expect(rule("", ".day-card-bar > .day-card-bar-high")).toContain(
      "background: color-mix(in srgb, var(--link) 70%, var(--rule));",
    );
  });

  // WCAG 1.4.11: the lighter part has to stand out from its track in both themes.
  it("GivenEachTheme_WhenTheLighterPartIsMixed_ThenItIsAtLeast3To1AgainstTheTrack", () => {
    const channels = (hex: string) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
    const luminance = (rgb: number[]) => {
      const [r, g, b] = rgb.map((c) => {
        const v = c / 255;
        return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
      });
      return 0.2126 * r! + 0.7152 * g! + 0.0722 * b!;
    };
    // The light values, and the dark ones (tokens.test.ts holds both dark blocks to the same).
    for (const theme of [":root", ':root[data-theme="dark"]']) {
      const block = rule("", theme);
      const token = (name: string) =>
        channels(new RegExp(`--${name}: (#\\w{6});`).exec(block)![1]!);
      const track = token("rule");
      const mixed = token("link").map((c, i) => 0.7 * c + 0.3 * track[i]!);
      const [under, over] = [luminance(track), luminance(mixed)].sort((a, b) => a - b);
      expect((over! + 0.05) / (under! + 0.05), theme).toBeGreaterThanOrEqual(3);
    }
  });

  it("GivenTheSnowTypeLine_WhenOpen_ThenItIsAsWideAsItsCardSoNothingScrollsSideways", () => {
    expect(rule("", ".day-card")).toContain("position: relative");
    const line = rule("", ".snow-type-line");
    expect(line).toContain("position: absolute");
    expect(line).toMatch(/right: 0;\s+left: 0;/);
    expect(line).toContain("background: var(--raised)");
    // The word sits above the card's own link, with a target of at least 44 px both ways (MEDI-650).
    expect(rule("", ".snow-type-word")).toContain("z-index: 1");
    expect(rule("", ".snow-type-word::before")).toContain(
      "inset: -10px min(0px, (100% - 44px) / 2)",
    );
  });
});

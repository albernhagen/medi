import { readFileSync } from "node:fs";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { SnowField } from "./charts";
import { DayStrip } from "./day-strip-view";
import { toDayCards } from "./day-strip";
import { ForecastScreen } from "./forecast-screen";
import { sampleForecast, withRunEnding } from "./sample";
import { StakeLinkProvider } from "./stake-link";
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
/** Whether the card's first button, the one that moves the stake, is pressed. */
const isPressed = (card: string) =>
  card.startsWith('<button type="button" class="day-card-press" aria-pressed="true"');

describe("the 14-day strip on the forecast page", () => {
  const html = page();

  it("GivenAForecast_WhenThePageShows_ThenItHasOneCardPerCoveredDayAfterTheStorm", () => {
    expect(html).toContain('<h2 id="day-strip-heading">14 days, day by day</h2>');
    expect(cards(html)).toHaveLength(forecast.daily.dates.length);
    // Between the top section and the forecasters' words and the field.
    expect(html.indexOf('class="next-storm"')).toBeLessThan(html.indexOf('class="day-strip"'));
    expect(plain(strip(html))).toContain(
      "range narrows because models drop out, not because they agree; today the sun rises at 7:02 AM and sets at 5:48 PM.",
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
    expect(friday).toMatch(/style="left:[\d.]+%;width:[\d.]+%"/);
    expect(text).toContain("Snow.");
    expect(text).toContain(`High ${Math.round(card.highF!)}°F, low ${Math.round(card.lowF!)}°F.`);
    expect(text).toContain(`Gusts ${Math.round(card.gustMph!)} mph`);
    expect(text).toContain(`${card.models} of ${card.of} models`);
  });

  it("GivenASnowyDay_WhenShown_ThenTheCardHasTheSnowTypeInAButtonOfItsOwnAndNoRatioOrWater", () => {
    const friday = cards(html).find((c) => c.includes("Friday, February 20"))!;
    // Two buttons side by side: one inside the other is not valid HTML.
    expect(friday.match(/<\/?button/g)).toEqual(["<button", "</button", "<button", "</button"]);
    expect(friday).toMatch(/class="snow-type-word"[^>]*>.*?Dense<\/button>/);
    // The numbers are only the word's hidden description until it is pressed.
    const shown = plain(friday.replace(/<span id="[^"]*" hidden="">[^<]*<\/span>/, ""));
    expect(shown).not.toMatch(/water|to 1/);
    const thursday = cards(html).find((c) => c.includes("Thursday, February 19"))!;
    expect(thursday).not.toContain("snow-type");
  });

  it("GivenACard_WhenReadAloud_ThenItsButtonIsDescribedByTheRestOfTheDay", () => {
    const friday = cards(html).find((c) => c.includes("Friday, February 20"))!;
    const id = /aria-describedby="([^"]+)"/.exec(friday)![1];
    expect(friday).toContain(`<span id="${id}" class="day-card-rest">`);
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

  it("GivenTheStakeStartsOnFriday_WhenThePageShows_ThenOnlyFridaysCardIsPressed", () => {
    const pressed = cards(html).filter(isPressed);
    expect(pressed).toHaveLength(1);
    expect(pressed[0]).toContain("Friday, February 20");
    expect(cards(html)).toHaveLength(forecast.daily.dates.length);
  });

  it("GivenTheStakeOnAnotherDay_WhenTheStripShows_ThenThatDaysCardIsPressed", () => {
    const view = buildForecastView(forecast, NOW);
    const html = renderToStaticMarkup(
      <StakeLinkProvider initialDate="2026-02-22">
        <DayStrip cards={view.dayCards} note={view.stripNote} />
      </StakeLinkProvider>,
    );
    const pressed = cards(html).filter(isPressed);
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
  const rule = (media: string, selector: string) => {
    const block = media ? css.slice(css.indexOf(media)) : css;
    const at = block.indexOf(`${selector} {`);
    return block.slice(at, block.indexOf("}", at));
  };

  it("GivenEachWidth_WhenLaidOut_Then7AcrossAboveA1000PxAnd2AcrossAt360Px", () => {
    expect(rule("", ".day-cards")).toContain("repeat(7, minmax(0, 1fr))");
    expect(rule("@media (max-width: 480px)", ".day-cards")).toContain("repeat(2, minmax(0, 1fr))");
    // minmax(0, …) lets a card shrink below its text, so 2 cards never push the page sideways.
    expect(rule("", ".day-card")).toContain("overflow-wrap: anywhere");
  });

  it("GivenACard_WhenLaidOut_ThenItIsAtLeast44PxTallWithAPressedBorderInTheLinkColour", () => {
    expect(rule("", ".day-card")).toContain("min-height: 44px");
    expect(rule("", '.day-card:has(> [aria-pressed="true"])')).toContain(
      "border: 2px solid var(--link)",
    );
    // Colours come from the theme tokens, so light and dark both follow.
    expect(rule("", ".day-card")).toContain("color: var(--ink)");
    expect(rule("", ".day-card")).toContain("border: 1px solid var(--rule)");
    // The first button covers the whole card.
    expect(rule("", ".day-card-press::after")).toContain("inset: 0");
  });

  it("GivenTheSnowTypeLine_WhenOpen_ThenItIsAsWideAsItsCardSoNothingScrollsSideways", () => {
    expect(rule("", ".day-card")).toContain("position: relative");
    const line = rule("", ".snow-type-line");
    expect(line).toContain("position: absolute");
    expect(line).toMatch(/right: 0;\s+left: 0;/);
    expect(line).toContain("background: var(--raised)");
    // The word sits above the card's own button, with a 44 px target.
    expect(rule("", ".snow-type-word")).toContain("z-index: 1");
    expect(rule("", ".snow-type-word::before")).toContain("inset: -10px 0");
  });
});

// The Light line on the day cards and the Light strip in the hourly charts (MEDI-661), drawn as the
// page draws them. The rule is tested in light.test.ts.
import { readFileSync } from "node:fs";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { SnowField } from "./charts";
import { DayStrip } from "./day-strip-view";
import type { ApiForecast } from "./forecast";
import { ForecastScreen } from "./forecast-screen";
import { LIGHT_WORDS, LIGHTS, type HourLight } from "./light";
import { sampleForecast } from "./sample";
import { buildForecastView } from "./view";

// The page's header reads the app router, which only Next.js mounts.
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {} }),
}));

const NOW = new Date("2026-02-20T00:30:00Z");
const forecast = sampleForecast();
const view = buildForecastView(forecast, NOW);
const visible = (html: string) =>
  html
    .replace(/<span class="visually-hidden">[^<]*<\/span>/g, "")
    .split(/<[^>]*>/)
    .join("");

describe("the Light line on a day card", () => {
  const cards = (f: ApiForecast) =>
    renderToStaticMarkup(
      <DayStrip cards={buildForecastView(f, NOW).dayCards} sun={null} chosen={null} query="" />,
    )
      .split('<div class="day-card">')
      .slice(1);
  /** Each model with cloud data at its own value all day, and no point values. */
  const withCloud = (cloud: (model: number) => number | undefined): ApiForecast => {
    const { conditions: _dropped, ...rest } = forecast;
    void _dropped;
    return {
      ...rest,
      hourly: {
        ...forecast.hourly,
        models: forecast.hourly.models.map(({ cloudCover: _sent, ...m }, k) => {
          void _sent;
          const value = cloud(k);
          return value === undefined ? m : { ...m, cloudCover: m.temperature.map(() => value) };
        }),
      },
    };
  };
  const line = (card: string) =>
    /<span class="day-card-light">.*?<span class="held-now">(.*?)<\/span><span class="held-longest"/.exec(
      card,
    )![1]!;

  it("GivenCloudData_WhenShown_ThenTheWordAndTheWholePercentFollowTheSkyWord", () => {
    const [thursday] = cards(withCloud(() => 80));
    expect(visible(line(thursday!))).toBe("Flat light, 80% cloud");
    expect(thursday).toContain('Flat light<span class="day-card-cloud">, 80% cloud</span>');
    expect(thursday!.indexOf("day-card-sky")).toBeLessThan(thursday!.indexOf("day-card-light"));
    // Part of what the day's link is described by, for screen readers.
    expect(thursday!.indexOf("day-card-rest")).toBeLessThan(thursday!.indexOf("day-card-light"));
  });

  it("GivenModels40PointsApart_WhenShown_ThenTheLineSaysTheyAreSplit", () => {
    const [thursday] = cards(withCloud((k) => (k === 0 ? 40 : 80)));
    expect(visible(line(thursday!))).toBe("Flat light, 72% cloud, models split");
  });

  it("GivenNoCloudData_WhenShown_ThenThereIsNoLightLineAndItsRoomIsKept", () => {
    const room = (card: string) => card.match(/data-text="[^"]*models split"/g);
    const without = cards(withCloud(() => undefined));
    for (const card of without) {
      expect(line(card)).toBe("");
      expect(room(card)).toHaveLength(LIGHTS.length);
    }
    expect(room(cards(forecast)[0]!)).toEqual(room(without[0]!));
  });

  it("GivenOneModelWithCloudData_WhenShown_ThenTheOthersAreLeftOut", () => {
    const [thursday] = cards(withCloud((k) => (k === 1 ? 10 : undefined)));
    expect(visible(line(thursday!))).toMatch(/^Bluebird, 10% cloud$/);
  });
});

/** Every light over the first two days' daytime, 8 AM to 6 PM, then a third day with no data. */
const byHour = view.light.hours.map((h, i): HourLight => {
  if (h === "night") return h;
  const day = Math.floor(i / 24);
  if (day === 0) return i % 24 < 12 ? "bluebird" : "mixed-sun";
  return day === 1 ? (i % 24 < 12 ? "flat-light" : "socked-in") : null;
});
const field = (
  hour: number,
  light: typeof view.light | undefined = { ...view.light, hours: byHour },
) =>
  renderToStaticMarkup(
    <SnowField
      hourly={view.hourly}
      days={view.fieldDays}
      start={hour}
      nights={view.nights}
      light={light}
      startAsPhone={false}
      startDays={3}
      elevation={view.elevation}
    />,
  );
const row = (html: string) => {
  const at = html.indexOf('<div class="field-row row-weather');
  return html.slice(at, html.indexOf('<div class="field-row', at + 1));
};
const strip = (html: string) => {
  const from = html.indexOf('<svg class="light-strip"');
  return html.slice(from, html.indexOf("</svg>", from));
};
const reading = (html: string) =>
  visible(/Light: .*?(?=<span class="held-longest")/.exec(row(html))![0]);

describe("the Light strip", () => {
  it("GivenTheHourlyCharts_WhenDrawn_ThenTheStripIsRightUnderTheWeatherSymbols", () => {
    const html = row(field(12));
    expect(html).toContain('<h3 class="row-heading">Weather and light</h3>');
    expect(html).toMatch(/<\/svg><svg class="light-strip" width="328" height="16"[^>]*aria-hidden/);
  });

  it("GivenEachLight_WhenDrawn_ThenItHasItsOwnClassAndOnlySockedInIsHatched", () => {
    const drawn = strip(field(12));
    // Two 3-hour cells each: 6 AM to noon, then noon to 6 PM.
    for (const light of LIGHTS) {
      expect(drawn.match(new RegExp(`class="light-cell light-${light}"`, "g"))).toHaveLength(2);
    }
    const pattern = /<pattern id="([^"]+)"/.exec(drawn)![1]!;
    expect(drawn.split(`fill="url(#${pattern})"`)).toHaveLength(3);
    expect(drawn).toMatch(/light-socked-in"[^>]*><\/rect><rect [^>]*fill="url\(#/);
  });

  it("GivenNightAndMissingHours_WhenDrawn_ThenNightHasOnlyATintAndMissingHoursNoCell", () => {
    const drawn = strip(field(12));
    // Four night cells a day; the third day's daytime has no data, so nothing is drawn there.
    expect(drawn.match(/<rect class="night"/g)).toHaveLength(12);
    expect(drawn.match(/class="light-cell/g)).toHaveLength(8);
  });

  it("GivenAnyData_WhenDrawn_ThenTheStripKeepsItsHeight", () => {
    const height = (html: string) => /class="light-strip"[^>]*height="(\d+)"/.exec(html)![1];
    expect(height(field(12, { hours: [], days: [] }))).toBe(height(field(12)));
  });

  it("GivenTheChosenTime_WhenItMoves_ThenTheReadoutNamesItsLightNightOrADash", () => {
    expect(reading(field(9))).toBe("Light: Bluebird");
    expect(reading(field(24 + 14))).toBe("Light: Socked in");
    expect(reading(field(2))).toBe("Light: night");
    expect(reading(field(48 + 12))).toBe("Light: —");
  });

  it("GivenAScreenReader_WhenTheStripIsRead_ThenEachDayShownHasItsDaytimeLightOutsideTheDrawing", () => {
    const html = row(field(12, view.light));
    const list = /<\/svg><ul class="visually-hidden" aria-label="Daytime light by day">(.*?)<\/ul>/;
    const days = [...list.exec(html)![1]!.matchAll(/<li>(.*?)<\/li>/g)].map((m) => m[1]);
    expect(days).toEqual(
      view.light.days
        .slice(0, 3)
        .map(
          (d, i) =>
            `${["Thu Feb 19", "Fri Feb 20", "Sat Feb 21"][i]}: ${LIGHT_WORDS[d.light!.light]}`,
        ),
    );
  });

  it("GivenTheRowsLabel_WhenDrawn_ThenTheKeyHasTheFourWordsBesideTheirColours", () => {
    const key = /<ul class="light-key"[^>]*>(.*?)<\/ul>/.exec(row(field(12)))![1]!;
    const items = key.split("<li>").slice(1);
    expect(items.map(visible)).toEqual(LIGHTS.map((light) => LIGHT_WORDS[light]));
    items.forEach((item, i) => expect(item).toContain(`light-${LIGHTS[i]}"`));
  });

  it("GivenTheHourlyCharts_WhenDrawn_ThenAClosedSectionUnderThemExplainsEachWordOnce", () => {
    const html = field(12);
    const at = html.indexOf('<details class="how-to-read light-words">');
    expect(at).toBeGreaterThan(html.indexOf(">Snow depth<"));
    const lines = [...html.slice(at).matchAll(/<p><strong>(.*?):<\/strong>/g)].map((m) => m[1]);
    expect(html.slice(at)).toContain("<summary>What the light words mean</summary>");
    expect(lines).toEqual(LIGHTS.map((light) => LIGHT_WORDS[light]));
  });
});

describe("the Light strip on the forecast page", () => {
  const input = { latitude: "39.11539", longitude: "-107.65840" };
  const page = (probabilities?: Promise<null>) =>
    renderToStaticMarkup(
      <ForecastScreen
        shown="charts"
        state={{ status: "ready", input, forecast }}
        now={NOW}
        probabilities={probabilities}
      />,
    );

  // The page draws the charts one way without the likely range and another while they stream in.
  it.each([
    ["no likely range", () => page()],
    ["the likely range on the way", () => page(new Promise(() => {}))],
  ])("Given_%s_WhenThePageIsDrawn_ThenTheStripHasTheForecastsOwnLight", (_, draw) => {
    const html = draw();
    expect(strip(html)).toMatch(/class="light-cell light-/);
    expect(reading(html)).not.toBe("Light: —");
    const list = /aria-label="Daytime light by day">(.*?)<\/ul>/.exec(row(html))![1]!;
    const words = [...list.matchAll(/<li>[^<]*: ([^<]*)<\/li>/g)].map((m) => m[1]);
    expect(words.length).toBeGreaterThan(0);
    expect(words).toEqual(
      view.light.days.slice(0, words.length).map((d) => LIGHT_WORDS[d.light!.light]),
    );
  });
});

describe("the Light strip's colours", () => {
  const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
  const rule = (selector: string) => {
    const at = css.indexOf(`\n${selector} {`);
    expect(at).toBeGreaterThan(-1);
    return css.slice(at, css.indexOf("}", at));
  };
  const channel = (v: number) => {
    const s = v / 255;
    return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  };
  const luminance = (rgb: number[]) =>
    0.2126 * channel(rgb[0]!) + 0.7152 * channel(rgb[1]!) + 0.0722 * channel(rgb[2]!);
  const rgb = (hex: string) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
  const contrast = (a: number, b: number) => (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
  const fields = [...css.matchAll(/--field: (#\w{6});/g)].map((m) => rgb(m[1]!));

  it("GivenEitherTheme_WhenDrawn_ThenEachStepIsDarkerAndTheDarkestStillShowsOnTheField", () => {
    // Light, the system's dark and the stored dark.
    expect(fields).toHaveLength(3);
    const base = rule(".light-cell");
    for (const field of fields) {
      const steps = LIGHTS.map((light) => {
        const own = light === "mixed-sun" ? base : rule(`.light-${light}`);
        const token = /fill: var\((--[\w-]+)\)/.exec(own) ?? /fill: var\((--[\w-]+)\)/.exec(base)!;
        const opacity = Number(/fill-opacity: ([\d.]+)/.exec(own)?.[1] ?? 1);
        const fill = rgb(new RegExp(`${token[1]}: (#\\w{6});`).exec(css)![1]!);
        return luminance(fill.map((v, i) => v * opacity + field[i]! * (1 - opacity)));
      });
      for (let i = 1; i < steps.length; i += 1) {
        expect(contrast(steps[i - 1]!, steps[i]!)).toBeGreaterThan(1.3);
        expect(steps[i]).toBeLessThan(steps[i - 1]!);
      }
      expect(contrast(steps.at(-1)!, luminance(field))).toBeGreaterThanOrEqual(3);
    }
  });

  it("GivenTheStrip_WhenColoured_ThenItUsesNoDangerColour", () => {
    const rules = [...css.matchAll(/\n\.light-[^{]*\{[^}]*\}/g)].join("");
    expect(rules).toContain("var(--band-outer)");
    expect(rules).not.toContain("danger");
  });
});

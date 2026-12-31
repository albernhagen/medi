import { readFileSync } from "node:fs";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { toApiForecast } from "../../lib/medi-api-client";
import type { ApiForecast } from "./forecast";
import { ForecastScreen } from "./forecast-screen";
import { sampleForecast, withStationFit } from "./sample";

// The area page's header and sub nav read the app router, which only Next.js mounts.
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {}, replace: () => {} }),
}));

const NOW = new Date("2026-02-20T00:30:00Z");
const input = { latitude: "39.11539", longitude: "-107.65840" };
const base = sampleForecast();
const FACTORS = Object.fromEntries(base.models.map((m) => [m.id, 0.8]));

const page = (forecast: ApiForecast) =>
  renderToStaticMarkup(
    <ForecastScreen shown="weather" state={{ status: "ready", input, forecast }} now={NOW} />,
  );
/** The totals under the snow by model table. */
const totals = (html: string) =>
  html.slice(
    html.indexOf('<div class="snow-totals">'),
    html.indexOf('<details class="snow-math">'),
  );
const math = (html: string) => {
  const from = html.indexOf('<details class="snow-math">');
  return html.slice(from, html.indexOf("</details>", from));
};
/** Every reading's inches in the totals, as shown. */
const inches = (html: string) =>
  [
    ...html.matchAll(
      /<span aria-hidden="true">(?:Water \(rain and melted snow\): )?([\d.]+)″(?: of snow)?</g,
    ),
  ].map((m) => Number(m[1]));

const NONE = "No terrain adjustment is available here.";

describe("the terrain-adjusted total on the page", () => {
  it("GivenAFactor_WhenRendered_ThenTheAdjustedTotalSitsBesideTheRawWithItsFactorAndStation", () => {
    const part = totals(page(withStationFit(base, FACTORS)));
    expect(part.indexOf("<dt>Raw total</dt>")).toBeGreaterThan(0);
    expect(part.indexOf("<dt>Adjusted for terrain</dt>")).toBeGreaterThan(
      part.indexOf("<dt>Raw total</dt>"),
    );
    expect(part).toContain("× 0.80, from Mesa Lakes");
    const [snow, water, adjustedSnow, adjustedWater] = inches(part);
    expect(Math.abs(adjustedSnow! - snow! * 0.8)).toBeLessThan(0.1);
    expect(Math.abs(adjustedWater! - water! * 0.8)).toBeLessThan(0.01);
    expect(part).not.toContain(NONE);
  });

  it("GivenAFactor_WhenRendered_ThenTheRawTotalStaysTheMainFigureAndNothingElseChanges", () => {
    const html = page(withStationFit(base, FACTORS));
    const part = totals(html);
    // One large reading, the raw one; the adjusted one is smaller.
    expect(part.match(/large-reading/g)).toHaveLength(1);
    expect(part.indexOf("large-reading")).toBeLessThan(part.indexOf("Adjusted for terrain"));
    expect(part).toContain('<dd class="second-reading">');
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(css).toMatch(/\.snow-totals \.second-reading \{[^}]*font-size: var\(--text-reading\);/);
    // The headline, the strip, the charts and the table read the raw forecast.
    const raw = page(base);
    const before = (h: string) => h.slice(0, h.indexOf('<div class="snow-totals">'));
    expect(before(html)).toBe(before(raw));
  });

  it("GivenAFactor_WhenHowSnowIsWorkedOutIsOpened_ThenItExplainsTheAdjustedTotal", () => {
    const text = math(page(withStationFit(base, FACTORS)));
    expect(text).toContain("<summary>How snow is worked out</summary>");
    expect(text).toContain("The total adjusted for terrain starts from the same forecast");
    expect(text).toContain("Here the factors come from Mesa Lakes: 0.80 for NBM");
  });

  it("GivenNoStationQualifies_WhenRendered_ThenSaysNoAdjustmentAndShowsNoAdjustedFigure", () => {
    for (const status of ["no_fit", "no_factor", "unavailable"] as const) {
      const adjustment = { status, reason: "Why.", modelsWithoutFactor: [] };
      const part = totals(page({ ...base, adjustment }));
      expect(part).toContain(NONE);
      expect(part).not.toContain("Adjusted for terrain");
      expect(part).toContain("<dt>Raw total</dt>");
      expect(inches(part)).toHaveLength(2);
    }
  });

  it("GivenAnAnswerWithAMissingOrBadFactor_WhenReadAndRendered_ThenThePageLoadsWithNoAdjustment", () => {
    type Loose = Record<string, any>; // eslint-disable-line @typescript-eslint/no-explicit-any
    const breaks: ((b: Loose) => void)[] = [
      (b) => delete b.adjustment,
      (b) => (b.adjustment = "adjusted"),
      (b) => delete b.adjustment.stationName,
      (b) => b.hourly.models.forEach((m: Loose) => delete m.adjustmentFactor),
      (b) => b.hourly.models.forEach((m: Loose) => (m.adjustmentFactor = "0.8")),
      (b) => b.hourly.models.forEach((m: Loose) => (m.adjustmentFactor = -1)),
      (b) => b.hourly.models.forEach((m: Loose) => (m.adjustmentFactor = 1000)),
    ];
    for (const breakIt of breaks) {
      const body = structuredClone(withStationFit(base, FACTORS)) as Loose;
      breakIt(body);
      const forecast = toApiForecast(body);
      expect(forecast).toBeDefined();
      const html = page(forecast!);
      expect(html).toContain("<h1>Grand Mesa</h1>");
      expect(totals(html)).toContain(NONE);
      expect(totals(html)).not.toContain("Adjusted for terrain");
    }
  });
});

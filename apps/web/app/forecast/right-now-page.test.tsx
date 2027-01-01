import { readFileSync } from "node:fs";
import { act } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { mountOnFakeDom } from "../areas/fake-dom";
import { ForecastScreen } from "./forecast-screen";
import { toApiSnowSeason } from "../../lib/medi-api-client";
import { LiveReadingsTime, RightNow, SnowReading } from "./right-now-view";
import { sampleForecast } from "./sample";
import { sampleSeasonBody } from "./season-sample";

// The area page's header and sub nav read the app router, which only Next.js mounts.
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {}, replace: () => {} }),
}));

const forecast = sampleForecast();
const NOW = new Date(Date.parse(forecast.hourly.times[12]!) + 600_000);
const state = {
  status: "ready" as const,
  input: { latitude: "39.11539", longitude: "-107.65840" },
  forecast: {
    ...forecast,
    conditions: {
      weatherCode: forecast.conditions!.weatherCode,
      apparentTemperature: forecast.hourly.times.map(() => 8.4),
    },
  },
};

describe("RightNow", () => {
  it("GivenReadings_ThenEachIsALabelALargeValueAndAQuietLineAndTheSnowComesLast", () => {
    const html = renderToStaticMarkup(
      <RightNow
        readings={[
          { label: "Temperature", value: "19°F", note: "Feels like 8°" },
          { label: "Gusts", value: "24 mph", note: null },
        ]}
        snow={<i />}
      />,
    );
    expect(html).toContain(
      '<div class="readings" role="group" aria-label="Right now">' +
        '<div class="now-reading"><p class="note quiet">Temperature</p><p class="large-reading">19°F</p><p class="note quiet">Feels like 8°</p></div>' +
        '<div class="now-reading"><p class="note quiet">Gusts</p><p class="large-reading">24 mph</p></div><i></i></div>',
    );
  });

  it("GivenNoReadingAtAll_ThenTheRowIsEmptyAndCssHidesIt", () => {
    expect(renderToStaticMarkup(<RightNow readings={[]} />)).toContain('aria-label="Right now"></');
    const css = readFileSync(new URL("./overview.css", import.meta.url), "utf8");
    expect(css).toMatch(/\.readings:empty \{\s*display: none;/);
  });
});

describe("SnowReading", () => {
  const reading = async (
    station: Parameters<typeof SnowReading>[0]["station"],
    season: Parameters<typeof SnowReading>[0]["season"] = null,
  ) =>
    renderToStaticMarkup(
      await SnowReading({
        station,
        season,
        now: new Date("2026-12-28T19:00:00Z"),
        zone: "America/Denver",
      }),
    );
  const measured = Promise.resolve({
    ok: true as const,
    station: {
      date: "2026-12-28",
      readingAt: "2026-12-28T08:00:00Z",
      depthInches: 43,
      newSnow24hInches: 1,
    },
  });

  it("GivenAReading_ThenItsDepthNewSnowAndPercentWithUnitsInWords", async () => {
    const season = toApiSnowSeason(sampleSeasonBody())!;
    const html = await reading(measured, Promise.resolve({ ok: true, season }));
    expect(html).toContain("1″ new in 24 hours, snowpack 124% of normal");
    expect(html).toContain('<span class="visually-hidden">43 inches</span>');
    expect(html).toContain("1 inch new in 24 hours");
    // The station's name is in the Snowpack view (MEDI-707).
    expect(html).not.toContain("SNOTEL");
  });

  it("GivenTheSeasonFailed_ThenTheDepthStillShows", async () => {
    const html = await reading(measured, Promise.resolve({ ok: false, failure: "unavailable" }));
    expect(html).toContain("43″");
    expect(html).not.toContain("normal");
  });

  it.each([
    ["no station", { ok: true, station: null }],
    ["a failure", { ok: false }],
    ["no call", null],
  ] as const)("Given%s_ThenNothing", async (_name, result) => {
    expect(await reading(Promise.resolve(result))).toBe("");
  });
});

describe("the snow reading's time", () => {
  it("GivenASnotelReading_WhenItPasses30HoursOnAnOpenPage_ThenItsLineIsOld", async () => {
    const readingAt = "2026-12-28T08:00:00Z";
    const limit = Date.parse(readingAt) + 30 * 60 * 60 * 1000;
    vi.useFakeTimers({ now: limit, toFake: ["Date", "setInterval", "clearInterval"] });
    const page = await mountOnFakeDom();
    try {
      const line = await LiveReadingsTime({
        station: Promise.resolve({
          ok: true,
          station: { date: "2026-12-28", readingAt, depthInches: 43, newSnow24hInches: 1 },
        }),
        forecastAt: null,
        now: new Date("2026-12-28T19:00:00Z"),
        zone: "America/Denver",
      });
      await act(async () => page.root.render(line));
      const text = () => page.container.textContent;
      expect(text()).toMatch(/^Snow on the ground from .* \(30 hours ago\)$/);
      await act(async () => vi.advanceTimersByTime(60_000));
      expect(text()).toMatch(/^Old: Snow on the ground from /);
    } finally {
      await act(async () => page.root.unmount());
      vi.useRealTimers();
      vi.unstubAllGlobals();
    }
  });
});

describe("Overview's readings", () => {
  it("GivenTheCurrentHour_ThenTheySitBetweenTheWarningsAndTheStorm", () => {
    const html = renderToStaticMarkup(
      <ForecastScreen
        state={state}
        now={NOW}
        alerts={<section id="alerts-marker" />}
        rightNowSnow={<i id="snow-marker" />}
      />,
    );
    const at = ["alerts-marker", 'class="readings"', "snow-marker", 'id="snow"'].map((mark) =>
      html.indexOf(mark),
    );
    expect(at.every((x) => x > 0)).toBe(true);
    expect([...at].sort((a, b) => a - b)).toEqual(at);
    expect(html).toMatch(/>Temperature<.*>Feels like 8°<.*>Wind<.*>Sky</);
  });

  it("GivenNoHourForNow_ThenNoReadings", () => {
    const html = renderToStaticMarkup(
      <ForecastScreen state={state} now={new Date("2030-01-01T00:00:00Z")} />,
    );
    expect(html).not.toContain('class="now-reading"');
  });
});

import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { ForecastScreen } from "./forecast-screen";
import { RightNow, StationSentence } from "./right-now-view";
import { sampleForecast } from "./sample";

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
  it("GivenNoText_ThenShowsNothing", () => {
    expect(renderToStaticMarkup(<RightNow text={null} station="x" />)).toBe("");
  });

  it("GivenTextAndAStation_ThenOneParagraphWithBoth", () => {
    const html = renderToStaticMarkup(
      <RightNow text="Right now: 19°F." station={<> 43″ on the ground.</>} />,
    );
    expect(html).toContain('<p class="right-now">Right now: 19°F. 43″ on the ground.</p>');
  });
});

describe("StationSentence", () => {
  const sentence = async (result: Parameters<typeof StationSentence>[0]["result"]) =>
    renderToStaticMarkup(
      await StationSentence({
        result,
        now: new Date("2026-12-28T19:00:00Z"),
        zone: "America/Denver",
      }),
    );

  it("GivenAReading_ThenTheSentence", async () => {
    const html = await sentence(
      Promise.resolve({
        ok: true,
        station: {
          name: "Red Mountain Pass",
          date: "2026-12-28",
          depthInches: 43,
          newSnow24hInches: 1,
        },
      }),
    );
    expect(html).toContain("43″ on the ground at Red Mountain Pass SNOTEL, 1″ new in 24 hours.");
    expect(html).not.toMatch(/\d in /);
    // A screen reader hears the unit in words.
    expect(html).toContain(
      "43 inches on the ground at Red Mountain Pass SNOTEL, 1 inch new in 24 hours.",
    );
  });

  it.each([
    ["no station", { ok: true, station: null }],
    ["a failure", { ok: false }],
    ["no call", null],
  ] as const)("Given%s_ThenNothing", async (_name, result) => {
    expect(await sentence(Promise.resolve(result))).toBe("");
  });
});

describe("the forecast page's line", () => {
  it("GivenTheCurrentHour_ThenTheLineSitsBetweenTheHeadingAndTheWarnings", () => {
    const html = renderToStaticMarkup(
      <ForecastScreen
        state={state}
        now={NOW}
        alerts={<section id="alerts-marker" />}
        rightNowStation={<> Station sentence.</>}
      />,
    );
    const line = html.indexOf('class="right-now"');
    expect(line).toBeGreaterThan(html.indexOf("head-facts"));
    expect(line).toBeLessThan(html.indexOf("alerts-marker"));
    expect(html).toMatch(/Right now: -?\d+°F, feels like 8°\..*Station sentence\.<\/p>/);
  });

  it("GivenNoHourForNow_ThenNoLine", () => {
    const html = renderToStaticMarkup(
      <ForecastScreen state={state} now={new Date("2030-01-01T00:00:00Z")} />,
    );
    expect(html).not.toContain("right-now");
  });
});

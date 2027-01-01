import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { prerender } from "react-dom/static";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { historyAction } from "./actions";
import { sampleHistoryBody } from "./history-sample";
import ForecastPage from "./page";
import { sampleAvalancheBody, sampleForecast } from "./sample";

// History in the area page's History view (MEDI-701), rendered as the server does, over a stand-in for the
// API that answers with the made-up season.

vi.mock("next/headers", () => ({
  cookies: async () => ({ get: () => ({ name: "medi_session", value: "token-1" }) }),
}));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {}, replace: () => {} }),
  useSearchParams: () => null,
}));

const point = { latitude: "39.11539", longitude: "-107.6584" };
// 5:30 PM on December 30 in Colorado, and December 31 already in UTC.
const NOW = new Date("2026-12-31T00:30:00Z");
const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));

let asked: URL[] = [];
let history: (url: URL) => Promise<Response>;
let countryCode = "us";
// The elevation of a forecast worked out away from the place's own (MEDI-348), else null.
let switchedFeet: number | null = null;

beforeEach(() => {
  asked = [];
  countryCode = "us";
  switchedFeet = null;
  history = (url) => {
    const [from, to] = [url.searchParams.get("from")!, url.searchParams.get("to")!];
    return reply(sampleHistoryBody({ from, to }, countryCode === "us" ? "us" : "ca"));
  };
  vi.useFakeTimers({ now: NOW, toFake: ["Date"] });
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.spyOn(console, "error").mockImplementation(() => {});
  vi.stubGlobal("fetch", (address: string) => {
    const url = new URL(address);
    if (url.pathname === "/history") {
      asked.push(url);
      return history(url);
    }
    if (url.pathname === "/areas") return reply({ areas: [] });
    if (url.pathname === "/avalanche/forecast") return reply(sampleAvalancheBody());
    if (url.pathname === "/weather/forecast") {
      const forecast = sampleForecast();
      const elevationSource = countryCode === "us" ? "usgs" : "open-meteo";
      const own = { ...forecast.point, countryCode, elevationSource };
      if (switchedFeet === null) return reply({ ...forecast, point: own });
      return reply({
        ...forecast,
        point: { ...own, elevation: switchedFeet },
        derived: true,
        derivedFromElevation: own.elevation,
      });
    }
    return reply({ code: "source_failed" }, 502);
  });
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const streamed = async (page: ReactNode) => new Response((await prerender(page)).prelude).text();
const open = async (params: Record<string, string> = {}, render = streamed) =>
  render(
    await ForecastPage({ searchParams: Promise.resolve({ ...point, view: "history", ...params }) }),
  );
const plain = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replaceAll("&#x27;", "'");
const spans = () => asked.map((url) => [url.searchParams.get("from"), url.searchParams.get("to")]);
const cell = (html: string, name: string) =>
  new RegExp(`<span role="img" aria-label="${name}" class="([^"]+)"`).exec(html)?.[1];

describe("the History section", () => {
  it("GivenTheHistoryView_ThenSevenDaysUpToTodayInTheAreasOwnZone", async () => {
    const html = await open();
    expect(spans()).toEqual([["2026-12-24", "2026-12-30"]]);
    expect(html).toContain('<section id="history"');
    expect(plain(html)).toContain("Grand Mesa, 10,536 ft");
    expect(html).toMatch(/aria-pressed="true">7 days</);
    expect(cell(html, "Thu, Dec 24, Alpine: 3 Considerable")).toBe("history-cell danger-swatch-3");
    expect(plain(html)).toContain("from Colorado Avalanche Information Center");
    expect(html).toContain('href="https://avalanche.state.co.us/"');
  });

  it("GivenTheForecastSwitchedToAnotherElevation_ThenTheHeadKeepsTheAreasOwn", async () => {
    switchedFeet = 12000;
    const html = await open({ elevation: "12000" });
    expect(plain(html)).toContain("Grand Mesa, 10,536 ft");
    expect(plain(html)).not.toContain("Grand Mesa, 12,000 ft");
  });

  it("GivenTheTable_ThenAHiddenBoxHoldsIt_NotAHiddenTable", async () => {
    const html = await open();
    expect(html).toContain(
      '<div class="visually-hidden"><table><caption>Avalanche danger and problems, day by day',
    );
    expect(plain(html)).toContain(
      "Thu, Dec 243 Considerable3 Considerable2 ModerateWind Slab (possible), Persistent Slab (possible)",
    );
  });

  it("GivenTheSeasonInTheAddress_ThenItOpens_WithMissingDaysOutlinedAndNamed", async () => {
    const html = await open({ history: "season" });
    expect(spans()).toEqual([["2026-10-01", "2026-12-30"]]);
    expect(html).toMatch(/aria-pressed="true">Season</);
    expect(cell(html, "Wed, Dec 2, Alpine: no forecast saved")).toBe("history-cell history-empty");
  });

  it("GivenACanadianPoint_ThenItsCenterAndItsUnratedStart", async () => {
    countryCode = "ca";
    const html = await open({ history: "season" });
    expect(cell(html, "Thu, Oct 1, Treeline: early season, no rating")).toBe(
      "history-cell history-empty",
    );
    expect(plain(html)).toContain("from Parks Canada");
    expect(plain(html)).toContain("Grand Mesa, about 10,536 ft");
  });

  it.each([
    ["fails", () => reply({ code: "history_unavailable" }, 503), "The history didn't load."],
    ["is down for the day", () => reply({ code: "daily_limit" }, 503), "Try again tomorrow."],
    [
      "has no days",
      (url: URL) => {
        const [from, to] = [url.searchParams.get("from")!, url.searchParams.get("to")!];
        // Before the season started.
        return reply(sampleHistoryBody({ from, to }, "us", "2027-06-01"));
      },
      "Medi has no avalanche forecast saved for these days.",
    ],
  ])("GivenTheRoute %s_ThenAPlainMessageAndTheRestOfThePage", async (_, answer, words) => {
    history = answer;
    const html = await open();
    expect(plain(html)).toContain(words);
    expect(html).toContain("<h1>Grand Mesa</h1>");
    expect(html).toContain('aria-label="Area sections"');
    expect(html).not.toContain("history-cell");
  });

  it("GivenTheRouteIsSlow_ThenThePageShowsWithALoadingLine", async () => {
    history = () => new Promise(() => {});
    const html = await open({ history: "30" }, async (page) => renderToStaticMarkup(page));
    expect(plain(html)).toContain("Loading the last 30 days.");
    expect(html).toContain("<h1>Grand Mesa</h1>");
  });

  it("GivenAnotherView_ThenTheRouteIsNotAsked", async () => {
    await open({ view: "overview" });
    expect(asked).toEqual([]);
  });
});

describe("a press on the switch", () => {
  it("GivenARange_ThenOnlyThePagesOwnPointAndThatRangeAreAsked", async () => {
    const shown = await historyAction(point, "America/Denver", "30");
    expect(shown.kind).toBe("shown");
    expect(spans()).toEqual([["2026-12-01", "2026-12-30"]]);
    expect(asked[0]!.searchParams.get("latitude")).toBe("39.11539");
  });

  it.each([
    ["an unknown range", point, "America/Denver", "3650"],
    ["a zone that isn't one", point, "Nowhere/Here", "30"],
    ["no zone", point, null, "30"],
    ["a point that isn't one", { latitude: "north", longitude: "1" }, "America/Denver", "30"],
  ])("Given %s_ThenItFailsWithNoCall", async (_, page, zone, range) => {
    expect((await historyAction(page, zone, range)).kind).toBe("failed");
    expect(asked).toEqual([]);
  });
});

import { AsyncLocalStorage } from "node:async_hooks";
import { prerender } from "react-dom/static";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
// @ts-expect-error The stand-in API is plain JavaScript, with no types.
import { answerFor } from "../../e2e/answers.mjs";
import ForecastPage from "./page";
import { AREA_VIEWS } from "./page-sections";

// The forecast page for an account that uses metric (MEDI-898), in every view, over the browser tests'
// answers: the page's own numbers are in metric, each request has its own units, and inches are as before.

/** The account each request is for, as a server answering several at once has it. */
const account = new AsyncLocalStorage<string>();
vi.mock("next/headers", () => ({
  cookies: async () => ({ get: () => ({ name: "medi_session", value: account.getStore() }) }),
}));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {}, replace: () => {}, push: () => {} }),
  useSearchParams: () => new URLSearchParams(),
  usePathname: () => "/forecast",
}));

const NOW = new Date("2027-01-15T19:00:00Z");
const US = { latitude: "37.8989", longitude: "-107.7128", area: "red-mountain-pass" };
const CANADA = { latitude: "51.3012", longitude: "-117.5203", area: "rogers-pass" };
const HIGHER = "12518";

/** What GET /me answers, when it isn't the account's own units. */
let me: (() => Promise<Response>) | null = null;
beforeEach(() => {
  me = null;
  vi.useFakeTimers({ now: NOW, toFake: ["Date"] });
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.stubEnv("MEDI_ACCURACY_ENABLED", "true");
  vi.spyOn(console, "error").mockImplementation(() => {});
  vi.stubGlobal("fetch", async (address: string, init: RequestInit) => {
    const { pathname, searchParams } = new URL(address);
    if (pathname === "/me" && me) return me();
    const token = (init.headers as Record<string, string>).authorization!.replace("Bearer ", "");
    const { status, body } = answerFor({ path: pathname, query: searchParams, token }, NOW);
    return new Response(JSON.stringify(body), { status });
  });
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

type Params = Record<string, string>;
const html = (token: string, params: Params) =>
  account.run(token, async () => {
    const page = await ForecastPage({ searchParams: Promise.resolve(params) });
    const { prelude } = await prerender(page, { progressiveChunkSize: Infinity });
    return new Response(prelude).text();
  });

const plain = (text: string) =>
  text
    .replace(/<script[^]*?<\/script>/g, "")
    // Streamed parts stand in the markup of the text they belong to.
    .replace(/<!--.*?-->/g, "")
    .replace(/<\/(p|li|dd|dt|td|th|h\d|summary|label|text|option|button|figcaption)>/g, "\n")
    .replace(/<[^>]*>/g, "")
    .replaceAll("&#x27;", "'")
    .replaceAll("&lt;", "<");
/** What a screen reader gets: the page without what is hidden from it. */
const heard = (text: string) =>
  plain(text.replace(/<(span|svg|p)\b[^>]*aria-hidden="true"[^>]*>[^]*?<\/\1>/g, ""));
/** The words the page quotes from the centers, the offices, Chris Tomer and the AI, which stay as they are. */
const QUOTED =
  /^(?:AI summary|The Avalanche Warning has been|San Juans:|The northern mountains get|PVA will be)/;
/** The page's lines in Medi's own words. */
const ownLines = (text: string) => text.split("\n").filter((line) => !QUOTED.test(line.trim()));

const INCH_WORDS =
  /″|°F|\d ?(?:ft|mph|mi|miles?|inch(?:es)?|feet)\b|\b(?:inch(?:es)?|feet|miles?|mph)\b/;
const PLACES: [string, Params][] = [
  ["a US area", US],
  ["a US area at its other elevation", { ...US, elevation: HIGHER }],
  ["a Canadian area", CANADA],
];

describe("the forecast page in metric (MEDI-898)", () => {
  it.each(
    PLACES.flatMap(([name, place]) => AREA_VIEWS.map((view) => [view, name, place] as const)),
  )(
    "GivenMetric_WhenTheView_%s_OpensFor %s_ThenNoneOfMedisOwnWordsAreInInches",
    async (view, _name, place) => {
      const text = plain(await html("metric", { ...place, view }))
        // The name the account gave its other elevation.
        .replaceAll("1,500 ft up", "");
      expect(text).toMatch(/3,358 m|3,815 m|1,330 m/);
      for (const line of ownLines(text)) expect(line).not.toMatch(INCH_WORDS);
    },
  );

  it("GivenMetric_WhenEachViewOpens_ThenItsNumbersHaveMetricUnits", async () => {
    const overview = plain(await html("metric", { ...US, elevation: HIGHER }));
    for (const words of [
      "3,815 m · San Juan County, Colorado",
      "Worked out from the forecast at 3,358 m. Temperature",
      "-1°C",
      "18 km/h",
      "gusts 39 km/h",
      "Visibility 0.6 km",
      "7–23 cm",
      "on the same scale, 0 to 25 cm.",
      "Freezing level stays below 1,800 m, gusts reach 42 km/h",
    ]) {
      expect(overview).toContain(words);
    }
    const charts = plain(await html("metric", { ...US, view: "charts" }));
    for (const words of ["Freezing, 0°C", "This point, 3,358 m", "20 cm", "10°C"]) {
      expect(charts).toContain(words);
    }
    const snowpack = plain(await html("metric", { ...US, view: "snowpack" }));
    for (const words of ["371 mm of water", "0.8 km away at 3,371 m, 13 m above", "-10°C"]) {
      expect(snowpack).toContain(words);
    }
    const avalanche = plain(await html("metric", { ...US, view: "avalanche" }));
    expect(avalanche).toMatch(/within 50 km in the last 7 days/);
  });

  it("GivenMetric_WhenHeard_ThenEveryUnitIsAWord", async () => {
    for (const view of AREA_VIEWS) {
      const text = heard(await html("metric", { ...US, view, elevation: HIGHER }));
      for (const line of ownLines(text)) {
        // The models' grids and the card of each are written the same in both.
        if (/HRDPS|grid|version|HRRR/.test(line)) continue;
        expect(line).not.toMatch(/\d (?:cm|mm|m|km|km\/h)\b|°C/);
      }
    }
    const overview = heard(await html("metric", US));
    expect(overview).toContain("18 kilometres an hour");
    expect(overview).toMatch(/\d to \d+ centimetres of snow/);
    expect(overview).toMatch(/High -?\d+ degrees Celsius, low -?\d+ degrees Celsius/);
  });

  it("GivenInches_WhenEachViewOpens_ThenNothingIsMetric", async () => {
    const overview = plain(await html("inches", { ...US, elevation: HIGHER }));
    for (const words of [
      "12,518 ft · San Juan County, Colorado",
      "Worked out from the forecast at 11,018 ft. Temperature",
      "gusts 24 mph",
      "Visibility 0.4 mi",
      "on the same scale, 0 to 10″.",
    ]) {
      expect(overview).toContain(words);
    }
    for (const view of AREA_VIEWS) {
      const text = heard(await html("inches", { ...US, view }));
      expect(text).not.toMatch(/\d (?:cm|mm|m|km\/h)\b|°C|metres|Celsius/);
    }
  });

  it("GivenTwoAccountsAtOnce_ThenEachPageHasItsOwnUnits", async () => {
    const pages = await Promise.all(
      ["metric", "inches", "metric-2", "inches-2"].map((token) => html(token, US)),
    );
    const metric = pages.map((page) => plain(page).includes("3,358 m ·"));
    const feet = pages.map((page) => plain(page).includes("11,018 ft ·"));
    expect(metric).toEqual([true, false, true, false]);
    expect(feet).toEqual([false, true, false, true]);
  });

  it("GivenTheViewOrElevationChanges_ThenEachPageReadsTheUnitsAgainAndKeepsThem", async () => {
    for (const change of [{}, { view: "charts" }, { view: "snowpack", elevation: HIGHER }]) {
      expect(plain(await html("metric", { ...US, ...change }))).toMatch(/3,(?:358|815) m ·/);
    }
  });

  it.each<[string, () => Promise<Response>]>([
    ["the API answers 503", async () => new Response("{}", { status: 503 })],
    ["the API answers 429", async () => new Response("{}", { status: 429 })],
    ["the call fails", () => Promise.reject(new Error("down"))],
    [
      "the answer has no units",
      async () => new Response(JSON.stringify({ email: "friend@example.com" })),
    ],
  ])("GivenTheUnitsCantBeRead: %s_ThenThePageLoadsInInches", async (_why, answer) => {
    me = answer;
    const text = plain(await html("metric", US));
    expect(text).toContain("11,018 ft ·");
    expect(text).toContain("0 to 10″.");
    expect(text).not.toMatch(/\d cm\b/);
  });
});

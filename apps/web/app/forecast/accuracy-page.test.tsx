import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { prerender } from "react-dom/static";
import { describe, expect, it, vi } from "vitest";
import ForecastPage from "./page";
import { sampleForecast } from "./sample";

const session = vi.hoisted(() => ({ token: "token-1" as string | null }));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === "medi_session" && session.token ? { name, value: session.token } : undefined,
  }),
}));
// The line with the data's age reads the app router, which only Next.js mounts (MEDI-647).
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {} }),
}));

// Grand Mesa, a US point in the sample.
const input = { latitude: "39.11539", longitude: "-107.65840" };
const ACCURACY_URL = "http://api:8080/weather/accuracy?latitude=39.11539&longitude=-107.6584";
const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));
const plain = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replaceAll("&#x27;", "'");

const streamed = async (node: ReactNode) => {
  const { prelude } = await prerender(node);
  return new Response(prelude).text();
};

const score = (model: string, name: string, meanAbsoluteError: number, meanError: number) => ({
  model,
  name,
  days: 48,
  meanError,
  meanAbsoluteError,
});

const accuracyBody = (
  models = [score("GfsSeamless", "GFS", 0.21, -0.06), score("NcepNbmConus", "NBM", 0.12, 0.02)],
) => ({
  station: {
    id: "1234",
    triplet: "1234:CO:SNTL",
    name: "Invented Mesa",
    elevation: 10_000,
    latitude: 39.1,
    longitude: -107.6,
    distance: 2.4,
    url: "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=1234",
  },
  from: "2026-10-30",
  to: "2026-12-28",
  models,
});

async function render({
  accuracy,
  countryCode = "us",
  province,
  finish = streamed,
  enabled = "true",
}: {
  accuracy: () => Promise<Response>;
  /** MEDI_ACCURACY_ENABLED: the section is on only for "true". */
  enabled?: string;
  countryCode?: string;
  /** The point's state or province; the sample's when unset. */
  province?: string;
  finish?: (node: ReactNode) => Promise<string> | string;
}) {
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.stubEnv("MEDI_ACCURACY_ENABLED", enabled);
  const forecast = sampleForecast();
  const fetch = vi.fn((url: string) => {
    if (url.includes("/weather/accuracy")) return accuracy();
    if (url.includes("/weather/forecast")) {
      return reply({
        ...forecast,
        point: { ...forecast.point, countryCode, state: province ?? forecast.point.state },
      });
    }
    return reply({ code: "source_failed" }, 502);
  });
  vi.stubGlobal("fetch", fetch);
  vi.spyOn(console, "error").mockImplementation(() => {});
  try {
    const page = await finish(
      await ForecastPage({ searchParams: Promise.resolve({ ...input, view: "history" }) }),
    );
    return { page, text: plain(page), urls: fetch.mock.calls.map(([url]) => url) };
  } finally {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  }
}

/** The last copy of the section: the streamed answer follows its loading frame. */
const section = (page: string) => {
  const start = page.lastIndexOf('aria-labelledby="forecast-accuracy-heading"');
  return start < 0 ? "" : page.slice(start, page.indexOf("</section>", start));
};

describe("ForecastPage's forecast accuracy", () => {
  it("GivenAUsPointWithScores_ThenATableRowPerModelWithTheStationAndPeriod", async () => {
    const { page, urls } = await render({ accuracy: () => reply(accuracyBody()) });
    expect(urls).toContain(ACCURACY_URL);
    const html = section(page);
    const words = plain(html);
    expect(words).toContain("Forecast accuracy");
    expect(words).toContain("compares every model's water forecast for this point");
    expect(words).toContain("smaller is better");
    expect(words).toMatch(
      /Invented Mesa SNOTEL, 2\.4 miles away at 10,000 ft, .*, from Oct 30 to Dec 28\./,
    );
    expect(html).toContain('href="https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=1234"');
    expect(html.match(/<th scope="row">/g)).toHaveLength(2);
    // Smallest typical miss first.
    expect(words).toContain("NBM0.12″0.12 inchesToo much by 0.02″Too much by 0.02 inches48");
    expect(words).toContain("GFS0.21″0.21 inchesToo little by 0.06″Too little by 0.06 inches48");
    expect(words.indexOf("NBM0.12")).toBeLessThan(words.indexOf("GFS0.21"));
  });

  it("GivenNoStationWithin25Miles_ThenAnEmptyStateAndNoTable", async () => {
    const { page } = await render({ accuracy: () => reply({ code: "no_station" }, 404) });
    const html = section(page);
    expect(plain(html)).toContain(
      "No snow station is within 25 miles of this point, so Medi has no measured water to compare the models against.",
    );
    expect(html).not.toContain("<table");
  });

  it("GivenTooFewScoredDays_ThenAnEmptyStateAndNoTable", async () => {
    const few = [score("NcepNbmConus", "NBM", 0.1, 0), score("GfsSeamless", "GFS", 0.2, 0)].map(
      (m) => ({ ...m, days: 6 }),
    );
    const { page } = await render({ accuracy: () => reply(accuracyBody(few)) });
    const html = section(page);
    expect(plain(html)).toContain(
      "Invented Mesa SNOTEL doesn't have enough data yet to score the models. Medi needs at least 14 days with both a forecast and a reading in the last 60 days.",
    );
    expect(html).not.toContain("<table");
  });

  it("GivenTheApiSaysNotEnoughData_ThenTheSameEmptyState", async () => {
    const { page } = await render({ accuracy: () => reply({ code: "not_enough_data" }, 404) });
    expect(plain(section(page))).toContain(
      "The nearest snow station doesn't have enough data yet to score the models.",
    );
  });

  it("GivenTheCallFails_ThenTheForecastShowsAndTheSectionSaysSo", async () => {
    const { page } = await render({ accuracy: () => reply({ code: "source_failed" }, 502) });
    expect(page).toContain("<h1>Grand Mesa</h1>");
    const html = section(page);
    expect(html).toContain('role="alert"');
    expect(plain(html)).toContain("The forecast accuracy didn't load. Try again in a few minutes.");
  });

  it("GivenTheCallTimesOut_ThenTheSectionSaysItDidntLoad", async () => {
    const { page } = await render({
      accuracy: () => Promise.reject(new DOMException("timed out", "TimeoutError")),
    });
    expect(page).toContain("<h1>Grand Mesa</h1>");
    expect(plain(section(page))).toContain("The forecast accuracy didn't load.");
  });

  it("GivenTheCallIsSlow_ThenTheForecastShowsWithALoadingLine", async () => {
    const { page, text } = await render({
      accuracy: () => new Promise<Response>(() => {}),
      finish: (node) => renderToStaticMarkup(node),
    });
    expect(page).toContain("<h1>Grand Mesa</h1>");
    expect(text).toContain("Loading the forecast accuracy.");
  });

  it("GivenTheApiHasNoSuchRoute_ThenTheSectionSaysItDidntLoad", async () => {
    const { page } = await render({
      accuracy: () => Promise.resolve(new Response("404 page not found", { status: 404 })),
    });
    expect(plain(section(page))).toContain("The forecast accuracy didn't load.");
    expect(page).toContain("<h1>Grand Mesa</h1>");
  });

  it("GivenTheSectionIsSwitchedOff_ThenNoSectionAndNoCall", async () => {
    const { page, urls } = await render({ accuracy: () => reply(accuracyBody()), enabled: "" });
    expect(urls.some((url) => url.includes("/weather/accuracy"))).toBe(false);
    expect(page).not.toContain("forecast-accuracy-heading");
    // History has no other section here, so its address opens Overview's forecast.
    expect(page).toContain("<h1>Grand Mesa</h1>");
    expect(page).toContain('<section id="snow"');
  });

  it("GivenABritishColumbiaPointWithScores_ThenTheStationItsNetworkAndTheLicence", async () => {
    const bc = accuracyBody();
    const body = {
      ...bc,
      station: {
        ...bc.station,
        id: "2A06P",
        name: "Invented Ridge",
        network: "BC snow station",
        url: "https://open.canada.ca/data/en/dataset/3a34bdd1-61b2-4687-8b55-c5db5e13ff50",
      },
    };
    const { page, urls } = await render({
      accuracy: () => reply(body),
      countryCode: "ca",
      province: "British Columbia",
    });
    expect(urls).toContain(ACCURACY_URL);
    const html = section(page);
    const words = plain(html);
    expect(words).toMatch(/Invented Ridge, a BC snow station, 2\.4 miles away at 10,000 ft/);
    expect(words).toContain(
      "Contains information licensed under the Open Government Licence - British Columbia.",
    );
    expect(html.match(/<th scope="row">/g)).toHaveLength(2);
  });

  it("GivenAUsPoint_ThenNoLicenceLine", async () => {
    const { page } = await render({ accuracy: () => reply(accuracyBody()) });
    expect(plain(section(page))).not.toContain("Open Government Licence");
  });

  it("GivenAnAlbertaPoint_ThenTheSectionSaysAlbertaIsNotCoveredWithNoCall", async () => {
    const { page, urls } = await render({
      accuracy: () => reply(accuracyBody()),
      countryCode: "ca",
      province: "Alberta",
    });
    expect(urls.some((url) => url.includes("/weather/accuracy"))).toBe(false);
    expect(plain(section(page))).toContain("Alberta is not covered yet");
    expect(section(page)).not.toContain("<table");
  });

  it("GivenACanadianPointOutsideBritishColumbiaAndAlberta_ThenNoSectionAndNoCall", async () => {
    const { page, urls } = await render({
      accuracy: () => reply(accuracyBody()),
      countryCode: "ca",
      province: "Quebec",
    });
    expect(urls.some((url) => url.includes("/weather/accuracy"))).toBe(false);
    expect(page).not.toContain("forecast-accuracy-heading");
  });
});

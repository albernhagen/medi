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

// Grand Mesa, a US point in the sample; its elevation is the sample's.
const input = { latitude: "39.11539", longitude: "-107.65840" };
const DEPTH_URL = "http://api:8080/snow/depth?latitude=39.11539&longitude=-107.6584";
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

/** 30 days ending Dec 27: Dec 27 not reported yet, Dec 10 missing, 44 in on Dec 26. */
const depthBody = () => ({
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
  days: Array.from({ length: 30 }, (_, i) => ({
    date: new Date(Date.UTC(2026, 10, 28 + i)).toISOString().slice(0, 10),
    depth: i === 29 || i === 12 ? null : i === 28 ? 44 : i === 21 ? 41 : 30 + i * 0.3,
  })),
  latest: null,
  units: { depth: "in", elevation: "ft", distance: "mi" },
  source: { name: "USDA NRCS SNOTEL", url: "https://wcc.sc.egov.usda.gov/" },
  fetchedAt: "2026-12-27T15:00:00Z",
});

async function render({
  depth,
  countryCode = "us",
  finish = streamed,
}: {
  depth: () => Promise<Response>;
  countryCode?: string;
  finish?: (node: ReactNode) => Promise<string> | string;
}) {
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  const forecast = sampleForecast();
  const fetch = vi.fn((url: string) => {
    if (url.includes("/snow/depth")) return depth();
    if (url.includes("/weather/forecast")) {
      return reply({ ...forecast, point: { ...forecast.point, countryCode } });
    }
    return reply({ code: "source_failed" }, 502);
  });
  vi.stubGlobal("fetch", fetch);
  vi.spyOn(console, "error").mockImplementation(() => {});
  try {
    const page = await finish(await ForecastPage({ searchParams: Promise.resolve(input) }));
    return { page, text: plain(page), urls: fetch.mock.calls.map(([url]) => url) };
  } finally {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  }
}

/** The last copy of the section: the streamed answer follows its loading frame. */
const section = (page: string) => {
  const start = page.lastIndexOf('aria-labelledby="measured-depth-heading"');
  return start < 0 ? "" : page.slice(start, page.indexOf("</section>", start));
};

describe("ForecastPage's measured snow depth", () => {
  it("GivenAUsPointWithReadings_ThenShowsTheNewestDepthTheStationAndA30DayChart", async () => {
    const { page, urls } = await render({ depth: () => reply(depthBody()) });
    expect(urls).toContain(DEPTH_URL);
    const html = section(page);
    const words = plain(html);
    expect(words).toContain("Measured snow depth");
    expect(words).toContain("44″ on Sat, Dec 26");
    expect(words).toContain("44 inches on Sat, Dec 26");
    expect(words).toContain("Up 3″ in 7 days");
    expect(words).toMatch(
      /Invented Mesa SNOTEL, 2\.4 miles away at 10,000 ft, [\d,]+ ft (below|above) this point\./,
    );
    expect(words).toContain("Depth at this point can differ with elevation, wind and aspect.");
    expect(html).toContain('href="https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=1234"');
    // One bar per day with a reading: 28 of 30.
    expect(html).toContain("<svg");
    expect(html.match(/<rect /g)).toHaveLength(28);
  });

  it("GivenAMissingDay_ThenTheChartHasAGapAndTheTableSaysNoReading_NeverZero", async () => {
    const { page } = await render({ depth: () => reply(depthBody()) });
    const html = section(page);
    // Dec 10 is the missing day: the 13th, so no bar starts at x=120.
    expect(html).not.toMatch(/<rect [^>]*x="120"/);
    expect(html).toMatch(/<rect [^>]*x="110"/);
    const words = plain(html);
    expect(words).toContain("Thu, Dec 10No reading");
    expect(words).not.toContain("Thu, Dec 100 in");
  });

  it("GivenAScreenReader_ThenEveryDaysDepthIsText", async () => {
    const { page } = await render({ depth: () => reply(depthBody()) });
    const html = section(page);
    expect(html).toContain('class="depth-chart" aria-hidden="true"');
    // A bare table ignores the 1 px width and scrolled a phone sideways, so a wrapper hides it.
    expect(html).toContain('<div class="visually-hidden"><table>');
    expect(plain(html)).toContain("Snow depth by day at Invented Mesa SNOTEL, oldest first");
    expect(html.match(/<th scope="row">/g)).toHaveLength(30);
    expect(plain(html)).toContain("Sat, Dec 2644 in");
  });

  it("GivenNoStationWithin25Miles_ThenOneSentenceAndNoChart", async () => {
    const { page } = await render({ depth: () => reply({ code: "no_station" }, 404) });
    const html = section(page);
    expect(plain(html)).toContain(
      "No SNOTEL snow station is within 25 miles of this point, so Medi has no measured depth here.",
    );
    expect(html).not.toContain("<svg");
  });

  it("GivenACanadianPoint_ThenNoSectionAndNoCall", async () => {
    const { page, urls } = await render({ depth: () => reply(depthBody()), countryCode: "ca" });
    expect(urls.some((url) => url.includes("/snow/depth"))).toBe(false);
    expect(page).not.toContain("measured-depth-heading");
  });

  it("GivenTheCallFails_ThenTheForecastShowsAndTheSectionSaysSo", async () => {
    const { page, text } = await render({ depth: () => reply({ code: "source_failed" }, 502) });
    expect(text).toContain("Snow, hour by hour");
    expect(plain(section(page))).toContain(
      "The measured snow depth didn't load from SNOTEL. Try again in a few minutes.",
    );
  });

  it("GivenTheCallIsSlow_ThenTheForecastShowsWithALoadingLine", async () => {
    const { text } = await render({
      depth: () => new Promise<Response>(() => {}),
      finish: (node) => renderToStaticMarkup(node),
    });
    expect(text).toContain("Snow, hour by hour");
    expect(text).toContain("Loading the measured snow depth from SNOTEL.");
  });
});

import type { ReactNode } from "react";
import { prerender } from "react-dom/static";
import { describe, expect, it, vi } from "vitest";
import ForecastPage from "./page";
import { sampleCanadianAvalancheBody, sampleForecast } from "./sample";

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

const input = { latitude: "51.3014", longitude: "-117.52" };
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

function report(i: number, change: Record<string, unknown> = {}) {
  return {
    id: `id-${i}`,
    date: `2026-12-${String(25 - i).padStart(2, "0")}`,
    distanceMiles: 3.24 + i,
    title: `Report ${i}`,
    region: "Selkirks",
    activities: ["skiing"],
    sawAvalanche: false,
    instability: [],
    comments: "",
    avalanches: [],
    ...change,
  };
}

const canadian = () => {
  const f = sampleForecast();
  return { ...f, point: { ...f.point, countryCode: "CA", timeZone: "America/Vancouver" } };
};

async function render({
  reports,
  weather = () => reply(canadian()),
  avalanche = () => reply(sampleCanadianAvalancheBody()),
}: {
  reports: () => Promise<Response>;
  weather?: () => Promise<Response>;
  avalanche?: () => Promise<Response>;
}) {
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  const fetch = vi.fn((url: string) => {
    if (url.includes("/avalanche/reports")) return reports();
    if (url.includes("/avalanche/forecast")) return avalanche();
    if (url.includes("/weather/forecast")) return weather();
    return reply({ code: "source_failed" }, 502);
  });
  vi.stubGlobal("fetch", fetch);
  vi.spyOn(console, "error").mockImplementation(() => {});
  try {
    const page = await streamed(
      await ForecastPage({ searchParams: Promise.resolve({ ...input, view: "avalanche" }) }),
    );
    return { page, text: plain(page), urls: fetch.mock.calls.map(([url]) => url) };
  } finally {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  }
}

/** The finished reports section (the last one: the loading line comes first in the stream). */
const reportsSection = (page: string) => {
  const start = page.lastIndexOf('<section class="avalanche-reports"');
  return start < 0 ? "" : page.slice(start, page.indexOf("</section>", start));
};

describe("ForecastPage with public reports", () => {
  it("GivenACanadianPointWithReports_WhenThePageOpens_ThenListsThemNewestFirstWithTheirDetails", async () => {
    const body = {
      reports: [
        report(0, {
          sawAvalanche: true,
          instability: ["whumpfing", "shootingCracks"],
          comments: "Cold and clear.\nOne whumpf.",
          avalanches: [
            {
              size: "1",
              aspect: "W",
              elevation: "belowTreeline",
              trigger: "natural",
              problem: "stormSlab",
            },
          ],
        }),
        ...[1, 2, 3, 4, 5, 6].map((i) => report(i)),
      ],
      total: 7,
    };
    const { page, urls } = await render({ reports: () => reply(body) });
    expect(urls).toContain("http://api:8080/avalanche/reports?latitude=51.3014&longitude=-117.52");
    const section = reportsSection(page);
    const words = plain(section);
    expect(words).toContain("Public reports nearby");
    expect(words).toContain("These are not Avalanche Canada's forecasts.");
    expect(section).toContain('href="https://avalanche.ca/min"');
    expect(words).toContain("Friday, Dec 25. 3.2 miles away.");
    expect(words).toContain("Avalanche seen");
    expect(words).toContain("Size 1, storm slab, W aspect, below treeline, natural trigger.");
    expect(words).toContain("Signs of instability: Whumpfing, Shooting cracks.");
    expect(section).toContain("Cold and clear.\nOne whumpf.");
    expect(words.indexOf("Report 0")).toBeLessThan(words.indexOf("Report 1"));
    // The newest 5 show; the other 2 sit behind a disclosure that needs no JavaScript.
    const open = section.slice(0, section.indexOf("<details"));
    expect(plain(open)).toContain("Report 4");
    expect(plain(open)).not.toContain("Report 5");
    expect(section).toContain("<summary>Show all <!-- -->7<!-- --> reports</summary>");
    expect(section.slice(section.indexOf("<details"))).toContain("Report 6");
    expect(section).not.toMatch(/danger-[1-5]/);
    // The forecast still shows.
    expect(page).toContain("Terrain and travel advice");
  });

  it("GivenAReportWithHtml_WhenShown_ThenItIsText", async () => {
    const body = {
      reports: [
        report(0, {
          title: "<img src=x onerror=alert(1)>",
          comments: '<script>alert("x")</script><b>bold</b>',
        }),
      ],
      total: 1,
    };
    const { page } = await render({ reports: () => reply(body) });
    const section = reportsSection(page);
    expect(section).toContain("&lt;img src=x onerror=alert(1)&gt;");
    expect(section).toContain(
      "&lt;script&gt;alert(&quot;x&quot;)&lt;/script&gt;&lt;b&gt;bold&lt;/b&gt;",
    );
    expect(section).not.toContain("<script");
    expect(section).not.toContain("<b>");
    expect(section).not.toContain("<img");
  });

  it("GivenNoReportsNearby_WhenThePageOpens_ThenSaysSoWithoutAnError", async () => {
    const { page } = await render({ reports: () => reply({ reports: [], total: 0 }) });
    const section = reportsSection(page);
    expect(plain(section)).toContain(
      "No one has posted a report within 31 miles in the last 7 days.",
    );
    expect(section).not.toContain('role="alert"');
    expect(section).not.toContain("didn");
  });

  it("GivenTheReportsFail_WhenThePageOpens_ThenOnlyTheirSectionSaysSo", async () => {
    const { page } = await render({ reports: () => reply({ code: "source_failed" }, 502) });
    const section = reportsSection(page);
    expect(plain(section)).toContain("Public reports didn't load");
    expect(section).toContain('href="https://avalanche.ca/min"');
    // The avalanche forecast is still there.
    expect(page).toContain("Terrain and travel advice");
    expect(plain(page)).toContain("3 - Considerable, Alpine");
  });

  it("GivenACenterForecast_WhenThePageOpens_ThenTheReportsAreASectionOfTheirOwnAfterIt", async () => {
    const { page } = await render({ reports: () => reply({ reports: [report(1)], total: 1 }) });
    const section = reportsSection(page);
    expect(section).toContain('<h2 id="reports-heading">Public reports nearby</h2>');
    expect(section).toContain("<h3>Report 1</h3>");
    // Not behind "Read the full forecast" (MEDI-707).
    const center = page.slice(page.lastIndexOf('<details class="read-more">'));
    expect(center.slice(0, center.indexOf("</details>"))).not.toContain("Public reports nearby");
  });

  it.each([
    ["the avalanche call fails", () => reply({ code: "source_failed" }, 502)],
    ["the point has no zone", () => reply({ code: "no_zone" }, 404)],
  ])(
    "GivenACanadianPointWhere %s_WhenThePageOpens_ThenTheReportsStillShowUnderAHeadingOfTheirOwn",
    async (_name, avalanche) => {
      const { page } = await render({
        reports: () => reply({ reports: [report(1)], total: 1 }),
        avalanche,
      });
      expect(page).not.toContain("What the avalanche center says");
      const section = reportsSection(page);
      expect(section).toContain('<h2 id="reports-heading">Public reports nearby</h2>');
      expect(section).toContain("<h3>Report 1</h3>");
      expect(section).not.toMatch(/<h4/);
    },
  );

  it("GivenAUsPoint_WhenThePageOpens_ThenNoReportsCallAndNoSection", async () => {
    const reports = vi.fn(() => reply({ reports: [], total: 0 }));
    const { page, urls } = await render({ reports, weather: () => reply(sampleForecast()) });
    expect(urls.some((url) => url.includes("/avalanche/reports"))).toBe(false);
    expect(page).not.toContain("avalanche-reports");
    expect(page).not.toContain("Public reports nearby");
  });
});

import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { prerender } from "react-dom/static";
import { describe, expect, it, vi } from "vitest";
import { toApiAvalancheForecast, toApiSummary } from "../../lib/medi-api-client";
import type { AreasResult } from "../areas/areas";
import type { ApiSummary, SummaryResult } from "../areas/summary";
import { AiParagraph, AiSuggestions, AiSummarySlot, SavedAreaSummary } from "./ai-summary";
import {
  avalancheExpired,
  LAST_SUMMARY_NOTES,
  NO_RATINGS_NOTE,
  SUMMARY_SENTENCES,
  summaryShown,
} from "./ai-summary-view";
import type { ApiAvalancheForecast, AvalancheResult } from "./avalanche-forecast";
import ForecastPage from "./page";
import { sampleForecast } from "./sample";

// The page reads the session cookie through next/headers, which needs a Next.js request.
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) => (name === "medi_session" ? { name, value: "token-1" } : undefined),
  }),
}));
// The line with the data's age reads the app router, which only Next.js mounts (MEDI-647).
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {} }),
}));

const NOW = new Date("2026-12-27T15:00:00Z");
const ZONE = "America/Denver";
const plain = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replaceAll("&#x27;", "'");

const summary = (change: Partial<ApiSummary> = {}): ApiSummary => ({
  status: "ready",
  summary: "Light snow overnight. Moderate danger above treeline.",
  ride: [
    {
      title: "",
      where: "W, near treeline",
      places: [{ aspects: ["W"], bands: ["near"] }],
      reason: "No listed problem on west slopes.",
    },
  ],
  avoid: [
    {
      title: "Persistent Slab",
      where: "all aspects except SW and W, near and above treeline",
      places: [{ aspects: ["N", "NE", "E", "SE", "S", "NW"], bands: ["near", "above"] }],
      reason: "Likelihood possible, size 1 to 2.",
    },
  ],
  watch: ["Wind loading on ridges"],
  gaps: ["No gusts from GFS", "The avalanche forecast ends at 6 PM"],
  createdAt: "2026-12-27T14:00:00Z",
  forecastUrl: "https://avalanche.state.co.us/forecasts/",
  ...change,
});
const ok = (change: Partial<ApiSummary> = {}): SummaryResult => ({
  ok: true,
  summary: summary(change),
});

/** One day's danger, the same level in every band; null is no rating. */
const day = (level: number | null) => ({
  day: "today",
  upper: { level },
  middle: { level },
  lower: { level },
});

const avalanche = (change: Partial<ApiAvalancheForecast> = {}): AvalancheResult => ({
  ok: true,
  forecast: {
    ...toApiAvalancheForecast(caicForecastBody())!,
    expired: false,
    expiresAt: "2026-12-28T00:00:00Z",
    danger: [day(2)],
    ...change,
  },
});

/** The summary in both its places: Overview's paragraph, then the Avalanche view's section. */
const view = (result: SummaryResult, forecast: AvalancheResult | null = avalanche()) => {
  const shown = summaryShown(result, forecast, NOW, ZONE);
  const paragraph = renderToStaticMarkup(<AiParagraph shown={shown} />);
  const section = renderToStaticMarkup(<AiSuggestions shown={shown} />);
  const html = paragraph + section;
  return { html, text: plain(html), paragraph: plain(paragraph), section: plain(section) };
};

describe("the AI summary on the area page", () => {
  it("GivenAReadySummary_WhenShown_ThenOverviewHasTheParagraphAndAvalancheTheRest", () => {
    const { paragraph, section } = view(ok());
    expect(paragraph).toBe(
      "AI summary Light snow overnight. Moderate danger above treeline. Suggestion, not safety guidance. Read the full forecast from Colorado Avalanche Information Center. Made Sun, Dec 27, 7:00 AM MST.",
    );
    expect(section).not.toContain("Light snow overnight.");
    const at = ["Ride", "Avoid", "Watch:", "Gaps", "Suggestion, not"].map((w) =>
      section.indexOf(w),
    );
    expect(at.every((x) => x > 0)).toBe(true);
    expect([...at].sort((a, b) => a - b)).toEqual(at);
  });

  it("GivenNoSuggestions_WhenShown_ThenOverviewStillHasTheLabelAndAvalancheNoEmptySection", () => {
    const { html, paragraph, section } = view(ok({ ride: [], avoid: [], watch: [], gaps: [] }));
    expect(paragraph).toContain("Light snow overnight.");
    expect(paragraph).toContain(
      "Suggestion, not safety guidance. Read the full forecast from Colorado Avalanche Information Center.",
    );
    expect(html).toContain(
      '<a class="standalone-link" href="https://avalanche.state.co.us/forecasts/" rel="noreferrer">',
    );
    expect(section).toBe("");
  });

  it("GivenAReadySummary_WhenShown_ThenTheSummaryRideAvoidAndWhenItWasMade", () => {
    const { text } = view(ok());
    expect(text).toContain("AI summary");
    expect(text).toContain("Light snow overnight. Moderate danger above treeline.");
    expect(text).toContain("Made Sun, Dec 27, 7:00 AM MST.");
    expect(text).toContain("Ride");
    expect(text).toContain("W, near treeline: No listed problem on west slopes.");
    expect(text).toContain("Avoid");
    expect(text).toContain(
      "Persistent Slab: all aspects except SW and W, near and above treeline. Likelihood possible, size 1 to 2.",
    );
    expect(text).toContain("Watch: Wind loading on ridges.");
  });

  it("GivenAProblemWithNoReadablePlace_WhenShown_ThenItsNameAndTheReason", () => {
    const { text } = view(
      ok({ avoid: [{ title: "Wind Slab", where: "", places: [], reason: "See its forecast." }] }),
    );
    expect(text).toContain("Wind Slab: See its forecast.");
  });

  it("GivenSuggestions_WhenShown_ThenTheFixedLabelLinksToTheCentersForecast", () => {
    const { html, text } = view(ok());
    expect(text).toContain(
      "Suggestion, not safety guidance. Read the full forecast from Colorado Avalanche Information Center.",
    );
    expect(html).toContain(
      '<a class="standalone-link" href="https://avalanche.state.co.us/forecasts/" rel="noreferrer">',
    );
  });

  it("GivenAnAnswerWithAnHttpForecastLink_WhenShown_ThenTheSummaryAndItsLink", () => {
    // From the API's answer to the page: NWAC's forecast pages are http (MEDI-668).
    const forecastUrl = "http://www.nwac.us/avalanche-forecast/#/snoqualmie-pass";
    const read = toApiSummary({
      status: "ready",
      summary: "Light snow overnight.",
      watch: ["Wind loading on ridges"],
      forecastUrl,
    });
    const { html, text } = view(read ? { ok: true, summary: read } : { ok: false });
    expect(text).toContain("Light snow overnight.");
    expect(html).toContain(`<a class="standalone-link" href="${forecastUrl}" rel="noreferrer">`);
  });

  it.each([
    ["none", null],
    ["a failed lookup", { ok: false, failure: "unavailable" } as AvalancheResult],
    ["a link-only forecast", avalanche({ linkOnly: true, overallDanger: null })],
    ["a text summary", avalanche({ kind: "summary" })],
    ["no danger days", avalanche({ danger: [] })],
    ["unrated bands", avalanche({ danger: [day(null)] })],
  ])("GivenNoRatingsOnThePage_WhenShown_ThenSuggestionsAreHidden (%s)", (_, forecast) => {
    const { html, text } = view(ok(), forecast);
    expect(html).not.toContain("<h3>");
    expect(text).toContain(NO_RATINGS_NOTE);
    expect(view(ok({ ride: [], avoid: [] }), forecast).text).not.toContain("only beside");
  });

  it("GivenNoAvalancheForecastOnThePage_WhenShown_ThenTheLabelNamesTheCenterPlainly", () => {
    const { html, text } = view(ok(), null);
    expect(text).toContain("Read the full forecast from the avalanche center.");
    expect(html).toContain('href="https://avalanche.state.co.us/forecasts/"');
  });

  it("GivenGaps_WhenShown_ThenTheyAreOnePlainLine", () => {
    const { html, text } = view(ok());
    expect(text).toContain(
      "Gaps in the data: No gusts from GFS; The avalanche forecast ends at 6 PM.",
    );
    expect(html.match(/Gaps in the data/g)).toHaveLength(1);
    expect(view(ok({ gaps: [] })).text).not.toContain("Gaps");
  });

  it.each([
    ["its flag", { expired: true }],
    ["its expiry time", { expiresAt: "2026-12-27T14:59:00Z" }],
  ])("GivenTheAvalancheForecastExpiredBy %s_WhenShown_ThenNoSummaryOrSuggestions", (_n, change) => {
    const { text } = view(ok(), avalanche(change));
    expect(text).toContain(SUMMARY_SENTENCES.expired);
    expect(text).not.toContain("Light snow");
    expect(text).not.toContain("near treeline");
    expect(text).not.toContain("Suggestion, not safety guidance");
  });

  it("GivenNoExpiryTime_WhenChecked_ThenNotExpired", () => {
    expect(avalancheExpired(avalanche({ expiresAt: null }), NOW)).toBe(false);
    expect(avalancheExpired({ ok: false, failure: "no_zone" }, NOW)).toBe(false);
  });

  it("GivenTheLimitWithTheLastSummary_WhenShown_ThenItShowsWithItsTime", () => {
    const { text } = view(ok({ status: "limit_reached" }));
    expect(text).toContain("Light snow overnight.");
    expect(text).toContain(`${LAST_SUMMARY_NOTES.limit_reached} Made Sun, Dec 27, 7:00 AM MST.`);
  });

  it.each([
    [
      "the limit is reached",
      ok({ status: "limit_reached", summary: "" }),
      SUMMARY_SENTENCES.limitReached,
    ],
    [
      "it is unavailable",
      ok({ status: "unavailable", summary: "" }),
      SUMMARY_SENTENCES.unavailable,
    ],
    ["there is none yet", ok({ summary: "", ride: [], avoid: [] }), SUMMARY_SENTENCES.empty],
    ["it didn't load", { ok: false } as const, SUMMARY_SENTENCES.failed],
  ])("GivenNoSummaryAnd %s_WhenShown_ThenOnePlainSentence", (_n, result, sentence) => {
    const { html, paragraph, section } = view(result);
    // Overview leaves the part out; the Avalanche view says why.
    expect(paragraph).toBe("");
    expect(section).toBe(`AI summary${sentence}`);
    expect(html).not.toMatch(/danger-[1-5]/);
  });

  it("GivenNoClaudeKey_WhenShown_ThenNoSection", () => {
    expect(view(ok({ status: "not_configured", summary: "" })).html).toBe("");
  });

  it("GivenModelTextWithMarkup_WhenShown_ThenItIsPlainText", () => {
    const { html } = view(ok({ summary: '<img src=x onerror="alert(1)">' }));
    expect(html).not.toContain("<img");
  });
});

describe("AiSummarySlot", () => {
  const area = { id: "a1", name: "Grand Mesa", latitude: 39.11539, longitude: -107.6584 };
  const areas = (list: (typeof area)[]): Promise<AreasResult> =>
    Promise.resolve({
      ok: true,
      areas: list.map((a) => ({ ...a, placeName: "", createdAt: "2026-12-01T00:00:00Z" })),
    });
  const streamed = async (node: ReactNode) => {
    const { prelude } = await prerender(node);
    return plain(await new Response(prelude).text());
  };
  const slot = (saved: Promise<AreasResult>, load = vi.fn(() => Promise.resolve(ok()))) => {
    const props = {
      part: "paragraph" as const,
      areas: saved,
      point: { latitude: 39.11539, longitude: -107.6584 },
      avalanche: Promise.resolve(avalanche()),
      load,
      now: NOW,
      zone: ZONE,
    };
    return { load, props, node: <AiSummarySlot {...props} /> };
  };

  it("GivenASavedArea_WhenTheSummaryArrives_ThenItShowsForThatArea", async () => {
    const { load, node } = slot(areas([area]));
    expect(await streamed(node)).toContain("Light snow overnight.");
    expect(load).toHaveBeenCalledWith("a1");
  });

  it.each([
    ["isn't saved", areas([{ ...area, latitude: 40 }])],
    ["can't be read", Promise.resolve<AreasResult>({ ok: false })],
  ])("GivenThePoint %s_WhenRendered_ThenNoSectionAndNoRequest", async (_n, saved) => {
    const { load, node } = slot(saved);
    expect(await streamed(node)).toBe("");
    expect(load).not.toHaveBeenCalled();
  });

  it("GivenTheSummaryIsSlow_WhenTheFirstPartStreams_ThenOneLoadingSentence", async () => {
    const { props } = slot(
      areas([area]),
      vi.fn(() => new Promise<SummaryResult>(() => {})),
    );
    // Rendered once the saved areas are in: the loading line until the summary comes.
    const html = renderToStaticMarkup(await SavedAreaSummary(props));
    expect(plain(html)).toBe(SUMMARY_SENTENCES.loading);
    const section = await SavedAreaSummary({ ...props, part: "suggestions" });
    expect(plain(renderToStaticMarkup(section))).toBe(`AI summary${SUMMARY_SENTENCES.loading}`);
  });

  it("GivenTheLoadRejects_WhenRendered_ThenTheFailedSentenceInTheAvalancheView", async () => {
    const { props } = slot(
      areas([area]),
      vi.fn(() => Promise.reject(new Error("boom"))),
    );
    expect(await streamed(<AiSummarySlot {...props} part="suggestions" />)).toContain(
      SUMMARY_SENTENCES.failed,
    );
  });
});

describe("ForecastPage with the AI summary", () => {
  const input = { latitude: "39.11539", longitude: "-107.65840" };
  const reply = (body: unknown, status = 200) =>
    Promise.resolve(new Response(JSON.stringify(body), { status }));

  async function render(savedLatitude: number, view = "overview") {
    vi.stubEnv("MEDI_API_URL", "http://api:8080");
    const fetch = vi.fn((url: string) => {
      if (url.includes("/weather/forecast")) return reply(sampleForecast());
      if (url.endsWith("/areas/a1/summary")) {
        return reply({
          areaId: "a1",
          ...summary(),
          suggestions: { ride: summary().ride, avoid: summary().avoid },
        });
      }
      if (url.endsWith("/areas")) {
        return reply({
          areas: [
            {
              id: "a1",
              name: "Grand Mesa",
              latitude: savedLatitude,
              longitude: -107.6584,
              placeName: "",
              createdAt: "2026-12-01T00:00:00Z",
            },
          ],
        });
      }
      if (url.endsWith("/areas/a1/video-summary")) {
        return reply({
          areaId: "a1",
          summary: "Invented snow for the high country.",
          video: {
            title: "Mountain Weather Update",
            url: "https://www.youtube.com/watch?v=aaaaaaaaaa1",
            publishedAt: "2026-12-27T14:00:00Z",
          },
        });
      }
      if (url.includes("/avalanche/forecast")) return reply({ code: "no_zone" }, 404);
      return reply({ code: "source_failed" }, 502);
    });
    vi.stubGlobal("fetch", fetch);
    vi.spyOn(console, "error").mockImplementation(() => {});
    try {
      const { prelude } = await prerender(
        await ForecastPage({ searchParams: Promise.resolve({ ...input, view }) }),
      );
      const text = plain(await new Response(prelude).text());
      return { text, urls: fetch.mock.calls.map(([url]) => url) };
    } finally {
      vi.unstubAllEnvs();
      vi.unstubAllGlobals();
      vi.restoreAllMocks();
    }
  }

  it("GivenASavedArea_WhenThePageOpens_ThenTheSummaryShowsWithTheRestOfTheForecast", async () => {
    const { text, urls } = await render(39.11539);
    expect(urls).toContain("http://api:8080/areas/a1/summary");
    expect(text).toContain("Light snow overnight.");
    expect(text).toContain("Next storm");
    const own = await render(39.11539, "avalanche");
    expect(own.urls).toContain("http://api:8080/areas/a1/summary");
    expect(own.text).toContain("Suggestion, not safety guidance.");
  });

  it("GivenASavedArea_WhenThePageOpens_ThenWhatChrisTomerSaysWithItsLineInSources", async () => {
    const { text, urls } = await render(39.11539, "tomer");
    expect(urls.filter((url) => url.endsWith("/areas/a1/video-summary"))).toHaveLength(1);
    expect(text).toContain("What Chris Tomer says");
    expect(text).toContain("Invented snow for the high country.");
    expect(text).toContain("Chris Tomer's video, Sun, Dec 27, YouTube.");
  });

  it("GivenAPointThatIsntSaved_WhenThePageOpens_ThenNoSummarySectionOrRequest", async () => {
    const { text, urls } = await render(40);
    expect(urls.some((url) => url.includes("/summary"))).toBe(false);
    expect(urls.some((url) => url.includes("video-summary"))).toBe(false);
    expect(text).not.toContain("AI summary");
    expect(text).not.toContain("Tomer");
    expect(text).toContain("Next storm");
  });
});

/** The API's avalanche forecast body for a current CAIC forecast. */
function caicForecastBody() {
  return {
    zone: { id: 2620, name: "Grand Mesa", state: "CO", url: "https://avalanche.state.co.us/" },
    center: { id: "CAIC", name: "Colorado Avalanche Information Center", url: null },
    author: "",
    issuedAt: "2026-12-27T00:00:00Z",
    expiresAt: "2026-12-28T00:00:00Z",
    expired: false,
    kind: "forecast",
    linkOnly: false,
    overallDanger: null,
    danger: [],
    problems: [],
    bottomLine: "",
    discussion: "",
    forecastUrl: "https://avalanche.state.co.us/?lat=39.11539&lng=-107.6584",
  };
}

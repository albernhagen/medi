import { readFileSync } from "node:fs";
import type { ReactNode } from "react";
import { prerender } from "react-dom/static";
import { describe, expect, it, vi } from "vitest";
import ForecastPage from "./page";
import { sampleAvalancheBody, sampleForecast } from "./sample";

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

// Grand Mesa: the sample's avalanche.org forecast is CAIC's.
const input = { latitude: "39.11539", longitude: "-107.65840" };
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

const DISCUSSION_URL = "http://api:8080/avalanche/discussion?latitude=39.11539&longitude=-107.6584";
const SOURCE = {
  name: "Colorado Avalanche Information Center",
  url: "https://avalanche.state.co.us/",
};

// Invented text in CAIC's shape; never CAIC's own words.
const ownerAnswer = () =>
  reply({
    status: "shown",
    source: SOURCE,
    discussion: {
      title: "Northwest Mountains",
      issuedAt: sampleAvalancheBody().issuedAt,
      expiresAt: "2099-01-01T00:00:00Z",
      expired: false,
      content: "<p>Invented regional words about a <strong>buried</strong> layer.</p>",
    },
  });

async function render({
  discussion,
  avalanche = () => reply(sampleAvalancheBody()),
  view = "avalanche",
}: {
  discussion: () => Promise<Response>;
  avalanche?: () => Promise<Response>;
  view?: string;
}) {
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  const fetch = vi.fn((url: string) => {
    if (url.includes("/avalanche/discussion")) return discussion();
    if (url.includes("/avalanche/forecast")) return avalanche();
    if (url.includes("/weather/forecast")) return reply(sampleForecast());
    return reply({ code: "source_failed" }, 502);
  });
  vi.stubGlobal("fetch", fetch);
  vi.spyOn(console, "error").mockImplementation(() => {});
  try {
    const page = await streamed(
      await ForecastPage({ searchParams: Promise.resolve({ ...input, view }) }),
    );
    return { page, text: plain(page), urls: fetch.mock.calls.map(([url]) => url) };
  } finally {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  }
}

const caicSection = (page: string) => {
  const start = page.lastIndexOf('aria-labelledby="caic-discussion-heading"');
  return start < 0 ? "" : page.slice(start, page.indexOf("</section>", start));
};

describe("ForecastPage with CAIC's Regional Discussion", () => {
  it("GivenTheOwnersAnswer_WhenACaicPointOpens_ThenShowsTheTextTitleIssueTimeAndLink", async () => {
    const { page, urls } = await render({ discussion: ownerAnswer });
    expect(urls).toContain(DISCUSSION_URL);
    const section = caicSection(page);
    const words = plain(section);
    expect(words).toContain("Regional Discussion");
    expect(words).toContain("Northwest Mountains. Word for word from the Colorado Avalanche");
    expect(words).toContain("Issued ");
    expect(words).toContain("Invented regional words about a buried layer.");
    expect(section).toContain("<strong>buried</strong>");
    expect(section).toContain('href="https://avalanche.state.co.us/"');
  });

  it("GivenAnotherAccountsAnswer_ThenOnlyTheLinkToCaicsSite", async () => {
    const { page } = await render({
      discussion: () => reply({ status: "link_only", source: SOURCE, discussion: null }),
    });
    const section = caicSection(page);
    expect(plain(section)).toContain("Read it on avalanche.state.co.us");
    expect(section).toContain('href="https://avalanche.state.co.us/"');
    expect(section).not.toContain("Invented");
  });

  it("GivenCaicPaused_ThenSaysSoAndShowsTheLink", async () => {
    const { page } = await render({
      discussion: () => reply({ status: "paused", source: SOURCE, discussion: null }),
    });
    const words = plain(caicSection(page));
    expect(words).toContain("stopped reading it for a day");
    expect(words).toContain("Read it on avalanche.state.co.us");
  });

  it("GivenTheDiscussionFails_ThenTheRestOfTheAvalancheForecastStillShows", async () => {
    const { page, text } = await render({ discussion: () => reply({}, 502) });
    expect(plain(caicSection(page))).toContain("Regional Discussion didn't load");
    expect(text).toContain("Avalanche danger");
    expect(text).toContain(sampleAvalancheBody().center.name);
  });

  it("GivenAnotherCentersForecast_ThenNoSectionAndNoCall", async () => {
    const { page, urls } = await render({
      discussion: ownerAnswer,
      avalanche: () =>
        reply({
          ...sampleAvalancheBody(),
          center: { id: "UAC", name: "Utah Avalanche Center", url: "", city: "", state: "UT" },
        }),
    });
    expect(urls.some((u) => u.includes("/avalanche/discussion"))).toBe(false);
    expect(caicSection(page)).toBe("");
  });

  it("GivenTheAvalancheCallFails_ThenNoDiscussionCallAndNoSection", async () => {
    // Only the avalanche forecast says a point is CAIC's, so with no forecast the Regional
    // Discussion is never asked for and nothing is left without a heading (MEDI-290).
    const { page, urls } = await render({
      discussion: ownerAnswer,
      avalanche: () => reply({ code: "source_failed" }, 502),
    });
    expect(urls.some((u) => u.includes("/avalanche/discussion"))).toBe(false);
    expect(caicSection(page)).toBe("");
    expect(page).not.toContain("What the avalanche center says");
  });

  it("GivenTheDeleteRunbook_ThenBothItsChecksOpenThePartOfThePageThatAsksForTheText", async () => {
    // Overview, where a forecast opens, never asks for the text, so a check there proves nothing.
    const overview = await render({ discussion: ownerAnswer, view: "overview" });
    expect(overview.urls).not.toContain(DISCUSSION_URL);
    const { page } = await render({ discussion: ownerAnswer });
    const fullForecast = page.slice(page.indexOf("<summary>Read the full forecast</summary>"));
    expect(caicSection(fullForecast)).toContain("Invented regional words");

    const runbook = readFileSync(
      new URL("../../../../docs/runbooks/delete-caic-discussions.md", import.meta.url),
      "utf8",
    );
    const checks = runbook.split("\n").filter((line) => /^\d+\. Check: .*Colorado/.test(line));
    expect(checks).toHaveLength(2);
    for (const check of checks) {
      expect(check).toContain("**Avalanche**");
      expect(check).toContain("**Read the full forecast**");
      expect(check).toContain('"Regional Discussion"');
    }
  });
});

import { readFileSync } from "node:fs";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { createMediApiClient } from "../../lib/medi-api-client";
import type { AreasResult } from "../areas/areas";
import { videoSummaryFor, type ApiVideoSummary, type VideoSummaryResult } from "./video-summary";
import { VideoSourceLine, VideoSummarySection } from "./video-summary-section";

// Every summary here is invented.
const video = {
  title: "Mountain Weather Update",
  url: "https://www.youtube.com/watch?v=aaaaaaaaaa1",
  publishedAt: "2026-12-31T02:00:00Z",
};
const summary = "Invented snow for the San Juans.";
const lines = {
  storms: [
    { when: "Jan 2 to 4", what: "The one to watch." },
    { when: "Jan 8", what: "A weak one." },
  ],
  amounts: "No amount for the San Juans.",
  dependsOn: "Not sure of it.",
  changed: "Slower than the day before.",
  windAndTemperature: "Colder behind it.",
};
const none = { storms: [], amounts: "", dependsOn: "", changed: "", windAndTemperature: "" };

const ask = (body: unknown, status = 200) => {
  const fetch = vi.fn((url: string) =>
    Promise.resolve(new Response(url ? JSON.stringify(body) : "", { status })),
  );
  const client = createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "t" });
  return { fetch, answer: client.getAreaVideoSummary("a1") };
};

describe("getAreaVideoSummary (GET /areas/{id}/video-summary)", () => {
  it("GivenASummary_WhenAsked_ThenItsTakeawayLinesAndVideo", async () => {
    const { fetch, answer } = ask({ areaId: "a1", summary, ...lines, video });
    expect(await answer).toEqual({ ok: true, video: { summary, ...lines, video } });
    expect(fetch.mock.calls[0]![0]).toBe("http://api:8080/areas/a1/video-summary");
  });

  it("GivenOnlyTheOldSummaryField_WhenAsked_ThenItWithNoLines", async () => {
    const { answer } = ask({ areaId: "a1", summary, video });
    expect(await answer).toEqual({ ok: true, video: { summary, ...none, video } });
  });

  it("GivenNoTakeaway_WhenAsked_ThenTheLinesAlone", async () => {
    const { answer } = ask({ areaId: "a1", changed: lines.changed, video });
    const kept = { summary: "", ...none, changed: lines.changed, video };
    expect(await answer).toEqual({ ok: true, video: kept });
  });

  it("GivenOddLines_WhenAsked_ThenOnlyThoseAreLeftOut", async () => {
    const odd = { storms: [{ when: "Jan 2" }], amounts: 8, dependsOn: "x".repeat(2_001) };
    const { answer } = ask({ summary, ...lines, ...odd, video });
    const kept = { ...lines, storms: [], amounts: "", dependsOn: "" };
    expect(await answer).toEqual({ ok: true, video: { summary, ...kept, video } });
  });

  it("GivenNothingToShow_WhenAsked_ThenNull", async () => {
    expect(await ask({ areaId: "a1", video: null }).answer).toEqual({ ok: true, video: null });
  });

  it.each([
    ["a script link", { summary, video: { ...video, url: "javascript:alert(1)" } }, 200],
    ["no text", { summary: "", video }, 200],
    ["a takeaway that is no text", { summary: 8, ...lines, video }, 200],
    ["a bad time", { summary, video: { ...video, publishedAt: "soon" } }, 200],
    ["another shape", { summary }, 200],
    ["an error", { code: "areas_unavailable" }, 503],
  ])("Given %s, WhenAsked_ThenAFailure", async (_, body, status) => {
    expect(await ask(body, status).answer).toEqual({ ok: false });
  });
});

describe("videoSummaryFor", () => {
  const point = { latitude: 37.8989, longitude: -107.7128 };
  const areas = (latitude: number): Promise<AreasResult> =>
    Promise.resolve({
      ok: true,
      areas: [{ id: "a1", name: "Red Mountain", placeName: "", ...point, latitude, createdAt: "" }],
    } as unknown as AreasResult);
  const shown = { summary, ...none, video };

  it("GivenASavedArea_ThenItsSummary_AndNothingForAnyOtherPointOrAFailure", async () => {
    const load = vi.fn(() => Promise.resolve<VideoSummaryResult>({ ok: true, video: shown }));
    expect(await videoSummaryFor(areas(point.latitude), point, load)).toEqual(shown);
    expect(await videoSummaryFor(areas(40), point, load)).toBeNull();
    expect(load.mock.calls).toEqual([["a1"]]);
    const failed = () => Promise.resolve<VideoSummaryResult>({ ok: false });
    expect(await videoSummaryFor(areas(point.latitude), point, failed)).toBeNull();
  });
});

describe("the section and its line in Sources", () => {
  it("GivenASummary_WhenShown_ThenTheVideosDateInThePointsZoneAndItsLink", () => {
    const props = { video: { summary, ...none, video }, zone: "America/Denver" };
    const html = renderToStaticMarkup(<VideoSummarySection {...props} />);
    expect(html).toMatch(
      /Summarized by AI from his video\. <span[^>]*>Video from <time dateTime="[^"]+Z">Wed, Dec 30, [\d:]+ [AP]M MST<\/time><\/span>\./,
    );
    expect(html).toContain(
      `<a class="standalone-link" href="${video.url}" rel="noreferrer">Watch it on YouTube</a>`,
    );
    expect(html).toContain(summary);
    const line = renderToStaticMarkup(<VideoSourceLine {...props} />);
    expect(line).toContain("</a>, Wed, Dec 30, YouTube.");
  });

  const html = (fields: Partial<ApiVideoSummary>) =>
    renderToStaticMarkup(
      <VideoSummarySection video={{ summary, ...none, ...fields, video }} zone="America/Denver" />,
    );
  const labels = (markup: string) =>
    [...markup.matchAll(/<dt>(.*?)<\/dt>/g)].map(([, text]) => text);

  it("GivenEveryLine_WhenShown_ThenTheTakeawayFirstAndTheLinesInOrder", () => {
    const markup = html(lines);
    expect(markup.indexOf(summary)).toBeLessThan(markup.indexOf("<dl"));
    expect(labels(markup)).toEqual([
      "Storms",
      "How much",
      "How sure he is",
      "What changed",
      "Wind and temperature",
    ]);
    expect(markup).toContain(
      "<dt>Storms</dt><dd>Jan 2 to 4: The one to watch.</dd><dd>Jan 8: A weak one.</dd>",
    );
    expect(markup).toContain("<dt>How sure he is</dt><dd>Not sure of it.</dd>");
  });

  it("GivenSomeLines_WhenShown_ThenOnlyThoseWithContent", () => {
    expect(labels(html({ changed: "Slower.", amounts: "A foot." }))).toEqual([
      "How much",
      "What changed",
    ]);
  });

  it("GivenNoTakeaway_WhenShown_ThenTheLinesRightAfterTheNote", () => {
    const markup = html({ summary: "", changed: "Slower." });
    expect(markup).toContain('</a></p><dl class="video-lines">');
    expect(labels(markup)).toEqual(["What changed"]);
  });

  it("GivenAPhone_WhenShown_ThenEachLabelSitsAboveItsTextAndLongWordsWrap", () => {
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    const phone = css.lastIndexOf(".video-lines > div {");
    expect(css.lastIndexOf("@media", phone)).toBe(
      css.lastIndexOf("@media (max-width: 700px)", phone),
    );
    expect(css.slice(phone)).toMatch(
      /^\.video-lines > div \{\s*grid-template-columns: minmax\(0, 1fr\);/,
    );
    expect(css).toMatch(/\.video-lines dd \{[^}]*overflow-wrap: anywhere;/);
  });

  it("GivenNoLines_WhenShown_ThenTheSummaryAlone", () => {
    expect(html({})).toContain(summary);
    expect(html({})).not.toContain("<dl");
  });
});

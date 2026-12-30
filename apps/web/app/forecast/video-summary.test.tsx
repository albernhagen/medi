import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { createMediApiClient } from "../../lib/medi-api-client";
import type { AreasResult } from "../areas/areas";
import { videoSummaryFor, type VideoSummaryResult } from "./video-summary";
import { VideoSourceLine, VideoSummarySection } from "./video-summary-section";

// Every summary here is invented.
const video = {
  title: "Mountain Weather Update",
  url: "https://www.youtube.com/watch?v=aaaaaaaaaa1",
  publishedAt: "2026-12-31T02:00:00Z",
};
const summary = "Invented snow for the San Juans.";

const ask = (body: unknown, status = 200) => {
  const fetch = vi.fn((url: string) =>
    Promise.resolve(new Response(url ? JSON.stringify(body) : "", { status })),
  );
  const client = createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "t" });
  return { fetch, answer: client.getAreaVideoSummary("a1") };
};

describe("getAreaVideoSummary (GET /areas/{id}/video-summary)", () => {
  it("GivenASummary_WhenAsked_ThenItsTextAndVideo", async () => {
    const { fetch, answer } = ask({ areaId: "a1", summary, video });
    expect(await answer).toEqual({ ok: true, video: { summary, video } });
    expect(fetch.mock.calls[0]![0]).toBe("http://api:8080/areas/a1/video-summary");
  });

  it("GivenNothingToShow_WhenAsked_ThenNull", async () => {
    expect(await ask({ areaId: "a1", video: null }).answer).toEqual({ ok: true, video: null });
  });

  it.each([
    ["a script link", { summary, video: { ...video, url: "javascript:alert(1)" } }, 200],
    ["no text", { summary: "", video }, 200],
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
  const shown = { summary, video };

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
    const props = { video: { summary, video }, zone: "America/Denver" };
    const html = renderToStaticMarkup(<VideoSummarySection {...props} />);
    expect(html).toContain("Summarized by AI from his video of Wed, Dec 30.");
    expect(html).toContain(`<a href="${video.url}" rel="noreferrer">Watch it on YouTube</a>`);
    expect(html).toContain(summary);
    const line = renderToStaticMarkup(<VideoSourceLine {...props} />);
    expect(line).toContain("</a>, Wed, Dec 30, YouTube.");
  });
});

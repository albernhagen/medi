import { readFileSync } from "node:fs";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { createMediApiClient } from "../../lib/medi-api-client";
import { oldVideoText, type ApiVideoSummary, type VideoSummaryResult } from "./video-summary";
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
const rest = { restOfState: "The north does best.", state: "Colorado" };
const noRest = { restOfState: "", state: "" };
const none = {
  storms: [],
  amounts: "",
  dependsOn: "",
  changed: "",
  windAndTemperature: "",
  ...noRest,
};

const ask = (body: unknown, status = 200) => {
  const fetch = vi.fn((url: string) =>
    Promise.resolve(new Response(url ? JSON.stringify(body) : "", { status })),
  );
  const client = createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "t" });
  return { fetch, answer: client.getAreaVideoSummary("a1") };
};

describe("getAreaVideoSummary (GET /areas/{id}/video-summary)", () => {
  it("GivenASummary_WhenAsked_ThenItsTakeawayLinesAndVideo", async () => {
    const { fetch, answer } = ask({ areaId: "a1", summary, ...lines, ...rest, video });
    expect(await answer).toEqual({
      ok: true,
      newest: null,
      video: { summary, ...lines, ...rest, video },
    });
    expect(fetch.mock.calls[0]![0]).toBe("http://api:8080/areas/a1/video-summary");
  });

  it("GivenAnApiWithNoRestOfTheState_WhenAsked_ThenTheOtherLinesAsBefore", async () => {
    const { answer } = ask({ areaId: "a1", summary, ...lines, video });
    expect(await answer).toEqual({
      ok: true,
      newest: null,
      video: { summary, ...lines, ...noRest, video },
    });
  });

  it("GivenOnlyTheRestOfTheState_WhenAsked_ThenItAlone_AndNothingWithoutTheStatesName", async () => {
    const { answer } = ask({ areaId: "a1", ...rest, video });
    expect(await answer).toEqual({
      ok: true,
      newest: null,
      video: { summary: "", ...none, ...rest, video },
    });
    const { answer: nameless } = ask({ areaId: "a1", restOfState: rest.restOfState, video });
    expect(await nameless).toEqual({ ok: false });
  });

  it("GivenOnlyTheOldSummaryField_WhenAsked_ThenItWithNoLines", async () => {
    const { answer } = ask({ areaId: "a1", summary, video });
    expect(await answer).toEqual({ ok: true, newest: null, video: { summary, ...none, video } });
  });

  it("GivenNoTakeaway_WhenAsked_ThenTheLinesAlone", async () => {
    const { answer } = ask({ areaId: "a1", changed: lines.changed, video });
    const kept = { summary: "", ...none, changed: lines.changed, video };
    expect(await answer).toEqual({ ok: true, newest: null, video: kept });
  });

  it("GivenOddLines_WhenAsked_ThenOnlyThoseAreLeftOut", async () => {
    const odd = { storms: [{ when: "Jan 2" }], amounts: 8, dependsOn: "x".repeat(2_001) };
    const { answer } = ask({ summary, ...lines, ...odd, video });
    const kept = { ...lines, ...noRest, storms: [], amounts: "", dependsOn: "" };
    expect(await answer).toEqual({ ok: true, newest: null, video: { summary, ...kept, video } });
  });

  it("GivenNothingToShow_WhenAsked_ThenNull", async () => {
    const none = { ok: true, video: null, newest: null };
    expect(await ask({ areaId: "a1", video: null }).answer).toEqual(none);
  });

  it("GivenANewerVideo_WhenAsked_ThenItToo_AndABadOneDropsOnlyItself (MEDI-907)", async () => {
    const newestVideo = { ...video, url: "https://www.youtube.com/watch?v=aaaaaaaaaa2" };
    expect(await ask({ video: null, newestVideo }).answer).toEqual({
      ok: true,
      video: null,
      newest: newestVideo,
    });
    expect(await ask({ summary, video, newestVideo }).answer).toMatchObject({
      newest: newestVideo,
    });
    const bad = { ...newestVideo, url: "javascript:alert(1)" };
    expect(await ask({ summary, video, newestVideo: bad }).answer).toEqual({
      ok: true,
      video: { summary, ...none, video },
      newest: null,
    });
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

describe("the words for an older video (MEDI-907)", () => {
  const now = new Date("2026-12-31T23:00:00Z"); // 4 PM in Denver
  it.each([
    ["today's", "2026-12-31T17:06:00Z", null],
    ["yesterday's, just after midnight", "2026-12-30T07:01:00Z", null],
    ["the day before's, just before midnight", "2026-12-30T06:59:00Z", "Tue, Dec 29"],
    ["three days old", "2026-12-28T17:00:00Z", "Mon, Dec 28"],
  ])("Given %s_ThenOnlyAnOlderOneIsNamedByItsDay", (_, publishedAt, day) => {
    expect(oldVideoText(publishedAt, "America/Denver", now)).toBe(
      day && `From his video of ${day}. Medi has no newer summary for this area yet.`,
    );
  });

  it("GivenTheYearOrTheClocksChange_ThenTheDaysStillCount", () => {
    const at = (iso: string) => new Date(iso);
    expect(oldVideoText("2026-12-31T17:00:00Z", "America/Denver", at("2027-01-01T18:00:00Z"))).toBe(
      null,
    );
    expect(
      oldVideoText("2027-03-13T17:00:00Z", "America/Denver", at("2027-03-15T06:30:00Z")),
    ).toContain("Sat, Mar 13");
  });
});

describe("the section and its line in Sources", () => {
  const zone = "America/Denver";
  const now = new Date("2026-12-31T23:00:00Z");
  const section = (result: VideoSummaryResult) =>
    renderToStaticMarkup(<VideoSummarySection result={result} zone={zone} now={now} />);

  it("GivenASummary_WhenShown_ThenTheVideosDateInThePointsZoneAndItsLink", () => {
    const html = section({ ok: true, video: { summary, ...none, video }, newest: null });
    expect(html).toMatch(
      /Summarized by AI from his video\. <span[^>]*>Video from <time dateTime="[^"]+Z">Wed, Dec 30, [\d:]+ [AP]M MST<\/time><\/span>\./,
    );
    expect(html).toContain(
      `<a class="standalone-link" href="${video.url}" rel="noreferrer">Watch it on YouTube</a>`,
    );
    expect(html).toContain(summary);
    const line = renderToStaticMarkup(<VideoSourceLine video={video} zone={zone} />);
    expect(line).toContain("</a>, Wed, Dec 30, YouTube.");
    expect(html).not.toContain("From his video of");
    expect(html).not.toContain("newest video");
  });

  const newest = {
    ...video,
    url: "https://www.youtube.com/watch?v=aaaaaaaaaa2",
    publishedAt: "2026-12-31T17:06:00Z",
  };
  const newestLink = `<a class="standalone-link" href="${newest.url}" rel="noreferrer">Watch his newest video, Thu, Dec 31</a>`;

  it("GivenAnOlderVideosSummary_WhenShown_ThenItSaysSoFirstAndLinksToTheNewest (MEDI-907)", () => {
    const old = { ...video, publishedAt: "2026-12-28T17:00:00Z" };
    const html = section({ ok: true, video: { summary, ...none, video: old }, newest });
    const words = "From his video of Mon, Dec 28. Medi has no newer summary for this area yet.";
    expect(html.indexOf(words)).toBeGreaterThan(0);
    expect(html.indexOf(words)).toBeLessThan(html.indexOf(summary));
    expect(html).toContain(newestLink);
    expect(html).toContain(">Mon, Dec 28, 10:00 AM MST</time>");
  });

  it("GivenNothingStored_WhenShown_ThenItSaysSoWithTheNewestVideo_AndNeverThatHeSaidNothing (MEDI-907)", () => {
    const html = section({ ok: true, video: null, newest });
    expect(html).toContain("<p>No summary for this area yet.</p>");
    expect(html).toContain(newestLink);
    const bare = section({ ok: true, video: null, newest: null });
    expect(bare).toContain("No summary for this area yet.");
    expect(bare).not.toContain("<a");
    const failed = section({ ok: false });
    expect(failed).toContain("The summary of his video couldn&#x27;t be loaded.");
    for (const text of [html, bare, failed]) {
      expect(text).toContain("What Chris Tomer says</h2>");
      expect(text).not.toMatch(/nothing|didn.{1,6}t say/i);
    }
  });

  const html = (fields: Partial<ApiVideoSummary>) =>
    section({ ok: true, video: { summary, ...none, ...fields, video }, newest: null });
  const labels = (markup: string) =>
    [...markup.matchAll(/<dt>(.*?)<\/dt>/g)].map(([, text]) => text);

  it("GivenEveryLine_WhenShown_ThenTheTakeawayFirstAndTheLinesInOrder", () => {
    const markup = html({ ...lines, ...rest });
    expect(markup.indexOf(summary)).toBeLessThan(markup.indexOf("<dl"));
    expect(labels(markup)).toEqual([
      "Storms",
      "How much",
      "Rest of Colorado",
      "How sure he is",
      "What changed",
      "Wind and temperature",
    ]);
    expect(markup).toContain(
      "<dt>Storms</dt><dd>Jan 2 to 4: The one to watch.</dd><dd>Jan 8: A weak one.</dd>",
    );
    expect(markup).toContain("<dt>How sure he is</dt><dd>Not sure of it.</dd>");
    expect(markup).toContain("<dt>Rest of Colorado</dt><dd>The north does best.</dd>");
  });

  it("GivenNoRestOfTheState_WhenShown_ThenTheOtherLinesAsBefore", () => {
    expect(labels(html(lines))).toHaveLength(5);
    expect(html({ ...lines, state: "Colorado" })).not.toContain("Rest of");
    expect(html({ ...lines, restOfState: "The north does best." })).not.toContain("Rest of");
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

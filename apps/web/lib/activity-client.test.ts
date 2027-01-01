import { describe, expect, it, vi } from "vitest";
import {
  activityBody,
  avalancheBody,
  reportBody,
  sixAvalanches,
  sourceBody,
} from "../app/forecast/activity-sample";
import {
  ACTIVITY_MAX_REPORTS,
  ACTIVITY_REGION_MAX_CHARS,
  ACTIVITY_STRENGTH_MAX_CHARS,
  createMediApiClient,
  REPORT_COMMENTS_MAX_CHARS,
  SignedOutError,
  toApiActivity,
} from "./medi-api-client";

const coords = { latitude: 39.1, longitude: -107.6 };

function client(respond: () => Promise<Response>) {
  const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(() => respond());
  return { fetch, api: createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "t" }) };
}
const json = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  Promise.resolve(new Response(JSON.stringify(body), { status, headers }));

describe("getAvalancheActivity", () => {
  it("GivenTheApiAnswers_ThenAsksForThePointAndDaysAndKeepsWhatThePageShows", async () => {
    const { fetch, api } = client(() => json(activityBody(sixAvalanches())));
    const result = await api.getAvalancheActivity(coords, 30);
    expect(fetch.mock.calls[0]![0]).toBe(
      "http://api:8080/avalanche/activity?days=30&latitude=39.1&longitude=-107.6",
    );
    if (!result.ok) throw new Error("not read");
    expect(result.activity.reports).toHaveLength(6);
    expect(result.activity.reports[0]).toEqual({
      source: "caic",
      id: "report-r1",
      url: "https://avalanche.state.co.us/invented/1",
      date: "2026-02-19",
      distanceMiles: 3.24,
      title: "<img src=x onerror=alert(1)>",
      region: "<b>Somewhere</b>",
      text: "<script>alert(1)</script> met Jane Invented",
      sawAvalanche: true,
      instability: [],
      approximateLocation: false,
      avalanches: [{ size: 2.5, trigger: "person", aspects: ["N"], elevations: ["nearTreeline"] }],
    });
  });

  it("GivenAFailure_ThenSaysWhich", async () => {
    const limited = () => json({ code: "rate_limited" }, 429, { "retry-after": "40" });
    expect(await client(limited).api.getAvalancheActivity(coords, 7)).toEqual({
      ok: false,
      failure: "rate_limited",
      retryAfterSeconds: 40,
    });
    for (const answer of [
      () => json({ code: "store_unavailable" }, 503),
      () => json({ reports: "odd" }),
      () => Promise.reject(new DOMException("t", "TimeoutError")),
    ]) {
      expect(await client(answer).api.getAvalancheActivity(coords, 7)).toEqual({ ok: false });
    }
    const refused = client(() => json({ code: "unauthenticated" }, 401)).api;
    await expect(refused.getAvalancheActivity(coords, 7)).rejects.toBeInstanceOf(SignedOutError);
  });
});

describe("toApiActivity", () => {
  it("GivenOddReports_ThenOnlyThoseAreLeftOut", () => {
    const reports = [
      reportBody(1, [avalancheBody()]),
      reportBody(2, [avalancheBody()], { url: "javascript:alert(1)" }),
      reportBody(3, [avalancheBody()], { date: "yesterday" }),
      reportBody(4, [avalancheBody()], { distanceMiles: -1 }),
      reportBody(5, [avalancheBody({ size: 9 })]),
      reportBody(6, [avalancheBody({ aspects: "N" })]),
    ];
    const body = { ...activityBody([]), reports };
    expect(toApiActivity(body)!.reports.map((r) => r.id)).toEqual(["report-r1"]);
  });

  it("GivenOddOrLongWords_ThenTheyAreCutOrLeftOutButTheReportStays", () => {
    const report = reportBody(1, [avalancheBody()], {
      title: 5,
      region: "r".repeat(ACTIVITY_REGION_MAX_CHARS + 1),
      text: "t".repeat(REPORT_COMMENTS_MAX_CHARS + 1),
      sawAvalanche: "yes",
      approximateLocation: "no",
      instability: [
        { sign: "cracking", strength: "s".repeat(ACTIVITY_STRENGTH_MAX_CHARS + 1) },
        { sign: "windLoading", strength: "" },
        "collapsing",
      ],
    });
    const [kept] = toApiActivity({ ...activityBody([]), reports: [report] })!.reports;
    expect(kept).toMatchObject({ title: "", sawAvalanche: false, approximateLocation: false });
    expect(kept!.region).toHaveLength(ACTIVITY_REGION_MAX_CHARS);
    expect(kept!.text).toHaveLength(REPORT_COMMENTS_MAX_CHARS);
    expect(kept!.instability).toEqual([
      { sign: "cracking", strength: "s".repeat(ACTIVITY_STRENGTH_MAX_CHARS) },
    ]);
  });

  it.each([
    ["not an object", "x"],
    ["no summary", { ...activityBody([]), summary: undefined }],
    ["a count that isn't one", { ...activityBody([]), summary: { avalanches: 1.5 } }],
    [
      "no report counts",
      {
        ...activityBody([]),
        summary: { ...activityBody([]).summary, reportsWithCracking: undefined },
      },
    ],
    [
      "too many reports",
      activityBody(Array.from({ length: ACTIVITY_MAX_REPORTS + 1 }, () => reportBody(1, []))),
    ],
    ["a source with no link", activityBody([], { sources: [sourceBody({ url: "http://x" })] })],
    ["an unknown status", activityBody([], { sources: [sourceBody({ status: "odd" })] })],
  ])("Given_%s_ThenUndefined", (_, body) => {
    expect(toApiActivity(body)).toBeUndefined();
  });
});

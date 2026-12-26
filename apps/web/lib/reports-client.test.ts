import { describe, expect, it, vi } from "vitest";
import {
  createMediApiClient,
  REPORT_COMMENTS_MAX_CHARS,
  SignedOutError,
  toApiPublicReports,
} from "./medi-api-client";

const coords = { latitude: 51.3014, longitude: -117.52 };

function client(respond: () => Promise<Response>) {
  const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(() => respond());
  return { fetch, api: createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "t" }) };
}

const json = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));

const report = (change: Record<string, unknown> = {}) => ({
  id: "abc",
  date: "2026-12-24",
  distanceMiles: 4.2,
  title: "A day out",
  region: "Selkirks",
  activities: ["skiing"],
  sawAvalanche: true,
  instability: ["whumpfing"],
  comments: "Line one\nLine two",
  avalanches: [
    {
      size: "1",
      aspect: "W",
      elevation: "belowTreeline",
      trigger: "natural",
      problem: "stormSlab",
    },
  ],
  ...change,
});

describe("getPublicReports", () => {
  it("GivenTheApiAnswers_ThenCallsTheRouteAndKeepsTheReports", async () => {
    const { fetch, api } = client(() =>
      json({
        reports: [report()],
        total: 3,
        source: { name: "x", url: "https://avalanche.ca/min" },
      }),
    );
    const result = await api.getPublicReports(coords);
    expect(result).toEqual({ ok: true, reports: { reports: [report()], total: 3 } });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/avalanche/reports?latitude=51.3014&longitude=-117.52");
    expect(init?.cache).toBe("no-store");
    expect((init?.headers as Record<string, string>).authorization).toBe("Bearer t");
  });

  it.each([502, 400, 500])("GivenHttp %s_ThenItFailed", async (status) => {
    const { api } = client(() => json({ code: "source_failed" }, status));
    expect(await api.getPublicReports(coords)).toEqual({ ok: false });
  });

  it("GivenA401_ThenTheSessionIsRefused", async () => {
    const { api } = client(() => json({ code: "unauthenticated" }, 401));
    await expect(api.getPublicReports(coords)).rejects.toBeInstanceOf(SignedOutError);
  });

  it("GivenATimeout_ThenItFailed", async () => {
    const { api } = client(() => Promise.reject(new DOMException("t", "TimeoutError")));
    expect(await api.getPublicReports(coords)).toEqual({ ok: false });
  });
});

describe("toApiPublicReports", () => {
  it("GivenOddReports_ThenOnlyThoseAreLeftOut", () => {
    const body = {
      reports: [
        report(),
        report({ id: 5 }),
        report({ date: "yesterday" }),
        report({ sawAvalanche: "yes" }),
        report({ comments: "x".repeat(REPORT_COMMENTS_MAX_CHARS + 1) }),
        report({ avalanches: [{ size: 1 }] }),
        report({ comments: undefined, instability: undefined, avalanches: undefined }),
      ],
      total: 7,
    };
    const got = toApiPublicReports(body);
    expect(got?.reports).toHaveLength(2);
    expect(got?.reports[1]).toMatchObject({ comments: "", instability: [], avalanches: [] });
  });

  it.each([
    ["no list", { total: 0 }],
    ["no total", { reports: [] }],
    ["too many", { reports: Array.from({ length: 21 }, () => report()), total: 21 }],
    ["not an object", "reports"],
  ])("GivenABodyWith %s_ThenUndefined", (_, body) => {
    expect(toApiPublicReports(body)).toBeUndefined();
  });
});

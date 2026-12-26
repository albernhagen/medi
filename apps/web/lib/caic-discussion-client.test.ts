import { describe, expect, it, vi } from "vitest";
import {
  CAIC_DISCUSSION_MAX_CHARS,
  createMediApiClient,
  SignedOutError,
  toApiCaicDiscussion,
} from "./medi-api-client";

const coords = { latitude: 39.5, longitude: -106 };

function client(respond: () => Promise<Response>) {
  const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(() => respond());
  return { fetch, api: createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "t" }) };
}

const json = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));

// Invented text in CAIC's shape.
const shown = (change: Record<string, unknown> = {}) => ({
  status: "shown",
  source: { name: "Colorado Avalanche Information Center", url: "https://avalanche.state.co.us/" },
  discussion: {
    title: "Central Mountains",
    issuedAt: "2026-12-25T23:30:00Z",
    expiresAt: "2026-12-26T23:30:00Z",
    expired: false,
    content: "<p>Invented words.</p>",
    ...change,
  },
});

describe("getCaicDiscussion", () => {
  it("GivenTheOwnersAnswer_ThenCallsTheRouteAndKeepsTheText", async () => {
    const { fetch, api } = client(() => json(shown()));
    expect(await api.getCaicDiscussion(coords)).toEqual({
      ok: true,
      answer: {
        status: "shown",
        discussion: {
          title: "Central Mountains",
          issuedAt: "2026-12-25T23:30:00Z",
          expiresAt: "2026-12-26T23:30:00Z",
          expired: false,
          content: "<p>Invented words.</p>",
        },
      },
    });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/avalanche/discussion?latitude=39.5&longitude=-106");
    expect(init?.cache).toBe("no-store");
  });

  it("GivenLinkOnly_ThenNoDiscussionEvenIfOneIsSent", async () => {
    const { api } = client(() => json({ ...shown(), status: "link_only" }));
    expect(await api.getCaicDiscussion(coords)).toEqual({
      ok: true,
      answer: { status: "link_only", discussion: null },
    });
  });

  it.each([404, 502, 500])("GivenHttp %s_ThenItFailed", async (status) => {
    const { api } = client(() => json({ code: "not_caic" }, status));
    expect(await api.getCaicDiscussion(coords)).toEqual({ ok: false });
  });

  it("Given401_ThenSignedOut", async () => {
    const { api } = client(() => json({ code: "unauthenticated" }, 401));
    await expect(api.getCaicDiscussion(coords)).rejects.toBeInstanceOf(SignedOutError);
  });
});

describe("toApiCaicDiscussion", () => {
  it("GivenNoExpiryTime_ThenExpired", () => {
    expect(
      toApiCaicDiscussion(shown({ expiresAt: "0001-01-01T00:00:00Z", expired: false }))?.discussion,
    ).toMatchObject({ expiresAt: null, expired: true });
  });

  it.each([
    ["an unknown status", { status: "secret" }],
    ["shown with no text", { status: "shown", discussion: null }],
    ["a bad issue time", shown({ issuedAt: "soon" })],
    ["text that is too long", shown({ content: "x".repeat(CAIC_DISCUSSION_MAX_CHARS + 1) })],
    ["a missing expired flag", shown({ expired: undefined })],
  ])("Given %s_ThenUndefined", (_, body) => {
    expect(toApiCaicDiscussion(body)).toBeUndefined();
  });
});

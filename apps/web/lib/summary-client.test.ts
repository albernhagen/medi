import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, SignedOutError } from "./medi-api-client";

type Fetch = (url: string, init?: RequestInit) => Promise<Response>;

const api = (respond: Fetch) => {
  const fetch = vi.fn<Fetch>(respond);
  return {
    fetch,
    client: createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "token-1" }),
  };
};
const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));

const ride = {
  title: "",
  where: "S, below treeline",
  places: [{ aspects: ["S"], bands: ["below"] }],
  reason: "Low danger below treeline.",
};
const avoid = {
  title: "Wind Slab",
  where: "N to E, above treeline",
  places: [{ aspects: ["N", "NE", "E"], bands: ["above"] }],
  reason: "Likelihood possible.",
};

/** The API's answer as GET /areas/{id}/summary sends it. */
const answer = {
  areaId: "a1",
  status: "ready",
  summary: "Light snow overnight. Moderate danger.",
  suggestions: {
    ride: [ride],
    avoid: [avoid],
  },
  watch: ["Wind loading on ridges"],
  gaps: [],
  createdAt: "2026-12-27T14:00:00Z",
  forecastUrl: "https://avalanche.state.co.us/forecasts/",
};

describe("getAreaSummary (GET /areas/{id}/summary)", () => {
  it("GivenTheApiAnswers_WhenAsked_ThenTheSummaryFromTheAreasRouteWithTheBearerToken", async () => {
    const { client, fetch } = api(() => reply(answer));
    expect(await client.getAreaSummary("a1")).toEqual({
      ok: true,
      summary: {
        status: "ready",
        summary: "Light snow overnight. Moderate danger.",
        ride: [ride],
        avoid: [avoid],
        watch: ["Wind loading on ridges"],
        gaps: [],
        createdAt: "2026-12-27T14:00:00Z",
        forecastUrl: "https://avalanche.state.co.us/forecasts/",
      },
    });
    const [url, init] = fetch.mock.calls[0]!;
    expect(url).toBe("http://api:8080/areas/a1/summary");
    expect((init?.headers as Record<string, string>).authorization).toBe("Bearer token-1");
  });

  it("GivenNoSummary_WhenTheLimitIsReached_ThenTheStatusWithEmptyLists", async () => {
    const { client } = api(() => reply({ areaId: "a1", status: "limit_reached", forecastUrl: "" }));
    expect(await client.getAreaSummary("a1")).toEqual({
      ok: true,
      summary: {
        status: "limit_reached",
        summary: "",
        ride: [],
        avoid: [],
        watch: [],
        gaps: [],
        createdAt: null,
        forecastUrl: "",
      },
    });
  });

  it("GivenAnHttpForecastLink_WhenAsked_ThenTheSummaryKeepsTheLink", async () => {
    // Some centers' own pages are still http, such as NWAC's (MEDI-668).
    const forecastUrl = "http://www.nwac.us/avalanche-forecast/#/snoqualmie-pass";
    const { client } = api(() => reply({ ...answer, forecastUrl }));
    expect(await client.getAreaSummary("a1")).toMatchObject({
      ok: true,
      summary: { summary: answer.summary, forecastUrl },
    });
  });

  it.each([
    ["a script", "javascript:alert(1)"],
    ["a data URL", "data:text/html,hello"],
    ["a relative path", "/forecasts"],
    ["not a string", 7],
  ])(
    "GivenAForecastLinkThatIs %s_WhenAsked_ThenTheSummaryWithoutTheLink",
    async (_name, forecastUrl) => {
      const { client } = api(() => reply({ ...answer, forecastUrl }));
      expect(await client.getAreaSummary("a1")).toMatchObject({
        ok: true,
        summary: { summary: answer.summary, forecastUrl: "" },
      });
    },
  );

  it("GivenAnIdThatIsntPlain_WhenAsked_ThenNoCall", async () => {
    const { client, fetch } = api(() => reply(answer));
    expect(await client.getAreaSummary("../me")).toEqual({ ok: false });
    expect(fetch).not.toHaveBeenCalled();
  });

  it.each([
    ["404", () => reply({ code: "not_found" }, 404)],
    ["a timeout", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
    ["an unknown status", () => reply({ ...answer, status: "sunny" })],
    [
      "a band that isn't one",
      () =>
        reply({
          ...answer,
          suggestions: { ride: [{ ...ride, places: [{ aspects: ["S"], bands: ["x"] }] }] },
        }),
    ],
    [
      "a line with no title and no place",
      () => reply({ ...answer, suggestions: { ride: [{ ...ride, where: "" }] } }),
    ],
  ])("GivenTheApiAnswers %s_WhenAsked_ThenItDidntLoad", async (_name, respond) => {
    expect(await api(respond).client.getAreaSummary("a1")).toEqual({ ok: false });
  });

  it("GivenTheSessionEnded_WhenAsked_ThenThrowsSignedOutError", async () => {
    const { client } = api(() => reply({ code: "unauthenticated" }, 401));
    await expect(client.getAreaSummary("a1")).rejects.toBeInstanceOf(SignedOutError);
  });
});

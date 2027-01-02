import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, SignedOutError } from "./medi-api-client";

// The choice of models for the charts (MEDI-428), as docs/features/model-key.md has its routes.

const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));
const api = (respond: () => Promise<Response>) => {
  const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(respond);
  const baseUrl = "http://api:8080";
  return { fetch, client: createMediApiClient({ baseUrl, fetch, token: "token-1", log: vi.fn() }) };
};
const failures = [
  ["503", () => reply({ code: "chart_models_unavailable" }, 503)],
  ["429", () => reply({ code: "rate_limited" }, 429)],
  ["a timeout", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
  ["not JSON", () => Promise.resolve(new Response("<html>"))],
] as const;

describe("getChartModels (GET /chart-models)", () => {
  it.each([[null], [[]], [["EcmwIfs", "RetiredModel"]]])(
    "GivenTheApiAnswers_%j_ThenNoChoiceAndEveryModelAreKeptApart",
    async (hidden) => {
      const { client, fetch } = api(() => reply({ hidden }));
      expect(await client.getChartModels()).toEqual({ ok: true, hidden });
      const [url, init] = fetch.mock.calls[0]!;
      expect([init?.method, url]).toEqual(["GET", "http://api:8080/chart-models"]);
      expect((init?.headers as Record<string, string>).authorization).toBe("Bearer token-1");
    },
  );

  it.each([
    ...failures,
    ["no list", () => reply({})],
    ["an odd id", () => reply({ hidden: ["<b>"] })],
    ["21 ids", () => reply({ hidden: Array(21).fill("EcmwIfs") })],
  ] as const)("GivenTheApiAnswers %s_ThenItCouldntBeRead", async (_name, respond) => {
    expect(await api(respond).client.getChartModels()).toEqual({ ok: false });
  });
});

describe("setChartModels (PUT /chart-models)", () => {
  it("GivenAList_ThenItIsSentWholeAndSaved", async () => {
    const { client, fetch } = api(() => reply({ hidden: [] }));
    expect(await client.setChartModels([])).toEqual({ ok: true });
    const [url, init] = fetch.mock.calls[0]!;
    expect([init?.method, url, init?.body]).toEqual([
      "PUT",
      "http://api:8080/chart-models",
      '{"hidden":[]}',
    ]);
  });

  it.each([...failures, ["400", () => reply({ code: "invalid_models" }, 400)]] as const)(
    "GivenTheApiAnswers %s_ThenItIsNotSaved",
    async (_name, respond) => {
      expect(await api(respond).client.setChartModels(["EcmwIfs"])).toEqual({ ok: false });
    },
  );

  it("GivenTheSessionEnded_ThenThrowsSignedOutError", async () => {
    const { client } = api(() => reply({ code: "unauthenticated" }, 401));
    await expect(client.setChartModels([])).rejects.toBeInstanceOf(SignedOutError);
    await expect(client.getChartModels()).rejects.toBeInstanceOf(SignedOutError);
  });
});

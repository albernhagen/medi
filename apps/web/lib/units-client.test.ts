import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, SignedOutError } from "./medi-api-client";

// PUT /me/units (MEDI-901), as docs/features/unit-choice.md has it.

const reply = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  Promise.resolve(new Response(JSON.stringify(body), { status, headers }));
const api = (respond: () => Promise<Response>) => {
  const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(respond);
  const client = createMediApiClient({
    baseUrl: "http://api:8080",
    fetch,
    token: "token-1",
    log: vi.fn(),
  });
  return { fetch, client };
};

describe("setUnits (PUT /me/units)", () => {
  it("GivenTheApiSavesIt_ThenOk_SentOnceWithTheSessionsToken", async () => {
    const { fetch, client } = api(() => reply({ units: "metric" }));
    expect(await client.setUnits("metric")).toEqual({ ok: true });
    expect(fetch).toHaveBeenCalledTimes(1);
    const [url, init] = fetch.mock.calls[0]!;
    expect([init?.method, url, init?.body]).toEqual([
      "PUT",
      "http://api:8080/me/units",
      '{"units":"metric"}',
    ]);
    expect((init?.headers as Record<string, string>).authorization).toBe("Bearer token-1");
  });

  it.each([
    ["503", () => reply({ code: "units_unavailable" }, 503)],
    ["400", () => reply({ code: "invalid_units" }, 400)],
  ])("Given %s_ThenItDidntSave", async (_name, respond) => {
    expect(await api(respond).client.setUnits("metric")).toEqual({
      ok: false,
      failure: "unavailable",
    });
  });

  it.each([
    ["a timeout", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
    ["not JSON", () => Promise.resolve(new Response("<html>"))],
    ["the other units", () => reply({ units: "imperial" })],
    ["no units", () => reply({})],
  ])("Given %s_ThenItIsUnconfirmed", async (_name, respond) => {
    expect(await api(respond).client.setUnits("metric")).toEqual({
      ok: false,
      failure: "unconfirmed",
    });
  });

  it("GivenTheRateLimit_ThenSaysHowLongToWait", async () => {
    const limited = () => reply({ code: "rate_limited" }, 429, { "Retry-After": "40" });
    expect(await api(limited).client.setUnits("metric")).toEqual({
      ok: false,
      failure: "rate_limited",
      retryAfterSeconds: 40,
    });
  });

  it("GivenTheSessionEnded_ThenThrowsSoThePageGoesToSignIn", async () => {
    const ended = () => reply({ code: "unauthenticated" }, 401);
    await expect(api(ended).client.setUnits("metric")).rejects.toBeInstanceOf(SignedOutError);
  });
});

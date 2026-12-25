import { describe, expect, it, vi } from "vitest";
import { createMediApiClient, SignedOutError } from "./medi-api-client";

const point = { latitude: 39.1, longitude: -107.6 };

describe("createMediApiClient and sign-in (ADR-0062)", () => {
  it("GivenAToken_WhenCallingTheApi_ThenSendsItAsABearerToken", async () => {
    const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(
      async () => new Response("{}", { status: 502 }),
    );
    const api = createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "token-1" });
    await api.getForecastDiscussion(point);
    const headers = fetch.mock.calls[0]?.[1]?.headers as Record<string, string>;
    expect(headers.authorization).toBe("Bearer token-1");
  });

  it("GivenNoToken_WhenCallingTheApi_ThenSendsNoAuthorizationHeader", async () => {
    const fetch = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(
      async () => new Response("{}", { status: 502 }),
    );
    await createMediApiClient({ baseUrl: "http://api:8080", fetch }).getForecastDiscussion(point);
    const headers = fetch.mock.calls[0]?.[1]?.headers as Record<string, string>;
    expect(headers.authorization).toBeUndefined();
  });

  it("GivenTheApiAnswers401_WhenAnyCallReturns_ThenThrowsSignedOutErrorInsteadOfAFailure", async () => {
    const fetch = vi.fn(async () => new Response('{"code":"unauthenticated"}', { status: 401 }));
    const api = createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "old" });
    for (const call of [
      () => api.getWeatherForecast(point),
      () => api.getForecastDiscussion(point),
      () => api.getWeatherProbabilities(point),
      () => api.getTownForecast(point),
      () => api.getAvalancheForecast(point),
    ]) {
      await expect(call()).rejects.toBeInstanceOf(SignedOutError);
    }
  });

  it("GivenTheApiAnswersNotInvited_WhenCalled_ThenThrowsSignedOutErrorThatSaysSo", async () => {
    const fetch = vi.fn(async () => new Response('{"code":"not_invited"}', { status: 403 }));
    const api = createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "t" });
    await expect(api.getWeatherForecast(point)).rejects.toMatchObject({ reason: "not-invited" });
  });

  it("GivenAnother403_WhenCalled_ThenItIsAnOrdinaryFailure", async () => {
    const fetch = vi.fn(async () => new Response("Forbidden", { status: 403 }));
    const api = createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "t" });
    expect(await api.getWeatherForecast(point)).toEqual({ ok: false, failure: "unavailable" });
  });
});

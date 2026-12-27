import { beforeEach, describe, expect, it, vi } from "vitest";
import { createMediApiClient } from "./medi-api-client";
import { getMe } from "./auth-client";
import { clearIdentityTokenCache, getIdentityToken } from "./identity-token";

const AUDIENCE = "https://medi-api-abc-uc.a.run.app";
const NOW = 1_800_000_000_000;

/** A token shaped like a Google identity token: only `exp` matters here. */
function jwt(expSeconds: number): string {
  const part = (v: object) => Buffer.from(JSON.stringify(v)).toString("base64url");
  return `${part({ alg: "RS256" })}.${part({ exp: expSeconds })}.sig`;
}

type Call = { url: string; init?: RequestInit | undefined };

/** Answers the metadata server with `tokens` in turn and every other URL with `api`. */
function fakeFetch(tokens: (string | Error | number)[], api: () => Response = () => json({})) {
  const calls: Call[] = [];
  let next = 0;
  const fetch = vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, init });
    if (!url.startsWith("http://metadata.google.internal/")) return api();
    const item = tokens[Math.min(next++, tokens.length - 1)]!;
    if (item instanceof Error) throw item;
    if (typeof item === "number") return new Response("denied", { status: item });
    return new Response(item);
  });
  const metadata = () => calls.filter((c) => c.url.includes("metadata.google.internal"));
  const apiCalls = () => calls.filter((c) => !c.url.includes("metadata.google.internal"));
  return { fetch, calls, metadata, apiCalls };
}

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status });
}

const point = { latitude: 39.1, longitude: -107.6 };

beforeEach(() => clearIdentityTokenCache());

describe("getIdentityToken", () => {
  it("GivenAnAudience_WhenFetching_ThenAsksTheMetadataServerWithTheFlavorHeader", async () => {
    const { fetch, metadata } = fakeFetch([jwt(NOW / 1000 + 3600)]);
    const token = await getIdentityToken(AUDIENCE, { fetch, nowMs: () => NOW });
    expect(token).toBe(jwt(NOW / 1000 + 3600));
    expect(metadata()[0]!.url).toBe(
      "http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/identity?audience=" +
        encodeURIComponent(AUDIENCE),
    );
    expect(metadata()[0]!.init!.headers).toEqual({ "metadata-flavor": "Google" });
    expect(metadata()[0]!.init!.signal).toBeInstanceOf(AbortSignal);
  });

  it("GivenMoreThanFiveMinutesLeft_WhenAskedAgain_ThenReusesTheToken", async () => {
    const { fetch, metadata } = fakeFetch([jwt(NOW / 1000 + 3600)]);
    await getIdentityToken(AUDIENCE, { fetch, nowMs: () => NOW });
    await getIdentityToken(AUDIENCE, { fetch, nowMs: () => NOW + 54 * 60 * 1000 });
    expect(metadata()).toHaveLength(1);
  });

  it("GivenFiveMinutesOrLessLeft_WhenAskedAgain_ThenFetchesANewToken", async () => {
    const first = jwt(NOW / 1000 + 3600);
    const second = jwt(NOW / 1000 + 7200);
    const { fetch, metadata } = fakeFetch([first, second]);
    await getIdentityToken(AUDIENCE, { fetch, nowMs: () => NOW });
    const later = await getIdentityToken(AUDIENCE, {
      fetch,
      nowMs: () => NOW + 55 * 60 * 1000,
    });
    expect(later).toBe(second);
    expect(metadata()).toHaveLength(2);
  });

  it("GivenTwoCallsAtOnce_WhenNothingIsCached_ThenAsksTheMetadataServerOnce", async () => {
    const { fetch, metadata } = fakeFetch([jwt(NOW / 1000 + 3600)]);
    await Promise.all([
      getIdentityToken(AUDIENCE, { fetch, nowMs: () => NOW }),
      getIdentityToken(AUDIENCE, { fetch, nowMs: () => NOW }),
    ]);
    expect(metadata()).toHaveLength(1);
  });

  it("GivenFailures_WhenFetching_ThenReturnsNullAndLogsNoToken", async () => {
    const secret = "secret-token-value";
    for (const answer of [new Error("down"), 403, "", "x".repeat(5000)]) {
      clearIdentityTokenCache();
      const logs: string[] = [];
      const { fetch } = fakeFetch([answer]);
      expect(await getIdentityToken(AUDIENCE, { fetch, log: (m) => logs.push(m) })).toBeNull();
      expect(logs).toHaveLength(1);
      expect(logs.join(" ")).not.toContain(secret);
    }
  });

  it("GivenATokenWithNoReadableExpiry_WhenAskedAgain_ThenItIsNotCached", async () => {
    const { fetch, metadata } = fakeFetch(["opaque-token"]);
    expect(await getIdentityToken(AUDIENCE, { fetch })).toBe("opaque-token");
    await getIdentityToken(AUDIENCE, { fetch });
    expect(metadata()).toHaveLength(2);
  });
});

describe("createMediApiClient with an audience", () => {
  it("GivenAnAudience_WhenCallingTheApi_ThenSendsBothTokens", async () => {
    const id = jwt(Date.now() / 1000 + 3600);
    const { fetch, apiCalls } = fakeFetch([id]);
    const api = createMediApiClient({
      baseUrl: "https://api.example",
      audience: AUDIENCE,
      fetch,
      token: "firebase-1",
    });
    await api.getForecastDiscussion(point);
    await api.listAreas();
    await api.createArea({ name: "A", ...point });
    expect(apiCalls()).toHaveLength(3);
    for (const call of apiCalls()) {
      const headers = call.init!.headers as Record<string, string>;
      expect(headers.authorization).toBe("Bearer firebase-1");
      expect(headers["x-serverless-authorization"]).toBe(`Bearer ${id}`);
    }
  });

  it("GivenTheIdentityTokenFails_WhenCallingTheApi_ThenUnavailableAndNoApiRequest", async () => {
    const logs: string[] = [];
    const { fetch, apiCalls } = fakeFetch([500]);
    const api = createMediApiClient({
      baseUrl: "https://api.example",
      audience: AUDIENCE,
      fetch,
      token: "firebase-1",
      log: (m) => logs.push(m),
    });
    expect(await api.getWeatherForecast(point)).toEqual({ ok: false, failure: "unavailable" });
    expect(apiCalls()).toHaveLength(0);
    expect(logs.join(" ")).not.toContain("firebase-1");
  });

  it("GivenNoAudience_WhenCallingTheApi_ThenNoHeaderAndNoMetadataCall", async () => {
    const { fetch, calls, metadata } = fakeFetch([jwt(NOW)]);
    const api = createMediApiClient({ baseUrl: "http://api:8080", fetch, token: "t" });
    await api.getForecastDiscussion(point);
    const api2 = createMediApiClient({
      baseUrl: "http://api:8080",
      audience: "  ",
      fetch,
      token: "t",
    });
    await api2.getForecastDiscussion(point);
    expect(metadata()).toHaveLength(0);
    for (const call of calls) {
      expect((call.init!.headers as Record<string, string>)["x-serverless-authorization"]).toBe(
        undefined,
      );
    }
  });

  it.each([401, 403])("GivenCloudRunItselfAnswers%i_WhenCalled_ThenUnavailable", async (status) => {
    const { fetch } = fakeFetch(
      [jwt(Date.now() / 1000 + 3600)],
      () => new Response("<html>refused</html>", { status }),
    );
    const api = createMediApiClient({
      baseUrl: "https://api.example",
      audience: AUDIENCE,
      fetch,
      token: "t",
    });
    expect(await api.getWeatherForecast(point)).toEqual({ ok: false, failure: "unavailable" });
  });
});

describe("getMe with an audience", () => {
  const base = "https://api.example";

  it("GivenAnAudience_WhenAsking_ThenSendsBothTokensOnGetMe", async () => {
    const id = jwt(Date.now() / 1000 + 3600);
    const { fetch, apiCalls } = fakeFetch([id], () => json({ email: "a@b.co" }));
    expect(await getMe("firebase-1", { baseUrl: base, audience: AUDIENCE, fetch })).toEqual({
      kind: "signed-in",
      email: "a@b.co",
    });
    const headers = apiCalls()[0]!.init!.headers as Record<string, string>;
    expect(headers.authorization).toBe("Bearer firebase-1");
    expect(headers["x-serverless-authorization"]).toBe(`Bearer ${id}`);
  });

  it("GivenTheIdentityTokenFails_WhenAsking_ThenUnavailableAndNoApiRequest", async () => {
    const { fetch, apiCalls } = fakeFetch([new Error("down")]);
    expect(await getMe("t", { baseUrl: base, audience: AUDIENCE, fetch })).toEqual({
      kind: "unavailable",
    });
    expect(apiCalls()).toHaveLength(0);
  });

  it("GivenNoAudience_WhenAsking_ThenNoMetadataCallAndNoHeader", async () => {
    const { fetch, calls, metadata } = fakeFetch([jwt(NOW)], () => json({ email: "a@b.co" }));
    await getMe("t", { baseUrl: base, fetch });
    expect(metadata()).toHaveLength(0);
    expect((calls[0]!.init!.headers as Record<string, string>)["x-serverless-authorization"]).toBe(
      undefined,
    );
  });

  it("GivenARefusal_WhenAsking_ThenOnlyTheApisOwnCodeJudgesTheUser", async () => {
    const id = jwt(Date.now() / 1000 + 3600);
    for (const status of [401, 403]) {
      const cloudRun = fakeFetch([id], () => new Response("<html>refused</html>", { status }));
      expect(
        await getMe("t", { baseUrl: base, audience: AUDIENCE, fetch: cloudRun.fetch }),
      ).toEqual({ kind: "unavailable" });
    }
    const invited = fakeFetch([id], () => json({ code: "not_invited" }, 403));
    expect(await getMe("t", { baseUrl: base, audience: AUDIENCE, fetch: invited.fetch })).toEqual({
      kind: "not-invited",
    });
  });
});

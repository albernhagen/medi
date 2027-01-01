import { beforeEach, describe, expect, it } from "vitest";
import { clearIdentityTokenCache } from "./identity-token";
import { SignedOutError } from "./medi-api-client";
import { createOAuthClient, type OAuthRequest } from "./oauth-client";

const REQUEST: OAuthRequest = {
  response_type: "code",
  client_id: "https://claude.ai/oauth/mcp-oauth-client-metadata",
  redirect_uri: "https://claude.ai/api/mcp/auth_callback",
  code_challenge: "challenge",
  code_challenge_method: "S256",
  resource: "https://medi.example.com/mcp",
  state: "secret-state",
};
const QUERY = new URLSearchParams(REQUEST).toString();

function setUp(answer: () => Response | Promise<Response>, audience?: string) {
  const calls: { url: string; init: RequestInit }[] = [];
  const logged: string[] = [];
  const client = createOAuthClient({
    baseUrl: "http://api:8080",
    audience,
    token: "session-token",
    log: (message) => logged.push(message),
    fetch: async (url, init = {}) => {
      calls.push({ url, init });
      return url.startsWith("http://metadata") ? new Response("identity-1") : answer();
    },
  });
  return { client, calls, logged };
}

beforeEach(() => clearIdentityTokenCache());

describe("createOAuthClient", () => {
  it("GivenARequest_WhenChecked_ThenTheApiGetsTheWholeQueryForTheSessionsUser", async () => {
    const answer = () => Response.json({ clientName: "Claude", redirectHost: "claude.ai" });
    const { client, calls } = setUp(answer, "https://api.example");
    // A repeated parameter reaches the API, which refuses it.
    expect(await client.check(`${QUERY}&state=2`)).toEqual({
      kind: "valid",
      clientName: "Claude",
      redirectHost: "claude.ai",
    });
    const { url, init } = calls[1]!;
    expect(url).toBe(`http://api:8080/oauth/request?${QUERY}&state=2`);
    const headers = new Headers(init.headers);
    expect(headers.get("authorization")).toBe("Bearer session-token");
    expect(headers.get("x-serverless-authorization")).toBe("Bearer identity-1");
  });

  it("GivenARequest_WhenApproved_ThenItsParametersGoInTheBody", async () => {
    const redirectTo = "https://claude.ai/api/mcp/auth_callback?code=c";
    const { client, calls } = setUp(() => Response.json({ redirectTo }));
    expect(await client.approve(REQUEST)).toEqual({ kind: "approved", redirectTo });
    const { url, init } = calls[0]!;
    expect(url).toBe("http://api:8080/oauth/approve");
    expect(init.method).toBe("POST");
    expect(JSON.parse(String(init.body))).toEqual(REQUEST);
  });

  it.each([
    [400, { code: "invalid_client" }, { kind: "invalid" }],
    [429, { code: "rate_limited" }, { kind: "rate-limited", retryAfterSeconds: 20 }],
    [503, { code: "temporarily_unavailable" }, { kind: "unavailable" }],
    // Cloud Run's own refusal says nothing about the session.
    [401, {}, { kind: "unavailable" }],
    [200, { something: "else" }, { kind: "unavailable" }],
  ])("GivenTheApiAnswers %i %o_ThenTheFailureIs %o", async (status, body, failure) => {
    const answer = () => Response.json(body, { status, headers: { "retry-after": "20" } });
    const { client, logged } = setUp(answer);
    expect(await client.check(QUERY)).toEqual(failure);
    expect(await client.approve(REQUEST)).toEqual(failure);
    expect(logged.join()).not.toContain("secret-state");
  });

  it("GivenTheApiCantBeReached_WhenAsked_ThenItIsUnavailable", async () => {
    const { client } = setUp(() => Promise.reject(new TypeError("fetch failed")));
    expect(await client.check(QUERY)).toEqual({ kind: "unavailable" });
  });

  it.each([
    [401, "unauthenticated", "expired"],
    [403, "not_invited", "not-invited"],
  ])("GivenTheApiRefusesTheSession (%i)_ThenItThrows", async (status, code, reason) => {
    const { client } = setUp(() => Response.json({ code }, { status }));
    const refused = await client.check(QUERY).catch((error: unknown) => error);
    expect(refused).toBeInstanceOf(SignedOutError);
    expect(refused).toMatchObject({ reason });
  });
});

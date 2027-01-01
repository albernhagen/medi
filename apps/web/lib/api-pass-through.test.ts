import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import * as server from "../app/.well-known/oauth-authorization-server/route";
import * as resource from "../app/.well-known/oauth-protected-resource/route";
import * as resourceOfMcp from "../app/.well-known/oauth-protected-resource/mcp/route";
import * as mcp from "../app/mcp/route";
import * as token from "../app/oauth/token/route";
import { API_PATHS } from "../app/sign-in/session";
import { MAX_BODY_BYTES, passThrough } from "./api-pass-through";
import { failedCallLimit } from "./api-pass-through-limit";
import { clearIdentityTokenCache } from "./identity-token";

const API = "http://api:8080";
const CHALLENGE =
  'Bearer resource_metadata="https://medi.example.com/.well-known/oauth-protected-resource"';
const unauthenticated = () =>
  Response.json(
    { error: "connect to Medi first", code: "unauthenticated" },
    { status: 401, headers: { "www-authenticate": CHALLENGE } },
  );

type Call = { url: string; init: RequestInit };

/** Passes a request on to a fake API. `answer` is what the API, or the network, does. */
function setUp(answer: (call: Call) => Response | Promise<Response>) {
  const calls: Call[] = [];
  const logged: string[] = [];
  const limit = failedCallLimit();
  const send = (init: RequestInit = {}, path = "/mcp", audience?: string) =>
    passThrough(new Request(`https://medi.example.com${path}?code=in-the-address`, init), path, {
      baseUrl: API,
      audience,
      limit,
      nowMs: () => 1_800_000_000_000,
      log: (message) => logged.push(message),
      fetch: async (url, callInit = {}) => {
        const call = { url, init: callInit };
        calls.push(call);
        return answer(call);
      },
    });
  return { calls, logged, send };
}

const post = (body: string, headers: Record<string, string> = {}): RequestInit => ({
  method: "POST",
  body,
  headers,
});

beforeEach(() => clearIdentityTokenCache());

describe("passThrough", () => {
  it("GivenACall_WhenPassedOn_ThenOnlyTheHeadersClaudeNeedsGoWithIt", async () => {
    const { calls, send } = setUp(() => Response.json({ ok: true }));
    await send(
      post('{"id":1}', {
        authorization: "Bearer mcp-token",
        "content-type": "application/json",
        accept: "application/json, text/event-stream",
        "mcp-protocol-version": "2025-06-18",
        "mcp-session-id": "s1",
        cookie: "medi_session=a; medi_refresh=b",
        origin: "https://evil.example",
        "x-forwarded-for": "203.0.113.7",
        "x-serverless-authorization": "Bearer made-up",
        "x-medi-account": "someone",
      }),
    );
    const [{ url, init }] = calls as [Call];
    expect(url).toBe(`${API}/mcp`);
    expect(init.method).toBe("POST");
    expect(Object.fromEntries(new Headers(init.headers))).toEqual({
      accept: "application/json, text/event-stream",
      authorization: "Bearer mcp-token",
      "content-type": "application/json",
      "mcp-protocol-version": "2025-06-18",
      "mcp-session-id": "s1",
    });
    expect(new TextDecoder().decode(init.body as Uint8Array)).toBe('{"id":1}');
  });

  it.each(["GET", "POST", "DELETE"])("GivenA%sToMcp_ThenTheMethodIsPassedOn", async (method) => {
    const { calls, send } = setUp(() => new Response(null, { status: 405 }));
    expect((await send({ method })).status).toBe(405);
    expect(calls[0]!.init.method).toBe(method);
  });

  it("GivenAHead_WhenPassedOn_ThenTheApiIsAskedWithGetSoItsRefusalCanBeRead", async () => {
    const { calls, send } = setUp(unauthenticated);
    expect((await send({ method: "HEAD" })).status).toBe(401);
    expect(calls[0]!.init.method).toBe("GET");
  });

  it("GivenThePrivateApi_WhenCalled_ThenTheWebServersIdentityGoesBesideClaudesToken", async () => {
    const { calls, send } = setUp(({ url }) =>
      url.startsWith("http://metadata") ? new Response("identity-1") : Response.json({}),
    );
    await send(post("{}", { authorization: "Bearer mcp-token" }), "/mcp", "https://api.example");
    const headers = new Headers(calls[1]!.init.headers);
    expect(headers.get("x-serverless-authorization")).toBe("Bearer identity-1");
    expect(headers.get("authorization")).toBe("Bearer mcp-token");
  });

  it("GivenNoToken_WhenTheApiAnswers401_ThenItsChallengeComesBackWithNoRedirect", async () => {
    const response = await setUp(unauthenticated).send(post("{}"));
    expect(response.status).toBe(401);
    expect(response.headers.get("www-authenticate")).toBe(CHALLENGE);
    expect(response.headers.has("location")).toBe(false);
    expect(await response.json()).toEqual({
      error: "connect to Medi first",
      code: "unauthenticated",
    });
  });

  it("GivenTheApisAnswer_WhenReturned_ThenOnlyTheHeadersClaudeNeedsComeBackUncached", async () => {
    const { send } = setUp(
      () =>
        new Response("busy", {
          status: 503,
          headers: {
            "content-type": "text/plain",
            "retry-after": "60",
            "mcp-session-id": "s2",
            "set-cookie": "a=b",
            "cache-control": "max-age=60",
            server: "api",
          },
        }),
    );
    const response = await send(post("{}"));
    expect(response.status).toBe(503);
    expect(await response.text()).toBe("busy");
    expect(Object.fromEntries(response.headers)).toEqual({
      "cache-control": "no-store, no-transform",
      "content-type": "text/plain",
      "mcp-session-id": "s2",
      "retry-after": "60",
    });
  });

  it("GivenAnAnswerInParts_WhenTheFirstArrives_ThenItGoesOnBeforeTheRest", async () => {
    let more!: ReadableStreamDefaultController<Uint8Array>;
    const { send } = setUp(
      () => new Response(new ReadableStream({ start: (c) => void (more = c) })),
    );
    const reader = (await send(post("{}"))).body!.getReader();
    more.enqueue(new TextEncoder().encode("first"));
    expect(new TextDecoder().decode((await reader.read()).value)).toBe("first");
    more.close();
    expect((await reader.read()).done).toBe(true);
  });

  it.each([
    ["the network fails", () => Promise.reject(new TypeError("fetch failed"))],
    ["the call takes too long", () => Promise.reject(new DOMException("slow", "TimeoutError"))],
    // Cloud Run's own refusals of the web server's identity token.
    ["Cloud Run answers 401", () => new Response("<html>401</html>", { status: 401 })],
    ["Cloud Run answers 403", () => new Response("<html>403</html>", { status: 403 })],
  ])("GivenTheApiCantBeReached_When %s_ThenTheAnswerIs502", async (_name, answer) => {
    const { send, logged } = setUp(answer);
    const response = await send(post("secret-body", { authorization: "Bearer secret-token" }));
    expect(response.status).toBe(502);
    expect(response.headers.has("www-authenticate")).toBe(false);
    expect(logged).toHaveLength(1);
    expect(logged.join()).not.toMatch(/secret|in-the-address/);
  });

  it("GivenNoIdentityToken_WhenCalled_ThenTheAnswerIs502AndTheApiIsNotAsked", async () => {
    const { calls, send } = setUp(() => new Response("no", { status: 500 }));
    expect((await send(post("{}"), "/mcp", "https://api.example")).status).toBe(502);
    expect(calls.every(({ url }) => url.startsWith("http://metadata"))).toBe(true);
  });

  it("GivenSomeoneNoLongerInvited_WhenTheApiSaysSo_ThenThe403ComesBack", async () => {
    const { send } = setUp(() => Response.json({ code: "not_invited" }, { status: 403 }));
    expect((await send(post("{}"))).status).toBe(403);
  });

  it("GivenABody_WhenOverOneMegabyte_ThenItIsRefusedWithoutTheApi", async () => {
    const { calls, send } = setUp(() => Response.json({}));
    expect((await send(post("a".repeat(MAX_BODY_BYTES)))).status).toBe(200);
    expect((await send(post("a".repeat(MAX_BODY_BYTES + 1)))).status).toBe(413);
    const said = post("a", { "content-length": String(MAX_BODY_BYTES + 1) });
    expect((await send(said)).status).toBe(413);
    expect(calls).toHaveLength(1);
  });

  it("GivenThirtyRefusedCallsFromOneAddress_WhenAnotherComes_ThenTheApiIsNotAsked", async () => {
    let status = 401;
    const { calls, send } = setUp(() =>
      status === 401 ? unauthenticated() : Response.json({}, { status }),
    );
    const from = (forwarded: string, path?: string) =>
      send(post("x", { "x-forwarded-for": forwarded }), path);
    // The caller writes a new address each time; Google adds the real one at the end.
    for (let i = 0; i < 15; i++) await from(`198.51.100.${i}, 203.0.113.7`);
    status = 400;
    for (let i = 0; i < 15; i++) await from("203.0.113.7", "/oauth/token");
    expect(calls).toHaveLength(30);
    const refused = await from("198.51.100.99, 203.0.113.7");
    expect(refused.status).toBe(429);
    expect(refused.headers.get("retry-after")).toBe("60");
    expect(calls).toHaveLength(30);
    expect((await from("203.0.113.8")).status).toBe(400);
    // The discovery addresses cost the API nothing, so they always answer.
    expect((await from("203.0.113.7", "/.well-known/oauth-protected-resource")).status).toBe(400);
  });

  it.each([200, 202, 403, 429, 503])(
    "GivenAnswersOf %i_WhenThereAreMany_ThenNoneIsCounted",
    async (status) => {
      const { send } = setUp(() => Response.json({ code: "not_invited" }, { status }));
      for (let i = 0; i < 40; i++) expect((await send(post("{}"))).status).toBe(status);
    },
  );
});

describe("the routes that pass Claude's calls on", () => {
  afterEach(() => {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("GivenEachPath_WhenItsRouteIsCalled_ThenTheApiGetsThatPathAndNoOtherMethodIsOpen", async () => {
    vi.stubEnv("MEDI_API_URL", API);
    const asked: string[] = [];
    vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
      asked.push(`${init.method} ${url}`);
      return Response.json({});
    });
    const METHODS = ["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"];
    const routes = [mcp, token, resource, resourceOfMcp, server];
    for (const route of routes as Record<string, unknown>[]) {
      for (const method of METHODS) {
        const handler = route[method] as typeof mcp.GET | undefined;
        await handler?.(new Request("https://medi.example.com/", { method }));
      }
    }
    expect(new Set(asked.map((call) => call.split(API)[1]))).toEqual(API_PATHS);
    expect(asked).toEqual([
      `GET ${API}/mcp`,
      `POST ${API}/mcp`,
      `DELETE ${API}/mcp`,
      `POST ${API}/oauth/token`,
      `GET ${API}/.well-known/oauth-protected-resource`,
      `GET ${API}/.well-known/oauth-protected-resource/mcp`,
      `GET ${API}/.well-known/oauth-authorization-server`,
    ]);
  });

  it("GivenTheApiIsDown_WhenClaudeCalls_ThenBothRoutesAnswer502", async () => {
    vi.stubEnv("MEDI_API_URL", API);
    vi.stubGlobal("fetch", () => Promise.reject(new TypeError("fetch failed")));
    vi.spyOn(console, "error").mockImplementation(() => {});
    const request = (path: string) =>
      new Request(`https://medi.example.com${path}`, { method: "POST", body: "{}" });
    expect((await mcp.POST(request("/mcp"))).status).toBe(502);
    expect((await token.POST(request("/oauth/token"))).status).toBe(502);
  });
});

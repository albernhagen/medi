import { createHash } from "node:crypto";
import { NextRequest } from "next/server";
import { afterEach, describe, expect, it, vi } from "vitest";
import { GET as callbackRoute } from "./callback/route";
import { GET as startRoute } from "./google/route";
import {
  finishGoogleSignIn,
  FLOW_COOKIES,
  hashedNonce,
  pkceChallenge,
  startGoogleSignIn,
  type GoogleCallbackDeps,
  type GoogleCallbackInput,
} from "./google-flow";
import { googleSettings, signInMode, type GoogleSettings, type MeAnswer } from "./session";

const NOW = 1_800_000_000;
const CLIENT_ID = "client-123.apps.googleusercontent.com";
const SECRET = "client-secret-value";
const CODE = "auth-code-value";
const REFRESH = "refresh-token-value";
const EMAIL = "friend@example.com";
const BACK = "/forecast?latitude=39.1&longitude=-107.6";

const SETTINGS: GoogleSettings = {
  publicOrigin: "https://medi.example",
  clientId: CLIENT_ID,
  clientSecret: SECRET,
  firebaseApiKey: "web-api-key",
};

const ENV = {
  MEDI_PUBLIC_URL: "https://medi.example",
  MEDI_GOOGLE_CLIENTID: CLIENT_ID,
  MEDI_GOOGLE_CLIENTSECRET: SECRET,
  MEDI_FIREBASE_APIKEY: "web-api-key",
};

const part = (v: object) => Buffer.from(JSON.stringify(v)).toString("base64url");

/** A token shaped like Google's ID token, without a real signature. */
function googleToken(claims: Record<string, unknown>): string {
  return `${part({ alg: "RS256" })}.${part({
    iss: "https://accounts.google.com",
    aud: CLIENT_ID,
    exp: NOW + 3600,
    email: EMAIL,
    ...claims,
  })}.sig`;
}

const firebaseToken = (inSeconds = 3600) =>
  `${part({ alg: "RS256" })}.${part({ exp: NOW + inSeconds, email: EMAIL })}.sig`;

/** What Firebase's signInWithIdp gives for that token. */
const firebaseTokens = (inSeconds = 3600) => ({
  idToken: firebaseToken(inSeconds),
  refreshToken: REFRESH,
});

const sha256Hex = (text: string) => createHash("sha256").update(text).digest("hex");

/** A counter "random" source, so each flow value differs and the test is repeatable. */
function counter() {
  let n = 0;
  return (bytes: Uint8Array) => bytes.fill(++n);
}

const RAW_NONCE = "raw-nonce-value";

function input(overrides: Partial<GoogleCallbackInput["query"]> = {}, cookies = {}) {
  return {
    query: { code: CODE, state: "state-value", error: null, ...overrides },
    cookies: { state: "state-value", nonce: RAW_NONCE, verifier: "verifier-value", ...cookies },
  };
}

function deps(me: MeAnswer, overrides: Partial<GoogleCallbackDeps> = {}) {
  const calls: string[] = [];
  const logs: string[] = [];
  const d: GoogleCallbackDeps = {
    clientId: CLIENT_ID,
    exchangeCode: async (code, verifier) => {
      calls.push(`exchange ${code} ${verifier}`);
      return googleToken({ nonce: sha256Hex(RAW_NONCE) });
    },
    signInWithIdp: async (_token, nonce) => {
      calls.push(`idp ${nonce}`);
      return firebaseTokens();
    },
    getMe: async () => me,
    nowSeconds: NOW,
    log: (m) => logs.push(m),
    ...overrides,
  };
  return { d, calls, logs };
}

const invited: MeAnswer = { kind: "signed-in", email: EMAIL };

describe("startGoogleSignIn", () => {
  it("GivenTheSettings_WhenStarting_ThenRedirectsToGoogleWithStateNonceAndPkce", async () => {
    const { location, cookies } = await startGoogleSignIn(SETTINGS, BACK, counter());
    const url = new URL(location);
    expect(url.origin + url.pathname).toBe("https://accounts.google.com/o/oauth2/v2/auth");
    const q = url.searchParams;
    expect(q.get("client_id")).toBe(CLIENT_ID);
    expect(q.get("redirect_uri")).toBe("https://medi.example/sign-in/callback");
    expect(q.get("response_type")).toBe("code");
    expect(q.get("scope")).toBe("openid email");
    expect(q.get("code_challenge_method")).toBe("S256");
    const value = (name: string) => cookies.find((c) => c.name === name)!.value;
    expect(q.get("state")).toBe(value(FLOW_COOKIES.state));
    expect(value(FLOW_COOKIES.state)).toMatch(/^[A-Za-z0-9_-]{43}$/);
    expect(q.get("nonce")).toBe(sha256Hex(value(FLOW_COOKIES.nonce)));
    const verifier = value(FLOW_COOKIES.verifier);
    expect(q.get("code_challenge")).toBe(createHash("sha256").update(verifier).digest("base64url"));
    expect(new Set([value(FLOW_COOKIES.state), value(FLOW_COOKIES.nonce), verifier]).size).toBe(3);
    expect(value(FLOW_COOKIES.next)).toBe(BACK);
    expect(location).not.toContain(SECRET);
  });

  it("GivenAnOutsideReturnPath_WhenStarting_ThenKeepsNoReturnPath", async () => {
    const { cookies } = await startGoogleSignIn(SETTINGS, "https://evil.example/", counter());
    expect(cookies.map((c) => c.name)).not.toContain(FLOW_COOKIES.next);
  });

  it("GivenKnownValues_WhenHashing_ThenMatchesRfc7636AndHexSha256", async () => {
    // RFC 7636 appendix B.
    expect(await pkceChallenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")).toBe(
      "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM",
    );
    expect(await hashedNonce("abc")).toBe(sha256Hex("abc"));
  });
});

describe("finishGoogleSignIn", () => {
  it("GivenAValidCodeAndAnInvitedAccount_WhenFinishing_ThenKeepsTheTokenAndGoesBack", async () => {
    const { d, calls } = deps(invited);
    const result = await finishGoogleSignIn(input({}, { next: BACK }), d);
    expect(result).toEqual({
      session: { token: firebaseToken(), maxAge: 3600, refreshToken: REFRESH },
      location: BACK,
    });
    expect(calls).toEqual([`exchange ${CODE} verifier-value`, `idp ${RAW_NONCE}`]);
  });

  it("GivenNoReturnPath_WhenFinishing_ThenOpensTheDashboard", async () => {
    const result = await finishGoogleSignIn(input(), deps(invited).d);
    expect(result.location).toBe("/areas");
  });

  it("GivenAnAccountNotOnTheList_WhenFinishing_ThenSaysNotInvitedAndKeepsNoSession", async () => {
    const result = await finishGoogleSignIn(input(), deps({ kind: "not-invited" }).d);
    expect(result).toEqual({ session: null, location: "/sign-in?status=not-invited" });
  });

  it("GivenABadFlow_WhenFinishing_ThenKeepsNoSessionAndSaysGoogleDidNotFinish", async () => {
    const wrongToken = (claims: Record<string, unknown>) => ({
      exchangeCode: async () => googleToken({ nonce: sha256Hex(RAW_NONCE), ...claims }),
    });
    const cases: [GoogleCallbackInput, Partial<GoogleCallbackDeps>][] = [
      [input({ error: "access_denied", code: null }), {}],
      [input({ code: null }), {}],
      [input({ code: "x".repeat(3000) }), {}],
      [input({ state: "other" }), {}],
      [input({ state: null }), {}],
      [input({}, { state: undefined }), {}],
      [input({}, { nonce: undefined }), {}],
      [input({}, { verifier: undefined }), {}],
      [input({}, { state: "s".repeat(200) }), {}],
      [input(), { exchangeCode: async () => null }],
      [input(), wrongToken({ nonce: sha256Hex("other") })],
      [input(), wrongToken({ nonce: RAW_NONCE })],
      [input(), wrongToken({ nonce: undefined })],
      [input(), wrongToken({ aud: "someone-else" })],
      [input(), wrongToken({ iss: "https://evil.example" })],
      [input(), wrongToken({ exp: NOW - 1 })],
      [input(), { exchangeCode: async () => "not-a-jwt" }],
    ];
    for (const [i, overrides] of cases) {
      const { d, calls } = deps(invited, overrides);
      const withNext = { ...i, cookies: { ...i.cookies, next: BACK } };
      expect(await finishGoogleSignIn(withNext, d)).toEqual({
        session: null,
        location: `/sign-in?status=google-failed&next=${encodeURIComponent(BACK)}`,
      });
      expect(calls.filter((c) => c.startsWith("idp"))).toEqual([]);
    }
  });

  it("GivenAStateMismatch_WhenFinishing_ThenNeverExchangesTheCode", async () => {
    const { d, calls } = deps(invited);
    await finishGoogleSignIn(input({ state: "other" }), d);
    expect(calls).toEqual([]);
  });

  it("GivenFirebaseOrTheApiFails_WhenFinishing_ThenSaysSignInDidNotWork", async () => {
    const cases = [
      deps(invited, { signInWithIdp: async () => null }).d,
      deps({ kind: "unavailable" }).d,
      deps(invited, { signInWithIdp: async () => firebaseTokens(-5) }).d,
    ];
    for (const d of cases) {
      expect(await finishGoogleSignIn(input(), d)).toEqual({
        session: null,
        location: "/sign-in?status=failed",
      });
    }
  });

  it("GivenAnyOutcome_WhenLogging_ThenNoCodeTokenSecretOrEmail", async () => {
    const all: string[] = [];
    const runs: [GoogleCallbackInput, MeAnswer][] = [
      [input(), invited],
      [input(), { kind: "not-invited" }],
      [input({ state: "other" }), invited],
      [input({ error: "access_denied" }), invited],
    ];
    for (const [i, me] of runs) {
      const { d, logs } = deps(me, {
        exchangeCode: async () => googleToken({ nonce: sha256Hex("wrong") }),
      });
      await finishGoogleSignIn(i, d);
      all.push(...logs);
    }
    expect(all.length).toBeGreaterThan(0);
    for (const line of all) {
      for (const secret of [
        CODE,
        SECRET,
        EMAIL,
        RAW_NONCE,
        REFRESH,
        "state-value",
        "verifier-value",
      ]) {
        expect(line).not.toContain(secret);
      }
    }
  });
});

describe("sign-in settings", () => {
  it("GivenTheEnvironment_WhenChoosingTheMode_ThenTheLocalEmulatorWinsAndGoogleNeedsEverySetting", () => {
    const local = { MEDI_APP_ENVIRONMENT: "local", FIREBASE_AUTH_EMULATOR_HOST: "localhost:9099" };
    expect(signInMode({ ...ENV, ...local }).kind).toBe("emulator");
    expect(signInMode(ENV)).toEqual({ kind: "google", settings: SETTINGS });
    expect(signInMode({ ...ENV, ...local, K_SERVICE: "medi-web" }).kind).toBe("google");
    expect(signInMode({}).kind).toBe("none");
    for (const name of Object.keys(ENV)) {
      expect(signInMode({ ...ENV, [name]: " " }).kind).toBe("none");
    }
  });

  it("GivenAPublicUrl_WhenReadingIt_ThenKeepsOnlyAnHttpsOrigin", () => {
    expect(
      googleSettings({ ...ENV, MEDI_PUBLIC_URL: "https://medi.example/x/" })?.publicOrigin,
    ).toBe("https://medi.example");
    expect(googleSettings({ ...ENV, MEDI_PUBLIC_URL: "http://localhost:3000" })?.publicOrigin).toBe(
      "http://localhost:3000",
    );
    expect(googleSettings({ ...ENV, MEDI_PUBLIC_URL: "http://medi.example" })).toBeUndefined();
    expect(googleSettings({ ...ENV, MEDI_PUBLIC_URL: "not a url" })).toBeUndefined();
  });
});

describe("Google sign-in routes", () => {
  afterEach(() => {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
  });

  const stubEnv = (env: Record<string, string>) => {
    for (const name of [
      ...Object.keys(ENV),
      "MEDI_APP_ENVIRONMENT",
      "FIREBASE_AUTH_EMULATOR_HOST",
      "K_SERVICE",
      "MEDI_API_URL",
      "MEDI_API_AUDIENCE",
    ]) {
      vi.stubEnv(name, env[name] ?? "");
    }
  };

  it("GivenTheLocalEmulatorOrNoSettings_WhenAGoogleRouteIsCalled_ThenItRefuses", async () => {
    const forms = [
      { ...ENV, MEDI_APP_ENVIRONMENT: "local", FIREBASE_AUTH_EMULATOR_HOST: "localhost:9099" },
      {},
    ];
    for (const env of forms) {
      stubEnv(env);
      const fetch = vi.fn();
      vi.stubGlobal("fetch", fetch);
      const start = await startRoute(new NextRequest("http://localhost:3000/sign-in/google"));
      const back = await callbackRoute(
        new NextRequest(`http://localhost:3000/sign-in/callback?code=${CODE}&state=s`),
      );
      expect([start.status, back.status]).toEqual([404, 404]);
      expect(start.headers.get("set-cookie")).toBeNull();
      expect(back.headers.get("set-cookie")).toBeNull();
      expect(fetch).not.toHaveBeenCalled();
    }
  });

  it("GivenAnyHostHeader_WhenStarting_ThenTheRedirectUriComesFromThePublicUrl", async () => {
    stubEnv(ENV);
    const response = await startRoute(
      new NextRequest("http://evil.example/sign-in/google?next=%2Fareas"),
    );
    expect(response.status).toBe(303);
    const location = new URL(response.headers.get("location")!);
    expect(location.searchParams.get("redirect_uri")).toBe("https://medi.example/sign-in/callback");
    const cookies = response.headers.getSetCookie();
    expect(cookies).toHaveLength(4);
    for (const cookie of cookies) {
      expect(cookie).toMatch(/Path=\/sign-in; .*Max-Age=600;.*Secure; HttpOnly; SameSite=lax/i);
    }
    expect(response.headers.get("cache-control")).toBe("no-store");
  });

  /** Runs the callback with a fake fetch for Google, Firebase and GET /me. */
  async function callback(
    me: { status: number; body: unknown },
    query = `code=${CODE}&state=st`,
    back = BACK,
  ) {
    stubEnv({ ...ENV, MEDI_API_URL: "http://api:8080" });
    const seen: string[] = [];
    vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
      seen.push(url);
      if (url === "https://oauth2.googleapis.com/token") {
        const form = new URLSearchParams(String(init?.body));
        expect(form.get("client_secret")).toBe(SECRET);
        expect(form.get("code_verifier")).toBe("ver");
        expect(form.get("redirect_uri")).toBe("https://medi.example/sign-in/callback");
        return Response.json({ id_token: googleToken({ nonce: sha256Hex("non"), exp: 4e9 }) });
      }
      if (url.startsWith("https://identitytoolkit.googleapis.com/")) {
        return Response.json({ idToken: firebaseToken(1e9), refreshToken: REFRESH });
      }
      return Response.json(me.body, { status: me.status });
    });
    const request = new NextRequest(`http://evil.example/sign-in/callback?${query}`, {
      headers: {
        cookie: `${FLOW_COOKIES.state}=st; ${FLOW_COOKIES.nonce}=non; ${FLOW_COOKIES.verifier}=ver; ${FLOW_COOKIES.next}=${encodeURIComponent(back)}`,
      },
    });
    const response = await callbackRoute(request);
    const cookies = response.headers.getSetCookie();
    const session = cookies.find((c) => c.startsWith("medi_session="))!;
    const refresh = cookies.find((c) => c.startsWith("medi_refresh="))!;
    const flow = cookies.filter((c) => c.startsWith("medi_oauth_"));
    return { response, session, refresh, flow, seen };
  }

  it("GivenAnInvitedAccount_WhenGoogleReturns_ThenSetsASecureSessionAndGoesBack", async () => {
    const { response, session, refresh, flow, seen } = await callback({
      status: 200,
      body: { uid: "u1", email: EMAIL },
    });
    expect(response.status).toBe(303);
    expect(response.headers.get("location")).toBe(`https://medi.example${BACK}`);
    expect(session).toMatch(/^medi_session=[^;]+\.sig; Path=\/; .*Secure; HttpOnly; SameSite=lax/i);
    expect(refresh).toMatch(
      /^medi_refresh=refresh-token-value; Path=\/; .*Max-Age=2595600; Secure; HttpOnly; SameSite=lax/i,
    );
    expect(flow).toHaveLength(4);
    for (const cookie of flow) expect(cookie).toMatch(/=; Path=\/sign-in; .*Max-Age=0/);
    expect(seen).toEqual([
      "https://oauth2.googleapis.com/token",
      "https://identitytoolkit.googleapis.com/v1/accounts:signInWithIdp?key=web-api-key",
      "http://api:8080/me",
    ]);
  });

  it("GivenAnAccountNotOnTheList_WhenGoogleReturns_ThenClearsTheSessionAndSaysNotInvited", async () => {
    const { response, session, refresh, flow } = await callback({
      status: 403,
      body: { code: "not_invited" },
    });
    expect(response.headers.get("location")).toBe(
      `https://medi.example/sign-in?status=not-invited&next=${encodeURIComponent(BACK)}`,
    );
    expect(session).toMatch(/^medi_session=; .*Max-Age=0/);
    expect(refresh).toMatch(/^medi_refresh=; .*Max-Age=0/);
    expect(flow).toHaveLength(4);
  });

  it("GivenTheUserCancelled_WhenGoogleReturns_ThenClearsEverythingAndOffersARetry", async () => {
    const { response, session, refresh, flow, seen } = await callback(
      { status: 200, body: { email: EMAIL } },
      "error=access_denied&state=st",
    );
    expect(response.headers.get("location")).toBe(
      `https://medi.example/sign-in?status=google-failed&next=${encodeURIComponent(BACK)}`,
    );
    expect(session).toMatch(/^medi_session=; .*Max-Age=0/);
    expect(refresh).toMatch(/^medi_refresh=; .*Max-Age=0/);
    expect(flow).toHaveLength(4);
    expect(seen).toEqual([]);
  });

  it("GivenALinkWithASection_WhenSigningInWithGoogle_ThenTheSectionSurvivesEachStep", async () => {
    const back = `${BACK}#avalanche`;
    stubEnv(ENV);
    const start = await startRoute(
      new NextRequest(`https://medi.example/sign-in/google?next=${encodeURIComponent(back)}`),
    );
    expect(start.headers.getSetCookie()).toContainEqual(
      expect.stringContaining(`${FLOW_COOKIES.next}=${encodeURIComponent(back)};`),
    );

    const invited = { status: 200, body: { uid: "u1", email: EMAIL } };
    const done = await callback(invited, undefined, back);
    expect(done.response.headers.get("location")).toBe(`https://medi.example${back}`);

    const cancelled = await callback(invited, "error=access_denied&state=st", back);
    expect(cancelled.response.headers.get("location")).toBe(
      `https://medi.example/sign-in?status=google-failed&next=${encodeURIComponent(back)}`,
    );
  });
});

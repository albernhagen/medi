import { describe, expect, it } from "vitest";
import {
  exchangeGoogleCode,
  getMe,
  signInOnEmulator,
  signInWithGoogleIdToken,
} from "./auth-client";

type Call = { url: string; init: RequestInit | undefined };

function fakeFetch(response: () => Response | Promise<Response>) {
  const calls: Call[] = [];
  const fetch = async (url: string, init?: RequestInit) => {
    calls.push({ url, init });
    return response();
  };
  return { calls, fetch };
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

describe("signInOnEmulator", () => {
  it("GivenAnEmail_WhenSigningIn_ThenPostsAnUnsignedGoogleCredentialAndReturnsTheToken", async () => {
    const { calls, fetch } = fakeFetch(() => json({ idToken: "a.b." }));
    const token = await signInOnEmulator("friend@example.com", {
      emulatorHost: "firebase-emulators:9099",
      fetch,
    });
    expect(token).toBe("a.b.");
    expect(calls[0]!.url).toBe(
      "http://firebase-emulators:9099/identitytoolkit.googleapis.com/v1/accounts:signInWithIdp?key=demo-medi-key",
    );
    const body = JSON.parse(String(calls[0]!.init!.body)) as {
      postBody: string;
      returnSecureToken: boolean;
    };
    expect(body.returnSecureToken).toBe(true);
    const post = new URLSearchParams(body.postBody);
    expect(post.get("providerId")).toBe("google.com");
    const credential = JSON.parse(post.get("id_token")!) as Record<string, unknown>;
    expect(credential).toMatchObject({ email: "friend@example.com", email_verified: true });
    expect(credential.sub).toMatch(/^[0-9a-f]{28}$/);
  });

  it("GivenAFailure_WhenSigningIn_ThenReturnsNullAndLogs", async () => {
    const logs: string[] = [];
    const log = (m: string) => logs.push(m);
    const cases = [
      () => json({ error: { message: "nope" } }, 400),
      () => json({}),
      () => json({ idToken: "x".repeat(5000) }),
      () => new Response("not json"),
      () => Promise.reject(new Error("down")),
    ];
    for (const response of cases) {
      const { fetch } = fakeFetch(response);
      expect(
        await signInOnEmulator("a@b.co", { emulatorHost: "localhost:9099", fetch, log }),
      ).toBeNull();
    }
    const { fetch, calls } = fakeFetch(() => json({ idToken: "t" }));
    expect(await signInOnEmulator("a@b.co", { emulatorHost: "bad host:x", fetch, log })).toBeNull();
    expect(calls).toHaveLength(0);
    expect(logs).toHaveLength(6);
  });
});

describe("exchangeGoogleCode", () => {
  const options = {
    clientId: "cid",
    clientSecret: "the-secret",
    redirectUri: "https://medi.example/sign-in/callback",
    codeVerifier: "the-verifier",
  };

  it("GivenACode_WhenExchanging_ThenPostsTheFormAndReturnsGooglesIdToken", async () => {
    const { calls, fetch } = fakeFetch(() => json({ id_token: "g.t.s", access_token: "a" }));
    expect(await exchangeGoogleCode("the-code", { ...options, fetch })).toBe("g.t.s");
    expect(calls[0]!.url).toBe("https://oauth2.googleapis.com/token");
    expect(calls[0]!.init!.method).toBe("POST");
    expect(Object.fromEntries(new URLSearchParams(String(calls[0]!.init!.body)))).toEqual({
      grant_type: "authorization_code",
      code: "the-code",
      client_id: "cid",
      client_secret: "the-secret",
      redirect_uri: "https://medi.example/sign-in/callback",
      code_verifier: "the-verifier",
    });
  });

  it("GivenAFailure_WhenExchanging_ThenReturnsNullAndLogsNoSecret", async () => {
    const logs: string[] = [];
    const cases = [
      () => json({ error: "invalid_grant", error_description: "the-code is bad" }, 400),
      () => json({ access_token: "a" }),
      () => new Response("not json"),
      () => Promise.reject(new Error("the-secret down")),
    ];
    for (const response of cases) {
      const { fetch } = fakeFetch(response);
      const log = (m: string) => logs.push(m);
      expect(await exchangeGoogleCode("the-code", { ...options, fetch, log })).toBeNull();
    }
    expect(logs).toHaveLength(4);
    for (const line of logs) {
      expect(line).not.toMatch(/the-code|the-secret|the-verifier/);
    }
  });
});

describe("signInWithGoogleIdToken", () => {
  it("GivenGooglesIdToken_WhenSigningIn_ThenPostsItToFirebaseWithTheNonceAndReturnsTheToken", async () => {
    const { calls, fetch } = fakeFetch(() => json({ idToken: "f.t.s" }));
    const token = await signInWithGoogleIdToken("g.t.s", {
      firebaseApiKey: "web-key",
      rawNonce: "raw",
      requestUri: "https://medi.example/sign-in/callback",
      fetch,
    });
    expect(token).toBe("f.t.s");
    expect(calls[0]!.url).toBe(
      "https://identitytoolkit.googleapis.com/v1/accounts:signInWithIdp?key=web-key",
    );
    const body = JSON.parse(String(calls[0]!.init!.body)) as Record<string, unknown>;
    expect(body.requestUri).toBe("https://medi.example/sign-in/callback");
    expect(body.returnSecureToken).toBe(true);
    expect(Object.fromEntries(new URLSearchParams(String(body.postBody)))).toEqual({
      id_token: "g.t.s",
      providerId: "google.com",
      nonce: "raw",
    });
  });

  it("GivenAFailure_WhenSigningIn_ThenReturnsNullAndLogsNoTokenOrKey", async () => {
    const logs: string[] = [];
    for (const response of [() => json({ error: { message: "g.t.s" } }, 400), () => json({})]) {
      const { fetch } = fakeFetch(response);
      const token = await signInWithGoogleIdToken("g.t.s", {
        firebaseApiKey: "web-key",
        rawNonce: "raw",
        requestUri: "https://medi.example/sign-in/callback",
        fetch,
        log: (m) => logs.push(m),
      });
      expect(token).toBeNull();
    }
    expect(logs).toEqual([
      "firebase sign-in answered 400",
      "firebase sign-in returned no ID token",
    ]);
  });
});

describe("getMe", () => {
  const base = "http://api:8080";

  it("GivenAToken_WhenAsking_ThenSendsItAsABearerToGetMe", async () => {
    const { calls, fetch } = fakeFetch(() => json({ uid: "u", email: "friend@example.com" }));
    expect(await getMe("tok", { baseUrl: base, fetch })).toEqual({
      kind: "signed-in",
      email: "friend@example.com",
    });
    expect(calls[0]!.url).toBe("http://api:8080/me");
    expect((calls[0]!.init!.headers as Record<string, string>).authorization).toBe("Bearer tok");
  });

  it("GivenEachAnswer_WhenAsking_ThenMapsItToASessionState", async () => {
    const cases: [() => Response | Promise<Response>, string][] = [
      [() => json({ code: "unauthenticated" }, 401), "signed-out"],
      [() => json({ code: "not_invited" }, 403), "not-invited"],
      [() => json({ code: "keys_unavailable" }, 503), "unavailable"],
      [() => json({ email: 3 }), "unavailable"],
      [() => new Response("x"), "unavailable"],
      [() => Promise.reject(new Error("down")), "unavailable"],
    ];
    for (const [response, kind] of cases) {
      expect((await getMe("tok", { baseUrl: base, fetch: fakeFetch(response).fetch })).kind).toBe(
        kind,
      );
    }
  });

  it("GivenNoApiUrl_WhenAsking_ThenUnavailableWithoutACall", async () => {
    const { calls, fetch } = fakeFetch(() => json({}));
    expect(await getMe("tok", { baseUrl: undefined, fetch })).toEqual({ kind: "unavailable" });
    expect(await getMe("tok", { baseUrl: "not a url", fetch })).toEqual({ kind: "unavailable" });
    expect(calls).toHaveLength(0);
  });
});

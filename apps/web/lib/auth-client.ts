// Adapters for sign-in, called from the Next.js server only (ADR-0059):
// - the Firebase Auth emulator's sign-in REST call, which turns a test Google account into an ID
//   token (the emulator accepts an unsigned Google credential, so no Google account is needed);
// - real Google sign-in (MEDI-202): Google's token endpoint, which trades the code for Google's ID
//   token, and Firebase Auth's signInWithIdp, which trades that for a Firebase ID token;
// - Firebase's token endpoint, which trades a refresh token for a new ID token (ADR-0223);
// - the Go API's GET /me, which checks that token and the invite list.
// fetch is passed in so unit tests run without a network.
import type { MeAnswer } from "../app/sign-in/session";
import { getIdentityToken } from "./identity-token";
import {
  MAX_REFRESH_TOKEN_LENGTH,
  type FirebaseTokens,
  type RenewalAnswer,
} from "./session-renewal";

type Fetch = (input: string, init?: RequestInit) => Promise<Response>;

/** Cap on one call to the emulator or to GET /me. */
export const AUTH_TIMEOUT_MS = 10_000;

/** Cap on one session renewal, which holds up the page it runs in front of. */
export const RENEWAL_TIMEOUT_MS = 3_000;

/** The emulator ignores the API key, but the REST path needs one. */
const EMULATOR_API_KEY = "demo-medi-key";

/** Longest ID token accepted back; the API refuses longer ones too. */
const MAX_TOKEN_LENGTH = 4096;

/** A stable user ID per email for the fake Google account, so one email is one emulator user. */
async function fakeGoogleSubject(email: string): Promise<string> {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(email));
  return Buffer.from(digest).toString("hex").slice(0, 28);
}

/**
 * Signs a test Google account in on the Auth emulator at `emulatorHost` (host:port, the
 * FIREBASE_AUTH_EMULATOR_HOST setting) and returns its tokens, or null on any failure.
 */
export async function signInOnEmulator(
  email: string,
  options: { emulatorHost: string; fetch: Fetch; log?: (message: string) => void },
): Promise<FirebaseTokens | null> {
  const { fetch, log = () => {} } = options;
  let url: URL;
  try {
    url = new URL(
      `/identitytoolkit.googleapis.com/v1/accounts:signInWithIdp?key=${EMULATOR_API_KEY}`,
      `http://${options.emulatorHost}`,
    );
  } catch {
    log("FIREBASE_AUTH_EMULATOR_HOST is not a host:port");
    return null;
  }
  const credential = JSON.stringify({
    sub: await fakeGoogleSubject(email),
    email,
    email_verified: true,
  });
  const postBody = new URLSearchParams({ id_token: credential, providerId: "google.com" });
  return signInWithIdp(url.toString(), postBody, "http://localhost", fetch, log, "emulator");
}

/**
 * Trades a Google ID token for Firebase's tokens with Firebase Auth's `accounts:signInWithIdp`
 * (MEDI-202), the call signInOnEmulator makes to the emulator. `rawNonce` is the nonce whose
 * SHA-256 Google put in the token; `requestUri` is the site's callback address. Returns null on any
 * failure. Logs never hold a token, the nonce, the API key or a response body.
 */
export async function signInWithGoogleIdToken(
  googleIdToken: string,
  options: {
    firebaseApiKey: string;
    rawNonce: string;
    requestUri: string;
    fetch: Fetch;
    log?: (message: string) => void;
  },
): Promise<FirebaseTokens | null> {
  const { fetch, log = () => {} } = options;
  const url = new URL("https://identitytoolkit.googleapis.com/v1/accounts:signInWithIdp");
  url.searchParams.set("key", options.firebaseApiKey);
  const postBody = new URLSearchParams({
    id_token: googleIdToken,
    providerId: "google.com",
    nonce: options.rawNonce,
  });
  return signInWithIdp(url.toString(), postBody, options.requestUri, fetch, log, "firebase");
}

async function signInWithIdp(
  url: string,
  postBody: URLSearchParams,
  requestUri: string,
  fetch: Fetch,
  log: (message: string) => void,
  name: "emulator" | "firebase",
): Promise<FirebaseTokens | null> {
  let response: Response;
  try {
    response = await fetch(url, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        postBody: postBody.toString(),
        requestUri,
        returnSecureToken: true,
      }),
      cache: "no-store",
      signal: AbortSignal.timeout(AUTH_TIMEOUT_MS),
    });
  } catch (error) {
    log(`${name} sign-in failed: ${error instanceof Error ? error.name : "unknown"}`);
    return null;
  }
  if (!response.ok) {
    log(`${name} sign-in answered ${response.status}`);
    return null;
  }
  const body = await jsonObject(response);
  const idToken = textField(body, "idToken");
  if (idToken) {
    // Without a refresh token the person is still signed in, for the ID token's hour.
    const refreshToken = textField(body, "refreshToken", MAX_REFRESH_TOKEN_LENGTH);
    if (!refreshToken) log(`${name} sign-in returned no refresh token`);
    return { idToken, refreshToken };
  }
  log(`${name} sign-in returned no ID token`);
  return null;
}

/** The response's JSON object, or an empty one when it isn't JSON. */
async function jsonObject(response: Response): Promise<Record<string, unknown>> {
  try {
    return ((await response.json()) as Record<string, unknown> | null) ?? {};
  } catch {
    return {};
  }
}

/** A string field of a JSON body, not empty and at most `max` long, or null. */
function textField(
  body: Record<string, unknown>,
  field: string,
  max = MAX_TOKEN_LENGTH,
): string | null {
  const value = body[field];
  return typeof value === "string" && value.length > 0 && value.length <= max ? value : null;
}

/**
 * The token endpoint's codes that mean this refresh token will never work again. Any other failure,
 * such as a bad API key (also a 400), says nothing about the person's session.
 */
const REFUSED_CODES: ReadonlySet<string> = new Set([
  "TOKEN_EXPIRED",
  "INVALID_REFRESH_TOKEN",
  "USER_DISABLED",
  "USER_NOT_FOUND",
  "PROJECT_NUMBER_MISMATCH",
]);

/**
 * Trades a refresh token for a new Firebase ID token (ADR-0223), at the Auth emulator or at Google.
 * The refresh token keeps working after a trade, so requests that renew at the same moment all
 * succeed. Logs never hold a token, the API key or a response body.
 */
export async function renewFirebaseTokens(
  refreshToken: string,
  options: {
    server: { emulatorHost: string } | { firebaseApiKey: string };
    fetch: Fetch;
    log?: (message: string) => void;
  },
): Promise<RenewalAnswer> {
  const { server, fetch, log = () => {} } = options;
  let response: Response;
  try {
    const url =
      "emulatorHost" in server
        ? new URL("/securetoken.googleapis.com/v1/token", `http://${server.emulatorHost}`)
        : new URL("https://securetoken.googleapis.com/v1/token");
    const key = "emulatorHost" in server ? EMULATOR_API_KEY : server.firebaseApiKey;
    url.searchParams.set("key", key);
    response = await fetch(url.toString(), {
      method: "POST",
      headers: { "content-type": "application/x-www-form-urlencoded" },
      body: new URLSearchParams({
        grant_type: "refresh_token",
        refresh_token: refreshToken,
      }).toString(),
      cache: "no-store",
      signal: AbortSignal.timeout(RENEWAL_TIMEOUT_MS),
    });
  } catch (error) {
    log(`session renewal failed: ${error instanceof Error ? error.name : "unknown"}`);
    return { kind: "unavailable" };
  }
  const body = await jsonObject(response);
  if (!response.ok) {
    const message = (body.error as { message?: unknown } | null | undefined)?.message;
    // Firebase may add detail after the code: "TOKEN_EXPIRED : ...".
    const code = typeof message === "string" ? message.split(" ")[0]! : "";
    const refused = response.status === 400 && REFUSED_CODES.has(code);
    log(`session renewal answered ${response.status}${refused ? ` ${code}` : ""}`);
    return { kind: refused ? "refused" : "unavailable" };
  }
  const idToken = textField(body, "id_token");
  if (!idToken) {
    log("session renewal returned no ID token");
    return { kind: "unavailable" };
  }
  const next = textField(body, "refresh_token", MAX_REFRESH_TOKEN_LENGTH);
  return { kind: "renewed", tokens: { idToken, refreshToken: next ?? refreshToken } };
}

/** Google's OAuth token endpoint, where the server trades the code for tokens. */
export const GOOGLE_TOKEN_URL = "https://oauth2.googleapis.com/token";

/**
 * Trades the code from Google's redirect for Google's ID token (MEDI-202), sending the client
 * secret and the PKCE verifier. Returns null on any failure. Logs never hold the code, the secret,
 * a token or a response body: only the HTTP status or error name.
 */
export async function exchangeGoogleCode(
  code: string,
  options: {
    clientId: string;
    clientSecret: string;
    redirectUri: string;
    codeVerifier: string;
    fetch: Fetch;
    log?: (message: string) => void;
  },
): Promise<string | null> {
  const { fetch, log = () => {} } = options;
  let response: Response;
  try {
    response = await fetch(GOOGLE_TOKEN_URL, {
      method: "POST",
      headers: {
        "content-type": "application/x-www-form-urlencoded",
        accept: "application/json",
      },
      body: new URLSearchParams({
        grant_type: "authorization_code",
        code,
        client_id: options.clientId,
        client_secret: options.clientSecret,
        redirect_uri: options.redirectUri,
        code_verifier: options.codeVerifier,
      }).toString(),
      cache: "no-store",
      signal: AbortSignal.timeout(AUTH_TIMEOUT_MS),
    });
  } catch (error) {
    log(`google code exchange failed: ${error instanceof Error ? error.name : "unknown"}`);
    return null;
  }
  if (!response.ok) {
    log(`google code exchange answered ${response.status}`);
    return null;
  }
  const token = textField(await jsonObject(response), "id_token");
  if (token) return token;
  log("google code exchange returned no ID token");
  return null;
}

/**
 * Asks the API's GET /me who the token is for. `baseUrl` is MEDI_API_URL; `audience` is
 * MEDI_API_AUDIENCE, which when set adds the web service's identity token to the call.
 */
export async function getMe(
  token: string,
  options: {
    baseUrl: string | undefined;
    audience?: string | undefined;
    fetch: Fetch;
    log?: (message: string) => void;
  },
): Promise<MeAnswer> {
  const { fetch, log = () => {} } = options;
  const baseUrl = options.baseUrl?.trim();
  if (!baseUrl) {
    log("MEDI_API_URL is not set; cannot call the API");
    return { kind: "unavailable" };
  }
  let url: URL;
  try {
    url = new URL("/me", baseUrl);
  } catch {
    log("MEDI_API_URL is not a valid URL");
    return { kind: "unavailable" };
  }
  const headers: Record<string, string> = {
    accept: "application/json",
    authorization: `Bearer ${token}`,
  };
  const audience = options.audience?.trim();
  if (audience) {
    const identity = await getIdentityToken(audience, { fetch, log });
    if (!identity) {
      log("me not sent: no identity token");
      return { kind: "unavailable" };
    }
    headers["x-serverless-authorization"] = `Bearer ${identity}`;
  }
  let response: Response;
  try {
    response = await fetch(url.toString(), {
      headers,
      cache: "no-store",
      signal: AbortSignal.timeout(AUTH_TIMEOUT_MS),
    });
  } catch (error) {
    log(`me request failed: ${error instanceof Error ? error.name : "unknown"}`);
    return { kind: "unavailable" };
  }
  if (response.status === 401 || response.status === 403) {
    // Only the API's own codes are a verdict on the user; a 401 or 403 from Cloud Run itself (a bad
    // identity token, or an account that may not invoke the API) is the API being unavailable.
    const code = await errorCode(response);
    if (response.status === 401 && code === "unauthenticated") return { kind: "signed-out" };
    if (response.status === 403 && code === "not_invited") return { kind: "not-invited" };
    log(`me answered ${response.status} without the API's own code`);
    return { kind: "unavailable" };
  }
  if (!response.ok) {
    log(`me answered ${response.status}`);
    return { kind: "unavailable" };
  }
  try {
    const body = (await response.json()) as {
      email?: unknown;
      owner?: unknown;
      units?: unknown;
    };
    if (typeof body.email === "string" && body.email.length > 0) {
      const email = body.email.slice(0, 254);
      return {
        kind: "signed-in",
        email,
        ...(body.owner === true ? { owner: true } : {}),
        ...(body.units === "imperial" || body.units === "metric" ? { units: body.units } : {}),
      };
    }
  } catch {
    // Not JSON: fall through.
  }
  log("me returned a body without an email");
  return { kind: "unavailable" };
}

/** The `code` of an API error body, or undefined when there is none. */
async function errorCode(response: Response): Promise<string | undefined> {
  try {
    const body = (await response.json()) as { code?: unknown } | null;
    return typeof body?.code === "string" ? body.code : undefined;
  } catch {
    return undefined;
  }
}

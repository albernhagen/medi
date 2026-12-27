// Adapters for sign-in, called from the Next.js server only (ADR-0059):
// - the Firebase Auth emulator's sign-in REST call, which turns a test Google account into an ID
//   token (the emulator accepts an unsigned Google credential, so no Google account is needed);
// - the Go API's GET /me, which checks that token and the invite list.
// fetch is passed in so unit tests run without a network.
import type { MeAnswer } from "../app/sign-in/session";
import { getIdentityToken } from "./identity-token";

type Fetch = (input: string, init?: RequestInit) => Promise<Response>;

/** Cap on one call to the emulator or to GET /me. */
export const AUTH_TIMEOUT_MS = 10_000;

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
 * FIREBASE_AUTH_EMULATOR_HOST setting) and returns its ID token, or null on any failure.
 */
export async function signInOnEmulator(
  email: string,
  options: { emulatorHost: string; fetch: Fetch; log?: (message: string) => void },
): Promise<string | null> {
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
  let response: Response;
  try {
    response = await fetch(url.toString(), {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        postBody: postBody.toString(),
        requestUri: "http://localhost",
        returnSecureToken: true,
      }),
      cache: "no-store",
      signal: AbortSignal.timeout(AUTH_TIMEOUT_MS),
    });
  } catch (error) {
    log(`emulator sign-in failed: ${error instanceof Error ? error.name : "unknown"}`);
    return null;
  }
  if (!response.ok) {
    log(`emulator sign-in answered ${response.status}`);
    return null;
  }
  try {
    const body = (await response.json()) as { idToken?: unknown };
    const token = body.idToken;
    if (typeof token === "string" && token.length > 0 && token.length <= MAX_TOKEN_LENGTH) {
      return token;
    }
  } catch {
    // Not JSON: fall through.
  }
  log("emulator sign-in returned no ID token");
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
    const body = (await response.json()) as { email?: unknown };
    if (typeof body.email === "string" && body.email.length > 0) {
      return { kind: "signed-in", email: body.email.slice(0, 254) };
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

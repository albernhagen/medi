// Real Google sign-in, apart from Next.js (MEDI-202, ADR-0095): a server-side OAuth code flow with
// state, nonce and PKCE. The route handlers in google/route.ts and callback/route.ts pass in the
// adapters and apply the result to cookies and the redirect. No Firebase browser SDK.
import type { FirebaseTokens } from "../../lib/session-renewal";
import { keepIfInvited, type SignInDeps, type SignInResult } from "./flow";
import { returnPath, signInPath, type GoogleSettings } from "./session";

export const GOOGLE_AUTH_URL = "https://accounts.google.com/o/oauth2/v2/auth";

/** Where Google sends the browser back, on this site. */
export const CALLBACK_PATH = "/sign-in/callback";

/** The short-lived cookies that carry the flow from the start route to the callback. */
export const FLOW_COOKIES = {
  state: "medi_oauth_state",
  nonce: "medi_oauth_nonce",
  verifier: "medi_oauth_verifier",
  next: "medi_oauth_next",
} as const;

/** How long a visitor has to finish signing in at Google. */
export const FLOW_COOKIE_SECONDS = 10 * 60;

/** Longest flow value read back from a cookie or the query; ours are 43 characters. */
const MAX_FLOW_VALUE_LENGTH = 128;

/** Longest code read from Google's redirect. */
const MAX_CODE_LENGTH = 2048;

/** Flow cookies: HttpOnly, SameSite=Lax (sent on Google's top-level redirect back), Secure, only under /sign-in. */
export function flowCookieOptions(maxAge: number) {
  return { httpOnly: true, sameSite: "lax" as const, secure: true, path: "/sign-in", maxAge };
}

export type CookieToSet = { name: string; value: string };

/** The callback address registered with Google, built from MEDI_PUBLIC_URL. */
export function redirectUri(settings: GoogleSettings): string {
  return `${settings.publicOrigin}${CALLBACK_PATH}`;
}

/** 32 random bytes as base64url: 43 characters, enough for state, nonce and a PKCE verifier. */
export function randomToken(random: (bytes: Uint8Array) => Uint8Array): string {
  return Buffer.from(random(new Uint8Array(32))).toString("base64url");
}

async function sha256(text: string): Promise<Buffer> {
  return Buffer.from(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text)));
}

/** The PKCE S256 challenge for a verifier (RFC 7636). */
export async function pkceChallenge(verifier: string): Promise<string> {
  return (await sha256(verifier)).toString("base64url");
}

/**
 * The nonce sent to Google: the SHA-256 of the raw nonce, in hex. The raw nonce stays in an HttpOnly
 * cookie and goes to Firebase, which can check it against the token the same way.
 */
export async function hashedNonce(rawNonce: string): Promise<string> {
  return (await sha256(rawNonce)).toString("hex");
}

/**
 * Starts sign-in: new state, nonce and PKCE verifier in flow cookies, plus the page to go back to,
 * and the Google address to send the browser to with scope `openid email`.
 */
export async function startGoogleSignIn(
  settings: GoogleSettings,
  nextInput: unknown,
  random: (bytes: Uint8Array) => Uint8Array,
): Promise<{ location: string; cookies: CookieToSet[] }> {
  const state = randomToken(random);
  const nonce = randomToken(random);
  const verifier = randomToken(random);
  const next = returnPath(nextInput);
  const url = new URL(GOOGLE_AUTH_URL);
  url.search = new URLSearchParams({
    client_id: settings.clientId,
    redirect_uri: redirectUri(settings),
    response_type: "code",
    scope: "openid email",
    state,
    nonce: await hashedNonce(nonce),
    code_challenge: await pkceChallenge(verifier),
    code_challenge_method: "S256",
    prompt: "select_account",
  }).toString();
  const cookies: CookieToSet[] = [
    { name: FLOW_COOKIES.state, value: state },
    { name: FLOW_COOKIES.nonce, value: nonce },
    { name: FLOW_COOKIES.verifier, value: verifier },
  ];
  if (next) cookies.push({ name: FLOW_COOKIES.next, value: next });
  return { location: url.toString(), cookies };
}

export type GoogleCallbackDeps = Pick<SignInDeps, "getMe" | "nowSeconds"> & {
  clientId: string;
  /** Google's token endpoint: the code and verifier for Google's ID token, or null. */
  exchangeCode: (code: string, verifier: string) => Promise<string | null>;
  /** Firebase's signInWithIdp: Google's ID token and the raw nonce for Firebase's tokens, or null. */
  signInWithIdp: (googleIdToken: string, rawNonce: string) => Promise<FirebaseTokens | null>;
  log: (message: string) => void;
};

/** What Google sent back in the query, and the flow cookies, each as read (untrusted). */
export type GoogleCallbackInput = {
  query: { code: string | null; state: string | null; error: string | null };
  cookies: {
    state?: string | undefined;
    nonce?: string | undefined;
    verifier?: string | undefined;
    next?: string | undefined;
  };
};

const GOOGLE_ISSUERS = ["accounts.google.com", "https://accounts.google.com"];

/** The claims of a JWT's payload, unverified, or null when it can't be read. */
function claims(token: string): Record<string, unknown> | null {
  const payload = token.split(".")[1];
  if (!payload) return null;
  try {
    const value: unknown = JSON.parse(Buffer.from(payload, "base64url").toString("utf8"));
    return value && typeof value === "object" ? (value as Record<string, unknown>) : null;
  } catch {
    return null;
  }
}

/** Compares two strings in time that doesn't depend on where they differ. */
function sameText(a: string, b: string): boolean {
  if (a.length !== b.length) return false;
  let diff = 0;
  for (let i = 0; i < a.length; i++) diff |= a.charCodeAt(i) ^ b.charCodeAt(i);
  return diff === 0;
}

function flowValue(value: string | null | undefined): string | null {
  return value && value.length <= MAX_FLOW_VALUE_LENGTH ? value : null;
}

/**
 * Checks that Google's ID token was made for this client and this flow: issuer, audience, not
 * expired, and its nonce is the hash of the flow's raw nonce. Google's signature isn't checked
 * here: the token came straight from Google's token endpoint over TLS (OpenID Connect Core 3.1.3.7),
 * and Firebase checks it again.
 */
async function googleTokenFits(
  token: string,
  rawNonce: string,
  clientId: string,
  nowSeconds: number,
): Promise<boolean> {
  const c = claims(token);
  if (!c) return false;
  if (typeof c.iss !== "string" || !GOOGLE_ISSUERS.includes(c.iss)) return false;
  const audience = Array.isArray(c.aud) ? c.aud : [c.aud];
  if (!audience.includes(clientId)) return false;
  if (typeof c.exp !== "number" || c.exp <= nowSeconds) return false;
  if (typeof c.nonce !== "string") return false;
  return sameText(c.nonce, await hashedNonce(rawNonce));
}

/**
 * Finishes sign-in at the callback. A cancel, a missing or wrong state, a failed code exchange or a
 * token whose nonce doesn't match keeps no session and says Google sign-in didn't finish. After
 * that, Firebase and GET /me decide as for the emulator: invited users go back to the page they
 * asked for, others see not-invited. The caller always clears the flow cookies.
 */
export async function finishGoogleSignIn(
  input: GoogleCallbackInput,
  deps: GoogleCallbackDeps,
): Promise<SignInResult> {
  const next = returnPath(input.cookies.next ?? null);
  const fail = (why: string): SignInResult => {
    deps.log(`google sign-in stopped: ${why}`);
    return { session: null, location: signInPath(next, "google-failed") };
  };

  if (input.query.error !== null) return fail("google returned an error or the user cancelled");
  const code = input.query.code;
  if (!code || code.length > MAX_CODE_LENGTH) return fail("no code");
  const state = flowValue(input.query.state);
  const expected = flowValue(input.cookies.state);
  if (!state || !expected) return fail("state missing");
  if (!sameText(state, expected)) return fail("state does not match");
  const nonce = flowValue(input.cookies.nonce);
  const verifier = flowValue(input.cookies.verifier);
  if (!nonce || !verifier) return fail("nonce or verifier missing");

  const googleIdToken = await deps.exchangeCode(code, verifier);
  if (!googleIdToken) return fail("code exchange failed");
  if (!(await googleTokenFits(googleIdToken, nonce, deps.clientId, deps.nowSeconds))) {
    return fail("google ID token does not fit this flow");
  }

  const tokens = await deps.signInWithIdp(googleIdToken, nonce);
  if (!tokens) return { session: null, location: signInPath(next, "failed") };
  return keepIfInvited(tokens, deps, next);
}

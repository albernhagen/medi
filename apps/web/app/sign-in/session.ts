// Sign-in rules for the web server (ADR-0059): the session cookie, what the page shows and the
// emulator's test account. No Next.js or network code here, so the rules are unit tested.
import type { UnitSystem } from "../../lib/units";
import { MAX_RETURN_PATH_LENGTH } from "./return-section";

export { MAX_RETURN_PATH_LENGTH };

/** The HttpOnly cookie that holds the Firebase ID token. The browser's scripts never read it. */
export const SESSION_COOKIE = "medi_session";

/** Firebase ID tokens last an hour; the cookie never outlives its token or this cap. */
export const MAX_SESSION_SECONDS = 60 * 60;

/** The longest email a person can type (RFC 5321). */
export const MAX_EMAIL_LENGTH = 254;

/** What GET /me said about the session's token. */
export type MeAnswer =
  // `owner` is there only for the account that manages the invite list (MEDI-362). `units` is what the
  // account reads Medi in (MEDI-899), missing when the answer had none Medi knows.
  | { kind: "signed-in"; email: string; owner?: true; units?: UnitSystem }
  | { kind: "not-invited" }
  | { kind: "signed-out" }
  | { kind: "unavailable" };

/** A one-time note in the address after a sign-in or sign-out, such as `?status=not-invited`. */
export type SignInStatus =
  "not-invited" | "signed-out" | "failed" | "invalid-email" | "google-failed";

const STATUSES: readonly SignInStatus[] = [
  "not-invited",
  "signed-out",
  "failed",
  "invalid-email",
  "google-failed",
];

/** The status from the query string, or null for anything else. */
export function signInStatus(value: string | string[] | undefined): SignInStatus | null {
  const text = Array.isArray(value) ? value[0] : value;
  return STATUSES.find((s) => s === text) ?? null;
}

/** The plain sentence each status shows (design.md, Tone). */
export const STATUS_MESSAGES: Record<SignInStatus, string> = {
  "not-invited":
    "This email isn't invited to Medi yet, so you've been signed out. Ask the person who invited you to add it.",
  "signed-out": "You're signed out.",
  failed: "Sign-in didn't work. Try again in a few minutes.",
  "invalid-email": "Enter an email address, such as friend@example.com.",
  "google-failed": "Sign-in with Google didn't finish. Press Sign in with Google to try again.",
};

/** The typed email, trimmed and lower-cased, or null when it isn't one. */
export function testAccountEmail(value: unknown): string | null {
  if (typeof value !== "string") return null;
  const email = value.trim().toLowerCase();
  if (email.length === 0 || email.length > MAX_EMAIL_LENGTH) return null;
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email) ? email : null;
}

/**
 * How long the session cookie may last: until the token's `exp`, at most MAX_SESSION_SECONDS, or 0
 * when the token can't be read or has expired. The API checks the token itself; this only keeps
 * the browser from holding an expired one.
 */
export function sessionSeconds(token: string, nowSeconds: number): number {
  const payload = token.split(".")[1];
  if (!payload) return 0;
  let exp: unknown;
  try {
    exp = (JSON.parse(Buffer.from(payload, "base64url").toString("utf8")) as { exp?: unknown }).exp;
  } catch {
    return 0;
  }
  if (typeof exp !== "number" || !Number.isFinite(exp)) return 0;
  return Math.max(0, Math.min(MAX_SESSION_SECONDS, Math.floor(exp - nowSeconds)));
}

/** Cookie settings: HttpOnly, same-site, whole site, and Secure unless the stack is local. */
export function sessionCookieOptions(maxAge: number, local: boolean) {
  return {
    httpOnly: true,
    sameSite: "lax" as const,
    secure: !local,
    path: "/",
    maxAge,
  };
}

/** Where the sign-in action sends the browser after GET /me answered. */
export function afterSignIn(answer: MeAnswer): {
  keepSession: boolean;
  status: SignInStatus | null;
} {
  switch (answer.kind) {
    case "signed-in":
      return { keepSession: true, status: null };
    case "not-invited":
      return { keepSession: false, status: "not-invited" };
    default:
      return { keepSession: false, status: "failed" };
  }
}

/**
 * Whether the web server runs on a developer machine, by the API's rule (config.IsLocal):
 * MEDI_APP_ENVIRONMENT is "local" and Cloud Run's K_SERVICE is not set. Anywhere else the session
 * cookie is always Secure and the Auth emulator is never used, even with
 * FIREBASE_AUTH_EMULATOR_HOST set.
 */
export function isLocalServer(env: Record<string, string | undefined>): boolean {
  return env.MEDI_APP_ENVIRONMENT?.trim() === "local" && !env.K_SERVICE?.trim();
}

/** The Auth emulator's host:port, only on a local server; undefined everywhere else. */
export function emulatorHost(env: Record<string, string | undefined>): string | undefined {
  if (!isLocalServer(env)) return undefined;
  return env.FIREBASE_AUTH_EMULATOR_HOST?.trim() || undefined;
}

/** The settings real Google sign-in needs (MEDI-202). The client secret never leaves the server. */
export type GoogleSettings = {
  /** The site's origin from MEDI_PUBLIC_URL, such as https://medi.andybernhagen.com. */
  publicOrigin: string;
  clientId: string;
  clientSecret: string;
  /** Firebase's web API key: it names the project and is not a secret. */
  firebaseApiKey: string;
};

/**
 * The site's origin from MEDI_PUBLIC_URL, or undefined when it is unset or isn't an https URL (http
 * only for localhost).
 */
export function publicOrigin(env: Record<string, string | undefined>): string | undefined {
  const publicUrl = env.MEDI_PUBLIC_URL?.trim();
  if (!publicUrl) return undefined;
  let url: URL;
  try {
    url = new URL(publicUrl);
  } catch {
    return undefined;
  }
  const localHttp = url.protocol === "http:" && ["localhost", "127.0.0.1"].includes(url.hostname);
  if (url.protocol !== "https:" && !localHttp) return undefined;
  return url.origin;
}

/**
 * The Google sign-in settings, or undefined when any is missing or MEDI_PUBLIC_URL has no
 * publicOrigin. The redirect URI is built from it, never from the Host header.
 */
export function googleSettings(
  env: Record<string, string | undefined>,
): GoogleSettings | undefined {
  const origin = publicOrigin(env);
  const clientId = env.MEDI_GOOGLE_CLIENTID?.trim();
  const clientSecret = env.MEDI_GOOGLE_CLIENTSECRET?.trim();
  const firebaseApiKey = env.MEDI_FIREBASE_APIKEY?.trim();
  if (!origin || !clientId || !clientSecret || !firebaseApiKey) return undefined;
  return { publicOrigin: origin, clientId, clientSecret, firebaseApiKey };
}

/**
 * How this server signs people in: the Auth emulator on a local server that names one (it wins,
 * so local sign-in works as before), real Google when its settings are all set, or not at all.
 */
export type SignInMode =
  | { kind: "emulator"; emulatorHost: string }
  | { kind: "google"; settings: GoogleSettings }
  | { kind: "none" };

export function signInMode(env: Record<string, string | undefined>): SignInMode {
  const host = emulatorHost(env);
  if (host) return { kind: "emulator", emulatorHost: host };
  const settings = googleSettings(env);
  if (settings) return { kind: "google", settings };
  return { kind: "none" };
}

/** Where a signed-in visitor goes when there is no page to go back to (MEDI-97). */
export const DASHBOARD_PATH = "/areas";

/** The Alerts page (MEDI-585). */
export const NOTIFICATIONS_PATH = "/notifications";

/** The Alerts page's address, open at one area when there is an id. */
export function alertsPath(areaId: string | null): string {
  return areaId === null
    ? NOTIFICATIONS_PATH
    : `${NOTIFICATIONS_PATH}?${new URLSearchParams({ area: areaId })}`;
}

/** Where a person approves Claude's request to connect (MEDI-831, ADR-0343). */
export const CONNECT_PATH = "/connect";

/**
 * The longest `/connect?…` address kept through sign-in, once encoded. Its query holds two addresses, a
 * challenge and Claude's state, up to about 2,000 characters. Encoded, it goes in one cookie on the way
 * to Google (google-flow.ts), and browsers drop a cookie over 4,096 bytes, its name included.
 */
export const MAX_ENCODED_CONNECT_PATH_LENGTH = 4_000;

const isTooLong = (path: string) =>
  path.startsWith(`${CONNECT_PATH}?`)
    ? encodeURIComponent(path).length > MAX_ENCODED_CONNECT_PATH_LENGTH
    : path.length > MAX_RETURN_PATH_LENGTH;

/** The pages a return path may name with or without a query. */
const RETURN_PAGES: readonly string[] = [DASHBOARD_PATH, NOTIFICATIONS_PATH];

/**
 * The page to go back to after sign-in, or null. Only a forecast address (`/forecast?…`), a request to
 * connect (`/connect?…`), the areas dashboard (`/areas`) or the Alerts page (`/notifications`), the last
 * two with or without a query, on this site passes, so it can't name another host (`//evil`, `https:`).
 * It may not hold a backslash, a space or a control character, which some browsers read as a host.
 */
export function returnPath(value: unknown): string | null {
  const text = Array.isArray(value) ? (value as unknown[])[0] : value;
  if (typeof text !== "string" || isTooLong(text)) return null;
  const page =
    ["/forecast", CONNECT_PATH].find((path) => text.startsWith(`${path}?`)) ??
    RETURN_PAGES.find((path) => text === path || text.startsWith(`${path}?`));
  if (!page) return null;
  // eslint-disable-next-line no-control-regex
  if (/[\\\s\u0000-\u001f\u007f]/.test(text)) return null;
  try {
    const url = new URL(text, "http://medi.invalid");
    if (url.origin !== "http://medi.invalid" || url.pathname !== page) return null;
  } catch {
    return null;
  }
  return text;
}

/** The one public page (MEDI-592, ADR-0243): the marketing page, the same for every visitor. */
export const PUBLIC_PAGE = "/welcome";

/**
 * The addresses proxy.ts leaves to the API (MEDI-831, ADR-0343): Claude calls them, not a browser. The
 * API checks its own tokens on them and answers 401 itself.
 */
export const API_PATHS: ReadonlySet<string> = new Set([
  "/mcp",
  "/oauth/token",
  "/.well-known/oauth-protected-resource",
  "/.well-known/oauth-protected-resource/mcp",
  "/.well-known/oauth-authorization-server",
]);

/**
 * The only addresses a visitor without a session may open (MEDI-413, ADR-0143): the public page and
 * robots.txt (ADR-0243), the sign-in page and its Google routes, its tab icon, and the search box's
 * route, which answers 401 itself. Then the app manifest and its icons (ADR-0212): browsers fetch
 * them without the cookie, and they hold only Medi's name and logo. Last, the service worker's
 * script (ADR-0303): a browser can't update it from behind a redirect, and it holds no data. And the
 * ones Claude calls (ADR-0343).
 */
const OPEN_PATHS: ReadonlySet<string> = new Set([
  PUBLIC_PAGE,
  "/robots.txt",
  "/sign-in",
  "/sign-in/google",
  "/sign-in/callback",
  "/icon.svg",
  "/search/places",
  "/manifest.webmanifest",
  "/apple-icon",
  "/app-icons/icon-192.png",
  "/app-icons/icon-512.png",
  "/app-icons/maskable-512.png",
  "/sw.js",
  ...API_PATHS,
]);

/**
 * Where to send a request before any page runs, or null to let it through. Without a session, the
 * home address goes to the public page and any other closed address to sign-in.
 */
export function signInRedirect(
  path: string,
  query: string,
  session: string | undefined,
): string | null {
  if (session || OPEN_PATHS.has(path)) return null;
  if (path === "/") return PUBLIC_PAGE;
  return signInPath(`${path}${query}`);
}

/**
 * Whether a request reads the session, so proxy.ts renews it first (ADR-0223). The Google routes and
 * a form sent to /sign-in (sign in, sign out) set the session themselves, and the icons need none.
 */
export function readsSession(method: string, path: string): boolean {
  if (path === "/sign-in") return method !== "POST";
  return path === "/search/places" || !OPEN_PATHS.has(path);
}

/** What the sign-in page calls the page it goes back to. */
export function returnName(
  next: string,
): "this forecast" | "your areas" | "your alerts" | "Claude's request" {
  if (next.startsWith("/forecast?")) return "this forecast";
  if (next.startsWith(`${CONNECT_PATH}?`)) return "Claude's request";
  return next.startsWith(NOTIFICATIONS_PATH) ? "your alerts" : "your areas";
}

/** The forecast address for a typed point, used as the return path. */
export function forecastPath(point: { latitude: string; longitude: string }): string {
  return `/forecast?${new URLSearchParams({ latitude: point.latitude, longitude: point.longitude })}`;
}

/** The sign-in page, with the page to come back to when it is a valid return path. */
export function signInPath(next: string | null, status: SignInStatus | null = null): string {
  const query = new URLSearchParams();
  if (status) query.set("status", status);
  const back = returnPath(next);
  if (back) query.set("next", back);
  const text = query.toString();
  return text ? `/sign-in?${text}` : "/sign-in";
}

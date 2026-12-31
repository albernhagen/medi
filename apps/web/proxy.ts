// Entry point: Next.js runs this before every route (MEDI-413, ADR-0143). A request without a
// session cookie goes to sign-in (from "/", to the public page, ADR-0243), so a new page is private
// unless session.ts opens it. It only looks for the cookie: the API checks the token itself on every
// call (ADR-0062).
// First it renews a session that has ended or is about to, with the refresh cookie (ADR-0223).
// Every answer also carries the content security policy with a fresh nonce (MEDI-321, ADR-0169).
import { NextResponse, type NextRequest } from "next/server";
import { contentSecurityPolicy, NONCE_HEADER, newNonce } from "./lib/content-security-policy";
import { renewFirebaseTokens } from "./lib/auth-client";
import { accountMark } from "./app/shell/nav-slot";
import {
  REFRESH_COOKIE,
  renewalBudget,
  renewedSession,
  sessionCookies,
} from "./lib/session-renewal";
import {
  PUBLIC_PAGE,
  readsSession,
  SESSION_COOKIE,
  signInMode,
  signInRedirect,
} from "./app/sign-in/session";

const CSP = "content-security-policy";
const ACCOUNT_HEADER = "x-medi-account";

const logRenewal = (message: string) => console.error(`[session] ${message}`);

/** One count for the whole process, so made-up cookies can't cause unlimited calls (ADR-0223). */
const mayRenew = renewalBudget(logRenewal);

export async function proxy(request: NextRequest): Promise<NextResponse> {
  const nonce = newNonce((bytes) => crypto.getRandomValues(bytes));
  const policy = contentSecurityPolicy(nonce, { dev: process.env.NODE_ENV === "development" });
  const changed = await renew(request);
  // The page or action behind this request must see the new cookies too, not the browser's old ones.
  for (const { name, value } of changed) {
    if (value) request.cookies.set(name, value);
    else request.cookies.delete(name);
  }
  const response = route(request, nonce, policy);
  for (const { name, value, options } of changed) response.cookies.set(name, value, options);
  // Next.js reads this internal header as "the action changed a cookie" and renders the page again in
  // the action's answer. That would take the add-place sheet away (ADR-0248). The browser still gets
  // both cookies, and the action reads the new ones from the request.
  if (isAction(request)) response.headers.delete("x-middleware-set-cookie");
  response.headers.set(CSP, policy);
  // For the service worker, which keeps one account's pages on the device (ADR-0334): a hash of the
  // user's id, as in the navigation's cookie, or "none". It can't read the session cookie itself.
  const session = request.cookies.get(SESSION_COOKIE)?.value;
  const account = session ? accountMark(session) : "none";
  if (account) response.headers.set(ACCOUNT_HEADER, account);
  return response;
}

/** A server action called from a page's script. */
const isAction = (request: NextRequest) =>
  request.method === "POST" && request.headers.has("next-action");

/** The session cookies to change before this request goes on: renewed, cleared, or none. */
async function renew(request: NextRequest): Promise<ReturnType<typeof sessionCookies>> {
  if (!readsSession(request.method, request.nextUrl.pathname)) return [];
  const mode = signInMode(process.env);
  if (mode.kind === "none") return [];
  const server =
    mode.kind === "emulator"
      ? { emulatorHost: mode.emulatorHost }
      : { firebaseApiKey: mode.settings.firebaseApiKey };
  const session = await renewedSession(
    {
      session: request.cookies.get(SESSION_COOKIE)?.value,
      refresh: request.cookies.get(REFRESH_COOKIE)?.value,
    },
    {
      renew: (refreshToken) =>
        renewFirebaseTokens(refreshToken, {
          server,
          fetch: (url, init) => fetch(url, init),
          log: logRenewal,
        }),
      mayRenew,
      nowSeconds: Date.now() / 1000,
    },
  );
  // Only a local server uses the emulator, and only there is a cookie not Secure.
  return session === undefined ? [] : sessionCookies(session, mode.kind === "emulator");
}

function route(request: NextRequest, nonce: string, policy: string): NextResponse {
  // Next.js reads the nonce from the request's policy and puts it on its own scripts; the root
  // layout reads NONCE_HEADER for its theme script. Both overwrite anything the browser sent.
  const headers = new Headers(request.headers);
  headers.set(CSP, policy);
  headers.set(NONCE_HEADER, nonce);
  // The public page is the same for everyone (ADR-0243), so no cookie reaches it or its layout.
  if (request.nextUrl.pathname === PUBLIC_PAGE) headers.delete("cookie");
  const next = () => NextResponse.next({ request: { headers } });

  // A form's server action checks the session itself and answers in its own format, which a
  // redirect from here would break when a session can't be renewed while a page is open.
  if (isAction(request)) return next();

  const { pathname, search } = request.nextUrl;
  const target = signInRedirect(pathname, search, request.cookies.get(SESSION_COOKIE)?.value);
  if (!target) return next();
  const response = NextResponse.redirect(new URL(target, request.url), 307);
  response.headers.set("cache-control", "no-store");
  return response;
}

// Everything but the built scripts, styles and fonts, which the sign-in page needs too.
export const config = { matcher: ["/((?!_next/static/).*)"] };

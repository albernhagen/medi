// Entry point: Next.js runs this before every route (MEDI-413, ADR-0143). A request without a
// session cookie goes to sign-in (from "/", to the public page, ADR-0243), so a new page is private
// unless session.ts opens it. It only looks for the cookie: the API checks the token itself on every
// call (ADR-0062).
// First it renews a session that has ended or is about to, with the refresh cookie (ADR-0223).
// The few addresses Claude calls go to the API with no session read or renewed (ADR-0343).
// Every answer also carries the content security policy with a fresh nonce (MEDI-321, ADR-0169).
import { NextResponse, type NextRequest } from "next/server";
import { contentSecurityPolicy, NONCE_HEADER, newNonce } from "./lib/content-security-policy";
import { renewFirebaseTokens } from "./lib/auth-client";
import { accountMark } from "./app/shell/nav-slot";
import {
  ACCOUNT_HEADER,
  REFRESH_COOKIE,
  RENEWAL_WAITING,
  renewalBudget,
  renewedSession,
  sessionCookies,
} from "./lib/session-renewal";
import {
  API_PATHS,
  CONNECT_PATH,
  PUBLIC_PAGE,
  readsSession,
  SESSION_COOKIE,
  signInMode,
  signInRedirect,
} from "./app/sign-in/session";

const CSP = "content-security-policy";
/** On an answer whose request got a new session from Firebase, so the session hasn't ended. */
const RENEWED_HEADER = "x-medi-renewed";

const logRenewal = (message: string) => console.error(`[session] ${message}`);

/** One count for the whole process, so made-up cookies can't cause unlimited calls (ADR-0223). */
const mayRenew = renewalBudget(logRenewal);

export async function proxy(request: NextRequest): Promise<NextResponse> {
  const nonce = newNonce((bytes) => crypto.getRandomValues(bytes));
  const { pathname } = request.nextUrl;
  const policy = contentSecurityPolicy(nonce, {
    dev: process.env.NODE_ENV === "development",
    connect: pathname === CONNECT_PATH,
  });
  if (API_PATHS.has(pathname)) return toApi(request, policy);
  const changed = await renew(request);
  // The page or action behind this request must see the new cookies too, not the browser's old ones.
  for (const { name, value } of changed) {
    if (value) request.cookies.set(name, value);
    else request.cookies.delete(name);
  }
  // For the service worker, which keeps one account's pages on the device (ADR-0334), and the sign-in
  // page. The worker can't read the cookies, and no page reads the refresh cookie (ADR-0223).
  const session = request.cookies.get(SESSION_COOKIE)?.value;
  const noSession = request.cookies.has(REFRESH_COOKIE) ? RENEWAL_WAITING : "none";
  const account = session ? accountMark(session) : noSession;
  const response = route(request, nonce, policy, account);
  for (const { name, value, options } of changed) response.cookies.set(name, value, options);
  // Next.js reads this internal header as "the action changed a cookie" and renders the page again in
  // the action's answer. That would take the add-place sheet away (ADR-0248). The browser still gets
  // both cookies, and the action reads the new ones from the request.
  if (isAction(request)) response.headers.delete("x-middleware-set-cookie");
  response.headers.set(CSP, policy);
  if (account) response.headers.set(ACCOUNT_HEADER, account);
  if (session && changed.length > 0) response.headers.set(RENEWED_HEADER, "1");
  return response;
}

/** Claude's calls: no cookie goes further than here, and none is set (ADR-0343). */
function toApi(request: NextRequest, policy: string): NextResponse {
  const headers = new Headers(request.headers);
  headers.delete("cookie");
  const response = NextResponse.next({ request: { headers } });
  response.headers.set(CSP, policy);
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

function route(
  request: NextRequest,
  nonce: string,
  policy: string,
  account: string | null,
): NextResponse {
  // Next.js reads the nonce from the request's policy and puts it on its own scripts; the root
  // layout reads NONCE_HEADER for its theme script. All three overwrite anything the browser sent.
  const headers = new Headers(request.headers);
  headers.set(CSP, policy);
  headers.set(NONCE_HEADER, nonce);
  headers.set(ACCOUNT_HEADER, account ?? "");
  // The public page is the same for everyone (ADR-0243), so nothing about the visitor reaches it.
  if (request.nextUrl.pathname === PUBLIC_PAGE) {
    for (const name of ["cookie", ACCOUNT_HEADER]) headers.delete(name);
  }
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

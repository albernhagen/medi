// Entry point: Next.js runs this before every route (MEDI-413, ADR-0143). A request without a
// session cookie goes to sign-in, so a new page is private unless session.ts opens it. It only
// looks for the cookie: the API checks the token itself on every call (ADR-0062).
// Every answer also carries the content security policy with a fresh nonce (MEDI-321, ADR-0169).
import { NextResponse, type NextRequest } from "next/server";
import { contentSecurityPolicy, NONCE_HEADER, newNonce } from "./lib/content-security-policy";
import { SESSION_COOKIE, signInRedirect } from "./app/sign-in/session";

const CSP = "content-security-policy";

export function proxy(request: NextRequest): NextResponse {
  const nonce = newNonce((bytes) => crypto.getRandomValues(bytes));
  const policy = contentSecurityPolicy(nonce, { dev: process.env.NODE_ENV === "development" });
  const response = route(request, nonce, policy);
  response.headers.set(CSP, policy);
  return response;
}

function route(request: NextRequest, nonce: string, policy: string): NextResponse {
  // Next.js reads the nonce from the request's policy and puts it on its own scripts; the root
  // layout reads NONCE_HEADER for its theme script. Both overwrite anything the browser sent.
  const headers = new Headers(request.headers);
  headers.set(CSP, policy);
  headers.set(NONCE_HEADER, nonce);
  const next = () => NextResponse.next({ request: { headers } });

  // A form's server action checks the session itself and answers in its own format, which a
  // redirect from here would break when a session ends while a page is open.
  if (request.method === "POST" && request.headers.has("next-action")) return next();

  const { pathname, search } = request.nextUrl;
  const target = signInRedirect(pathname, search, request.cookies.get(SESSION_COOKIE)?.value);
  if (!target) return next();
  const response = NextResponse.redirect(new URL(target, request.url), 307);
  response.headers.set("cache-control", "no-store");
  return response;
}

// Everything but the built scripts, styles and fonts, which the sign-in page needs too.
export const config = { matcher: ["/((?!_next/static/).*)"] };

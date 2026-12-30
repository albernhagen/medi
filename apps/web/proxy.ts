// Entry point: Next.js runs this before every route (MEDI-413, ADR-0143). A request without a
// session cookie goes to sign-in, so a new page is private unless session.ts opens it. It only
// looks for the cookie: the API checks the token itself on every call (ADR-0062).
import { NextResponse, type NextRequest } from "next/server";
import { SESSION_COOKIE, signInRedirect } from "./app/sign-in/session";

export function proxy(request: NextRequest): NextResponse {
  // A form's server action checks the session itself and answers in its own format, which a
  // redirect from here would break when a session ends while a page is open.
  if (request.method === "POST" && request.headers.has("next-action")) return NextResponse.next();

  const { pathname, search } = request.nextUrl;
  const target = signInRedirect(pathname, search, request.cookies.get(SESSION_COOKIE)?.value);
  if (!target) return NextResponse.next();
  const response = NextResponse.redirect(new URL(target, request.url), 307);
  response.headers.set("cache-control", "no-store");
  return response;
}

// Everything but the built scripts, styles and fonts, which the sign-in page needs too.
export const config = { matcher: ["/((?!_next/static/).*)"] };

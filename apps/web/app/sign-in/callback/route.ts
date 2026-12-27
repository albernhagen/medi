// Entry point: GET /sign-in/callback, where Google sends the browser back (MEDI-202, ADR-0095).
// Checks the flow, trades the code for a Firebase ID token, keeps it in the medi_session cookie
// only for an invited user, and always clears the flow cookies. Answers 404 unless the server
// signs in with real Google. Logs hold fixed sentences and HTTP statuses only.
import { NextResponse, type NextRequest } from "next/server";
import { exchangeGoogleCode, getMe, signInWithGoogleIdToken } from "../../../lib/auth-client";
import { finishGoogleSignIn, FLOW_COOKIES, flowCookieOptions, redirectUri } from "../google-flow";
import { SESSION_COOKIE, sessionCookieOptions, signInMode } from "../session";

export const dynamic = "force-dynamic";

const log = (message: string) => console.error(`[sign-in] ${message}`);

export async function GET(request: NextRequest): Promise<Response> {
  const mode = signInMode(process.env);
  if (mode.kind !== "google") return new NextResponse("Not found", { status: 404 });
  const { settings } = mode;
  const query = request.nextUrl.searchParams;
  const jar = request.cookies;
  const callback = redirectUri(settings);

  const result = await finishGoogleSignIn(
    {
      query: { code: query.get("code"), state: query.get("state"), error: query.get("error") },
      cookies: {
        state: jar.get(FLOW_COOKIES.state)?.value,
        nonce: jar.get(FLOW_COOKIES.nonce)?.value,
        verifier: jar.get(FLOW_COOKIES.verifier)?.value,
        next: jar.get(FLOW_COOKIES.next)?.value,
      },
    },
    {
      clientId: settings.clientId,
      exchangeCode: (code, verifier) =>
        exchangeGoogleCode(code, {
          clientId: settings.clientId,
          clientSecret: settings.clientSecret,
          redirectUri: callback,
          codeVerifier: verifier,
          fetch: (url, init) => fetch(url, init),
          log,
        }),
      signInWithIdp: (googleIdToken, rawNonce) =>
        signInWithGoogleIdToken(googleIdToken, {
          firebaseApiKey: settings.firebaseApiKey,
          rawNonce,
          requestUri: callback,
          fetch: (url, init) => fetch(url, init),
          log,
        }),
      getMe: (token) =>
        getMe(token, {
          baseUrl: process.env.MEDI_API_URL,
          audience: process.env.MEDI_API_AUDIENCE,
          fetch: (url, init) => fetch(url, init),
          log,
        }),
      nowSeconds: Date.now() / 1000,
      log,
    },
  );

  // The location is a path on this site; the origin comes from MEDI_PUBLIC_URL, never the Host header.
  const response = NextResponse.redirect(new URL(result.location, settings.publicOrigin), 303);
  response.headers.set("cache-control", "no-store");
  for (const name of Object.values(FLOW_COOKIES)) {
    response.cookies.set(name, "", flowCookieOptions(0));
  }
  if (result.session) {
    response.cookies.set(
      SESSION_COOKIE,
      result.session.token,
      sessionCookieOptions(result.session.maxAge, false),
    );
  } else {
    response.cookies.set(SESSION_COOKIE, "", sessionCookieOptions(0, false));
  }
  return response;
}

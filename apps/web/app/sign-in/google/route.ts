// Entry point: GET /sign-in/google, where the sign-in page's Google button goes (MEDI-202,
// ADR-0095). Sets the flow cookies and sends the browser to Google. It runs only when the server
// signs in with real Google; with the local Auth emulator, or with no settings, it answers 404.
import { NextResponse, type NextRequest } from "next/server";
import { FLOW_COOKIE_SECONDS, flowCookieOptions, startGoogleSignIn } from "../google-flow";
import { signInMode } from "../session";

export const dynamic = "force-dynamic";

export async function GET(request: NextRequest): Promise<Response> {
  const mode = signInMode(process.env);
  if (mode.kind !== "google") return new NextResponse("Not found", { status: 404 });
  const { location, cookies } = await startGoogleSignIn(
    mode.settings,
    request.nextUrl.searchParams.get("next"),
    (bytes) => crypto.getRandomValues(bytes),
  );
  const response = NextResponse.redirect(location, 303);
  response.headers.set("cache-control", "no-store");
  for (const cookie of cookies) {
    response.cookies.set(cookie.name, cookie.value, flowCookieOptions(FLOW_COOKIE_SECONDS));
  }
  return response;
}

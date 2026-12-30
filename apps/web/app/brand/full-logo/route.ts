// Entry point for /brand/full-logo (MEDI-392, ADR-0162): passes the full logo artwork on from the
// API, for the top bar's img element only. The API serves it only to a signed-in account whose
// switch is on; anything else is a 404 here. The browser never calls the API (ADR-0032).
import { SignedOutError } from "../../../lib/medi-api-client";
import { sessionToken } from "../../areas/load";
import { logoApi } from "../../settings/load";
import { ARTWORK_CACHE_HEADERS, ARTWORK_HEADERS } from "../../settings/logo-settings";

export const dynamic = "force-dynamic";

function notFound(): Response {
  return new Response(null, { status: 404, headers: ARTWORK_HEADERS });
}

export async function GET(): Promise<Response> {
  const token = await sessionToken();
  if (!token) return notFound();
  try {
    const logo = await logoApi(token).getFullLogo();
    if (!logo.ok) return notFound();
    return new Response(logo.body, {
      status: 200,
      headers: { ...ARTWORK_HEADERS, ...ARTWORK_CACHE_HEADERS, "content-type": logo.contentType },
    });
  } catch (error) {
    if (error instanceof SignedOutError) return notFound();
    throw error;
  }
}

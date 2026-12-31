// Entry point helpers for the owner's pages (MEDI-606): ask the API's GET /me who the session is
// for. This decides only what the web server renders; the API checks the owner on every owner call.
import { notFound } from "next/navigation";
import { getMe } from "../../lib/auth-client";
import { createMediApiClient, SignedOutError, type MediApiClient } from "../../lib/medi-api-client";
import { sessionToken, toSignIn } from "../areas/load";
import type { MeAnswer } from "../sign-in/session";

function whoIs(token: string): Promise<MeAnswer> {
  return getMe(token, {
    baseUrl: process.env.MEDI_API_URL,
    audience: process.env.MEDI_API_AUDIENCE,
    fetch: (url, init) => fetch(url, init),
    log: (message) => console.error(`[admin] ${message}`),
  });
}

/**
 * Runs one owner call with the session's token; a missing or refused session goes to sign-in. The API
 * decides who the owner is on every call. `name` starts each log line.
 */
export async function withOwnerApi<T>(
  name: string,
  call: (api: MediApiClient) => Promise<T>,
): Promise<T> {
  const token = await sessionToken();
  if (!token) toSignIn();
  try {
    return await call(
      createMediApiClient({
        baseUrl: process.env.MEDI_API_URL,
        audience: process.env.MEDI_API_AUDIENCE,
        fetch: (url, init) => fetch(url, init),
        token,
        log: (message) => console.error(`[${name}] ${message}`),
      }),
    );
  } catch (error) {
    if (error instanceof SignedOutError) toSignIn(error);
    throw error;
  }
}

/** Whether the session is the owner's, to show the link to the Admin page. Any failure is a no. */
export async function isOwner(): Promise<boolean> {
  const token = await sessionToken();
  if (!token) return false;
  const me = await whoIs(token);
  return me.kind === "signed-in" && me.owner === true;
}

/**
 * The gate every owner page passes before it renders anything. A signed-out or uninvited visitor
 * goes to sign-in and anyone else who isn't the owner gets the 404. "unavailable" means the API
 * couldn't say, so the page must show nothing of the owner's.
 */
export async function ownerCheck(): Promise<"owner" | "unavailable"> {
  const token = await sessionToken();
  if (!token) toSignIn();
  const me = await whoIs(token);
  switch (me.kind) {
    case "signed-out":
      return toSignIn();
    case "not-invited":
      return toSignIn(new SignedOutError("not-invited"));
    case "unavailable":
      return "unavailable";
    case "signed-in":
      if (me.owner !== true) notFound();
      return "owner";
  }
}

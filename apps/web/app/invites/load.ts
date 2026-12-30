// Entry point helpers for /invites: read the session cookie on the Next.js server and call the API
// with its token. The API decides who the owner is on every call; nothing here grants access.
import { getMe } from "../../lib/auth-client";
import { createMediApiClient, SignedOutError } from "../../lib/medi-api-client";
import { sessionToken, toSignIn } from "../areas/load";
import type { InvitesSource } from "./invites";

const log = (message: string) => console.error(`[invites] ${message}`);

/** Whether the session is the owner's, to show the link to the page. Any failure is a no. */
export async function isOwner(): Promise<boolean> {
  const token = await sessionToken();
  if (!token) return false;
  const me = await getMe(token, {
    baseUrl: process.env.MEDI_API_URL,
    audience: process.env.MEDI_API_AUDIENCE,
    fetch: (url, init) => fetch(url, init),
    log,
  });
  return me.kind === "signed-in" && me.owner === true;
}

/** Runs one call with the session's token; a missing or refused session goes to sign-in. */
export async function withInvites<T>(call: (api: InvitesSource) => Promise<T>): Promise<T> {
  const token = await sessionToken();
  if (!token) toSignIn();
  try {
    return await call(
      createMediApiClient({
        baseUrl: process.env.MEDI_API_URL,
        audience: process.env.MEDI_API_AUDIENCE,
        fetch: (url, init) => fetch(url, init),
        token,
        log,
      }),
    );
  } catch (error) {
    if (error instanceof SignedOutError) toSignIn(error);
    throw error;
  }
}

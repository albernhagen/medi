// Entry point helpers for the owner's pages (MEDI-606): ask the API's GET /me who the session is
// for. This decides only what the web server renders; the API checks the owner on every owner call.
import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { cache } from "react";
import { getMe } from "../../lib/auth-client";
import { SignedOutError } from "../../lib/medi-api-client";
import { sessionToken, toSignIn } from "../areas/load";
import type { MeAnswer } from "../sign-in/session";

/** One GET /me per page request: the navigation's Admin item and an owner page share the answer. */
const whoIs = cache((token: string): Promise<MeAnswer> =>
  getMe(token, {
    baseUrl: process.env.MEDI_API_URL,
    audience: process.env.MEDI_API_AUDIENCE,
    fetch: (url, init) => fetch(url, init),
    log: (message) => console.error(`[admin] ${message}`),
  }),
);

/** Whether the session is the owner's, to show Admin in the navigation. Any failure is a no. */
export async function isOwner(): Promise<boolean> {
  const token = await sessionToken();
  if (!token) return false;
  const me = await whoIs(token);
  return me.kind === "signed-in" && me.owner === true;
}

/** An owner page's title, for the owner only: anyone else's 404 doesn't name the page (MEDI-639). */
export async function ownerMetadata(): Promise<Metadata> {
  return (await isOwner()) ? { title: "Admin | Medi" } : {};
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

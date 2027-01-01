// Entry point for /sign-in: reads the session cookie on the Next.js server and asks the API's
// GET /me who it is for (ADR-0059). The token never reaches the browser's scripts.
import type { Metadata } from "next";
import { cookies, headers } from "next/headers";
import { getMe } from "../../lib/auth-client";
import { ACCOUNT_HEADER, RENEWAL_WAITING } from "../../lib/session-renewal";
import { signIn, signOut } from "./actions";
import { returnPath, SESSION_COOKIE, signInMode, signInStatus, type MeAnswer } from "./session";
import { SignInView } from "./sign-in-view";

export const metadata: Metadata = { title: "Sign in · Medi" };

export default async function SignInPage({
  searchParams,
}: {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const params = await searchParams;
  const token = (await cookies()).get(SESSION_COOKIE)?.value;
  const me: MeAnswer = token
    ? await getMe(token, {
        baseUrl: process.env.MEDI_API_URL,
        audience: process.env.MEDI_API_AUDIENCE,
        fetch: (url, init) => fetch(url, init),
        log: (message) => console.error(`[sign-in] ${message}`),
      })
    : { kind: "signed-out" };
  return (
    <SignInView
      me={me}
      waiting={(await headers()).get(ACCOUNT_HEADER) === RENEWAL_WAITING}
      status={me.kind === "signed-in" ? null : signInStatus(params.status)}
      mode={signInMode(process.env).kind}
      next={returnPath(params.next)}
      signIn={signIn}
      signOut={signOut}
    />
  );
}

"use server";
// Entry point: the sign-in page's two form actions. They run on the Next.js server, which holds the
// ID token in an HttpOnly cookie and passes it to the API; the browser never calls the API
// (ADR-0032, ADR-0059). Next.js checks each action's Origin header against the host.
import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { getMe, signInOnEmulator } from "../../lib/auth-client";
import { signInFlow, signOutResult, type SignInResult } from "./flow";
import { emulatorHost, isLocalServer, SESSION_COOKIE, sessionCookieOptions } from "./session";

const log = (message: string) => console.error(`[sign-in] ${message}`);

async function apply(result: SignInResult): Promise<never> {
  const jar = await cookies();
  if (result.session) {
    // Secure everywhere but a local server, whatever FIREBASE_AUTH_EMULATOR_HOST says.
    const local = isLocalServer(process.env);
    jar.set(
      SESSION_COOKIE,
      result.session.token,
      sessionCookieOptions(result.session.maxAge, local),
    );
  } else {
    jar.delete(SESSION_COOKIE);
  }
  redirect(result.location);
}

export async function signIn(formData: FormData): Promise<void> {
  const result = await signInFlow(
    formData.get("email"),
    {
      emulatorHost: emulatorHost(process.env),
      signInOnEmulator: (email, host) =>
        signInOnEmulator(email, {
          emulatorHost: host,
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
    },
    formData.get("next"),
  );
  await apply(result);
}

export async function signOut(): Promise<void> {
  await apply(signOutResult());
}

"use server";
// Entry point: the sign-in page's two form actions. They run on the Next.js server, which holds the
// tokens in HttpOnly cookies and passes the ID token to the API; the browser never calls the API
// (ADR-0032, ADR-0059). Next.js checks each action's Origin header against the host.
import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { getMe, signInOnEmulator } from "../../lib/auth-client";
import { sessionCookies } from "../../lib/session-renewal";
import { areasApi, sessionToken } from "../areas/load";
import { navSlotCookie } from "../shell/nav-slot";
import { signInFlow, signOutFlow, SIGN_OUT_DEVICE_TIMEOUT_MS, type SignInResult } from "./flow";
import { emulatorHost, isLocalServer } from "./session";

const log = (message: string) => console.error(`[sign-in] ${message}`);

async function apply(result: SignInResult): Promise<never> {
  const jar = await cookies();
  // Secure everywhere but a local server, whatever FIREBASE_AUTH_EMULATOR_HOST says.
  for (const cookie of sessionCookies(result.session, isLocalServer(process.env))) {
    jar.set(cookie.name, cookie.value, cookie.options);
  }
  if (result.navSlot) {
    const cookie = navSlotCookie(result.navSlot, isLocalServer(process.env));
    jar.set(cookie.name, cookie.value, cookie.options);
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

export async function signOut(formData: FormData): Promise<void> {
  const token = await sessionToken();
  const result = await signOutFlow(formData.get("device"), async (id) => {
    const limits = { devicesTimeoutMs: SIGN_OUT_DEVICE_TIMEOUT_MS };
    if (token) await areasApi(token, limits).removeDevice(id);
  });
  await apply(result);
}

// What the sign-in and sign-out actions do, apart from Next.js: the actions in actions.ts pass in
// the adapters and apply the result to the cookie and the redirect.
import type { FirebaseTokens, Session } from "../../lib/session-renewal";
import { DEVICE_ID } from "../notifications/devices";
import { navSlotMark } from "../shell/nav-slot";
import {
  afterSignIn,
  DASHBOARD_PATH,
  returnPath,
  sessionSeconds,
  signInPath,
  testAccountEmail,
  type MeAnswer,
} from "./session";

export type SignInDeps = {
  /** FIREBASE_AUTH_EMULATOR_HOST on a local server, or undefined when sign-in isn't set up. */
  emulatorHost: string | undefined;
  signInOnEmulator: (email: string, emulatorHost: string) => Promise<FirebaseTokens | null>;
  getMe: (token: string) => Promise<MeAnswer>;
  nowSeconds: number;
};

/** The cookies to set (or clear, when `session` is null) and the page to go to next. */
export type SignInResult = {
  session: Session | null;
  location: string;
  /** What the navigation's cookie says about the account signed in (shell/nav-slot.ts). */
  navSlot?: string;
};

/**
 * Signs the test Google account in on the emulator, then asks the API whether it is invited. Only
 * an invited, unexpired token is kept; anything else clears the session. `nextInput` is the page to
 * go back to: a forecast address or the areas dashboard on this site, or it is ignored and a
 * signed-in visitor goes to the dashboard. A failure keeps it, so the next try still goes back.
 */
export async function signInFlow(
  emailInput: unknown,
  deps: SignInDeps,
  nextInput: unknown = null,
): Promise<SignInResult> {
  const next = returnPath(nextInput);
  const page = (status: Parameters<typeof signInPath>[1]) => signInPath(next, status);
  const host = deps.emulatorHost?.trim();
  if (!host) return { session: null, location: page("failed") };
  const email = testAccountEmail(emailInput);
  if (!email) return { session: null, location: page("invalid-email") };

  const tokens = await deps.signInOnEmulator(email, host);
  if (!tokens) return { session: null, location: page("failed") };
  return keepIfInvited(tokens, deps, next);
}

/**
 * Asks GET /me about a fresh Firebase ID token. Only an invited, unexpired token is kept; anything
 * else clears the session. Shared by the emulator and Google sign-in.
 */
export async function keepIfInvited(
  { idToken, refreshToken }: FirebaseTokens,
  deps: Pick<SignInDeps, "getMe" | "nowSeconds">,
  next: string | null,
): Promise<SignInResult> {
  const me = await deps.getMe(idToken);
  const answer = afterSignIn(me);
  const maxAge = sessionSeconds(idToken, deps.nowSeconds);
  if (!answer.keepSession) return { session: null, location: signInPath(next, answer.status) };
  if (maxAge === 0) return { session: null, location: signInPath(next, "failed") };
  // Known before the first page, so its navigation has the room it needs from the first paint.
  const navSlot = navSlotMark(idToken, me.kind === "signed-in" && me.owner === true);
  return {
    session: { token: idToken, maxAge, refreshToken },
    location: next ?? DASHBOARD_PATH,
    ...(navSlot ? { navSlot } : {}),
  };
}

/** How long sign-out waits for the API to remove the device (MEDI-588). */
export const SIGN_OUT_DEVICE_TIMEOUT_MS = 3_000;

/**
 * Sign-out takes this device off the person's notifications first, while the session still works
 * (MEDI-588). `device` is its id from the form, or anything else when it has none. Whatever comes of
 * that, the session ends: the browser has also ended its own subscription (sign-out-form.tsx).
 */
export async function signOutFlow(
  device: unknown,
  remove: (id: string) => Promise<unknown>,
): Promise<SignInResult> {
  if (typeof device === "string" && DEVICE_ID.test(device)) {
    try {
      await remove(device);
    } catch {
      // Signed out anyway.
    }
  }
  return signOutResult();
}

/** Sign-out clears the session and says so. */
export function signOutResult(): SignInResult {
  return { session: null, location: signInPath(null, "signed-out") };
}

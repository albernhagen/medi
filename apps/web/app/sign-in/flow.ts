// What the sign-in and sign-out actions do, apart from Next.js: the actions in actions.ts pass in
// the adapters and apply the result to the cookie and the redirect.
import {
  afterSignIn,
  sessionSeconds,
  testAccountEmail,
  type MeAnswer,
  type SignInStatus,
} from "./session";

export type SignInDeps = {
  /** FIREBASE_AUTH_EMULATOR_HOST, or undefined when sign-in isn't set up. */
  emulatorHost: string | undefined;
  signInOnEmulator: (email: string, emulatorHost: string) => Promise<string | null>;
  getMe: (token: string) => Promise<MeAnswer>;
  nowSeconds: number;
};

/** The cookie to set (or clear, when `session` is null) and the page to go to next. */
export type SignInResult = {
  session: { token: string; maxAge: number } | null;
  location: string;
};

const page = (status: SignInStatus | null) => (status ? `/sign-in?status=${status}` : "/sign-in");

/**
 * Signs the test Google account in on the emulator, then asks the API whether it is invited. Only
 * an invited, unexpired token is kept; anything else clears the session.
 */
export async function signInFlow(emailInput: unknown, deps: SignInDeps): Promise<SignInResult> {
  const host = deps.emulatorHost?.trim();
  if (!host) return { session: null, location: page("failed") };
  const email = testAccountEmail(emailInput);
  if (!email) return { session: null, location: page("invalid-email") };

  const token = await deps.signInOnEmulator(email, host);
  if (!token) return { session: null, location: page("failed") };

  const next = afterSignIn(await deps.getMe(token));
  const maxAge = sessionSeconds(token, deps.nowSeconds);
  if (!next.keepSession) return { session: null, location: page(next.status) };
  if (maxAge === 0) return { session: null, location: page("failed") };
  return { session: { token, maxAge }, location: page(null) };
}

/** Sign-out clears the session and says so. */
export function signOutResult(): SignInResult {
  return { session: null, location: page("signed-out") };
}

// What the sign-in and sign-out actions do, apart from Next.js: the actions in actions.ts pass in
// the adapters and apply the result to the cookie and the redirect.
import {
  afterSignIn,
  returnPath,
  sessionSeconds,
  testAccountEmail,
  type MeAnswer,
  type SignInStatus,
} from "./session";

export type SignInDeps = {
  /** The emulator's host:port on a developer machine, or undefined when sign-in isn't set up. */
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

/** The sign-in page with its status, keeping the forecast address to go back to. */
const page = (status: SignInStatus | null, back: string | null = null) => {
  const query = new URLSearchParams();
  if (status) query.set("status", status);
  if (back) query.set("next", back);
  const text = query.toString();
  return text ? `/sign-in?${text}` : "/sign-in";
};

/**
 * Signs the test Google account in on the emulator, then asks the API whether it is invited. Only
 * an invited, unexpired token is kept; anything else clears the session. After sign-in the browser
 * goes back to `next` when that is a forecast address on this site (returnPath), else to /sign-in.
 */
export async function signInFlow(
  emailInput: unknown,
  deps: SignInDeps,
  next: unknown = null,
): Promise<SignInResult> {
  const back = returnPath(next);
  const host = deps.emulatorHost?.trim();
  if (!host) return { session: null, location: page("failed", back) };
  const email = testAccountEmail(emailInput);
  if (!email) return { session: null, location: page("invalid-email", back) };

  const token = await deps.signInOnEmulator(email, host);
  if (!token) return { session: null, location: page("failed", back) };

  const answer = afterSignIn(await deps.getMe(token));
  const maxAge = sessionSeconds(token, deps.nowSeconds);
  if (!answer.keepSession) return { session: null, location: page(answer.status, back) };
  if (maxAge === 0) return { session: null, location: page("failed", back) };
  return { session: { token, maxAge }, location: back ?? page(null) };
}

/** Sign-out clears the session and says so. */
export function signOutResult(): SignInResult {
  return { session: null, location: page("signed-out") };
}

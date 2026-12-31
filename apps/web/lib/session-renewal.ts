// Keeping a person signed in (ADR-0223), apart from Next.js: the two session cookies, and the rule for
// renewing them. proxy.ts passes in the cookies and the call to Firebase, and applies the answer to
// the request and the response. It is not in app/sign-in/session.ts because browser code imports that.
import {
  SESSION_COOKIE,
  MAX_SESSION_SECONDS,
  sessionCookieOptions,
  sessionSeconds,
} from "../app/sign-in/session";

/**
 * The HttpOnly cookie that holds Firebase's refresh token, which proxy.ts trades for a new ID token
 * (ADR-0223). It is a long-lived credential: only proxy.ts reads it.
 */
export const REFRESH_COOKIE = "medi_refresh";

/**
 * How long the refresh cookie lasts without use: 30 days. It is set again only when the ID token is
 * renewed, up to an hour before the last use, so that hour is added.
 */
export const REFRESH_COOKIE_SECONDS = 30 * 24 * 60 * 60 + MAX_SESSION_SECONDS;

/**
 * Names the session's account (ADR-0334): a hash of the user's id, "none" without a session, or
 * RENEWAL_WAITING. proxy.ts sets it on every answer, and on the request for the sign-in page.
 */
export const ACCOUNT_HEADER = "x-medi-account";

/** There is no session, but its refresh cookie is there and Firebase didn't answer: it may go on. */
export const RENEWAL_WAITING = "unknown";

/** Longest refresh token kept or sent; Firebase's are a few hundred characters. */
export const MAX_REFRESH_TOKEN_LENGTH = 2048;

/** What Firebase gives at sign-in and at each renewal. */
export type FirebaseTokens = { idToken: string; refreshToken: string | null };

/** What Firebase said about a refresh token. Only `refused` is a verdict on the token itself. */
export type RenewalAnswer =
  { kind: "renewed"; tokens: FirebaseTokens } | { kind: "refused" } | { kind: "unavailable" };

/** A session to keep in the browser: the ID token, its cookie's life, and the refresh token. */
export type Session = { token: string; maxAge: number; refreshToken: string | null };

/** Renew when the ID token has less than this left, so it can't end while a page loads. */
export const RENEW_BEFORE_SECONDS = 5 * 60;

/**
 * Most renewal calls one web server process makes in a minute, for everyone together. Anyone can send
 * a made-up refresh cookie, so without a cap a flood of them becomes a flood of calls to Firebase.
 * It is far above what the people on the invite list need, each about once an hour per device.
 */
export const MAX_RENEWALS_PER_MINUTE = 300;

/** Counts renewal calls: true while this minute has one left. Logs once in a minute that runs out. */
export function renewalBudget(log: (message: string) => void): (nowSeconds: number) => boolean {
  let minute = -1;
  let asked = 0;
  return (nowSeconds) => {
    const current = Math.floor(nowSeconds / 60);
    if (current !== minute) {
      minute = current;
      asked = 0;
    }
    asked += 1;
    if (asked === MAX_RENEWALS_PER_MINUTE + 1) {
      log(`session renewal paused: ${MAX_RENEWALS_PER_MINUTE} calls this minute`);
    }
    return asked <= MAX_RENEWALS_PER_MINUTE;
  };
}

/**
 * The session to put in the cookies: a new one, null to clear both because Firebase refused the
 * refresh token, or undefined to leave them as they are. A slow or failing Firebase, or a minute
 * with no calls left, leaves them, so a session with minutes left goes on and the next request tries
 * again. It asks at most once.
 */
export async function renewedSession(
  cookies: { session: string | undefined; refresh: string | undefined },
  deps: {
    renew: (refreshToken: string) => Promise<RenewalAnswer>;
    mayRenew: (nowSeconds: number) => boolean;
    nowSeconds: number;
  },
): Promise<Session | null | undefined> {
  const { session, refresh } = cookies;
  if (!refresh || refresh.length > MAX_REFRESH_TOKEN_LENGTH) return undefined;
  if (session && sessionSeconds(session, deps.nowSeconds) > RENEW_BEFORE_SECONDS) return undefined;
  if (!deps.mayRenew(deps.nowSeconds)) return undefined;

  const answer = await deps.renew(refresh);
  if (answer.kind === "refused") return null;
  if (answer.kind === "unavailable") return undefined;
  const { idToken, refreshToken } = answer.tokens;
  const maxAge = sessionSeconds(idToken, deps.nowSeconds);
  return maxAge > 0 ? { token: idToken, maxAge, refreshToken } : undefined;
}

/**
 * Both session cookies, always set together so they can't belong to two accounts. No session, or no
 * refresh token, clears the cookie that would hold it. A cleared cookie also gets a past date:
 * Next.js drops a max age of 0 when a server action answers after proxy.ts cleared it.
 */
export function sessionCookies(session: Session | null, local: boolean) {
  const cookie = (name: string, value: string | null | undefined, maxAge: number) => ({
    name,
    value: value ?? "",
    options: value
      ? sessionCookieOptions(maxAge, local)
      : { ...sessionCookieOptions(0, local), expires: new Date(0) },
  });
  return [
    cookie(SESSION_COOKIE, session?.token, session?.maxAge ?? 0),
    cookie(REFRESH_COOKIE, session?.refreshToken, REFRESH_COOKIE_SECONDS),
  ];
}

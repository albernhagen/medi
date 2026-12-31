// What a browser remembers about the navigation's last item (MEDI-639): whether this account is the
// owner, so the server can keep room for the Admin item before GET /me answers. It grants nothing.
// For the server only: the sign-in and the navigation write and read it.
import { createHash } from "node:crypto";
import { NAV_SLOT_COOKIE } from "./nav-items";

const NAV_SLOT_SECONDS = 365 * 24 * 60 * 60;

/**
 * The cookie's value for the session token's account, the same after each sign-in: a hash of its
 * user ID, then 1 for the owner or 0 for anyone else. Null when the token can't be read. The token
 * isn't checked here: the value only decides whether an empty slot is drawn.
 */
export function navSlotMark(token: string | undefined, owner: boolean): string | null {
  const payload = token?.split(".")[1];
  if (!payload) return null;
  try {
    const claims = JSON.parse(Buffer.from(payload, "base64url").toString("utf8")) as {
      sub?: unknown;
    };
    if (typeof claims.sub !== "string" || !claims.sub) return null;
    const account = createHash("sha256").update(claims.sub).digest("base64url");
    return `${account}.${owner ? 1 : 0}`;
  } catch {
    return null;
  }
}

/** The cookie as the sign-in sets it. Not HttpOnly: the page's script reads and updates it. */
export function navSlotCookie(value: string, local: boolean) {
  return {
    name: NAV_SLOT_COOKIE,
    value,
    options: { sameSite: "lax" as const, secure: !local, path: "/", maxAge: NAV_SLOT_SECONDS },
  };
}

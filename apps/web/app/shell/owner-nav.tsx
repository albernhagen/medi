// The owner's Admin item in the main navigation (MEDI-639), decided on the Next.js server. It streams
// in after the other items, so no page waits for GET /me. It only shows the way: /admin runs its own
// check and the API refuses everyone else.
import { createHash } from "node:crypto";
import { cookies } from "next/headers";
import { Suspense, type ReactNode } from "react";
import { isOwner } from "../admin/load";
import { SESSION_COOKIE } from "../sign-in/session";
import { AdminNavItem } from "./nav";
import { NAV_SLOT_COOKIE } from "./nav-items";

/**
 * A mark for the session token's account, the same after each sign-in. The token isn't checked
 * here: the mark only decides whether an empty slot is drawn.
 */
function accountMark(token: string | undefined): string | null {
  const payload = token?.split(".")[1];
  if (!payload) return null;
  try {
    const claims = JSON.parse(Buffer.from(payload, "base64url").toString("utf8")) as {
      sub?: unknown;
    };
    if (typeof claims.sub !== "string" || !claims.sub) return null;
    return createHash("sha256").update(claims.sub).digest("base64url");
  } catch {
    return null;
  }
}

async function Answer({ mark, slot }: { mark: string | null; slot: ReactNode }) {
  return (await isOwner()) ? <AdminNavItem remember={mark} /> : slot;
}

/**
 * What goes after the navigation's last item on a signed-in page. In a browser that has shown Admin
 * to this account, its room is there from the first paint, so Forecast and Areas don't move when the
 * item arrives, and stays empty when the check fails.
 */
export async function ownerNavItem(): Promise<ReactNode> {
  const jar = await cookies();
  const mark = accountMark(jar.get(SESSION_COOKIE)?.value);
  const slot =
    mark && jar.get(NAV_SLOT_COOKIE)?.value === mark ? (
      <li className="nav-slot" aria-hidden="true" />
    ) : null;
  return (
    <Suspense fallback={slot}>
      <Answer mark={mark} slot={slot} />
    </Suspense>
  );
}

// The owner's Admin item in the main navigation (MEDI-639), decided on the Next.js server. It streams
// in after the other items, so no page waits for GET /me. It only shows the way: /admin runs its own
// check and the API refuses everyone else.
import { randomUUID } from "node:crypto";
import { cookies } from "next/headers";
import { Suspense, type ReactNode } from "react";
import { ownerAnswer } from "../admin/load";
import { SESSION_COOKIE } from "../sign-in/session";
import { AdminNavItem, NavSlot } from "./nav";
import { NAV_SLOT_COOKIE } from "./nav-items";
import { navSlotMark } from "./nav-slot";

async function Answer({ token, slot }: { token: string | undefined; slot: ReactNode }) {
  const owner = await ownerAnswer();
  if (owner) return <AdminNavItem remember={navSlotMark(token, true)} />;
  // Room already drawn stays on this page, so nothing moves; later pages have none.
  if (owner === false && slot) return <NavSlot remember={navSlotMark(token, false)} />;
  return slot;
}

/**
 * What goes after the navigation's last item on a signed-in page. Its room is there from the first
 * paint unless this browser knows the account isn't the owner, so Forecast and Areas don't move when
 * the item arrives. It stays empty when the check fails.
 */
export async function ownerNavItem(): Promise<ReactNode> {
  const jar = await cookies();
  const token = jar.get(SESSION_COOKIE)?.value;
  const notOwner = navSlotMark(token, false);
  const slot =
    notOwner && jar.get(NAV_SLOT_COOKIE)?.value !== notOwner ? <NavSlot remember={null} /> : null;
  return (
    // A new boundary on every render. A rename or Refresh renders the layout again in a transition,
    // and React holds a transition's whole update while a boundary already shown waits for data.
    <Suspense key={randomUUID()} fallback={slot}>
      <Answer token={token} slot={slot} />
    </Suspense>
  );
}

// Entry point for /invites, the address the invites page had before the Admin page (MEDI-606). It
// sends the owner to /admin. To anyone else it doesn't exist.
import type { Metadata } from "next";
import { redirect } from "next/navigation";
import { ADMIN_PATH } from "../admin/admin";
import { ownerCheck } from "../admin/load";
import { OwnerCheckFailed } from "../admin/owner-check-failed";

export const metadata: Metadata = { title: "Admin | Medi" };

export default async function InvitesPage() {
  if ((await ownerCheck()) === "unavailable") return <OwnerCheckFailed />;
  redirect(ADMIN_PATH);
}

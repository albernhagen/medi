// Entry point for /invites (MEDI-362, ADR-0149): the owner sees who may sign in, invites people and
// removes them. To anyone else the page doesn't exist.
import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { inviteAction, removeAction, resendAction } from "./actions";
import { InvitesView } from "./invites-view";
import { withInvites } from "./load";

export const metadata: Metadata = { title: "Invites | Medi" };

export default async function InvitesPage() {
  const result = await withInvites((api) => api.listInvites());
  if (!result.ok && result.failure === "not_owner") notFound();
  return (
    <InvitesView
      result={result}
      actions={{ invite: inviteAction, resend: resendAction, remove: removeAction }}
    />
  );
}

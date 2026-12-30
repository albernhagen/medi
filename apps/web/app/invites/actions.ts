"use server";
// Entry point: the invites page's three changes (MEDI-362). They run on the Next.js server, which
// passes the session's token to the API; the API refuses anyone but the owner. The list is read
// again after each one, because a change that got no answer may have happened.
import { revalidatePath } from "next/cache";
import {
  INVITES_PATH,
  invitePerson,
  removePerson,
  resendWelcome,
  type InviteOutcome,
} from "./invites";
import { withInvites } from "./load";

export async function inviteAction(email: string): Promise<InviteOutcome> {
  const outcome = await withInvites((api) => invitePerson(email, api));
  revalidatePath(INVITES_PATH);
  return outcome;
}

export async function resendAction(email: string): Promise<InviteOutcome> {
  const outcome = await withInvites((api) => resendWelcome(email, api));
  revalidatePath(INVITES_PATH);
  return outcome;
}

export async function removeAction(email: string): Promise<InviteOutcome> {
  const outcome = await withInvites((api) => removePerson(email, api));
  revalidatePath(INVITES_PATH);
  return outcome;
}

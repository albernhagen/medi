"use server";
// Entry point: the invite list's changes (MEDI-362, MEDI-607), pressed on /admin. They run on the
// Next.js server, which passes the session's token to the API; the API refuses anyone but the
// owner. The list is read again after each one, because a change that got no answer may have
// happened.
import { revalidatePath } from "next/cache";
import { ADMIN_PATH } from "../admin/admin";
import {
  invitePerson,
  removePerson,
  resendWelcome,
  setCaicReader,
  type InviteOutcome,
} from "./invites";
import { withInvites } from "./load";

export async function inviteAction(email: string): Promise<InviteOutcome> {
  const outcome = await withInvites((api) => invitePerson(email, api));
  revalidatePath(ADMIN_PATH);
  return outcome;
}

export async function resendAction(email: string): Promise<InviteOutcome> {
  const outcome = await withInvites((api) => resendWelcome(email, api));
  revalidatePath(ADMIN_PATH);
  return outcome;
}

export async function removeAction(email: string): Promise<InviteOutcome> {
  const outcome = await withInvites((api) => removePerson(email, api));
  revalidatePath(ADMIN_PATH);
  return outcome;
}

export async function turnCaicOnAction(email: string): Promise<InviteOutcome> {
  const outcome = await withInvites((api) => setCaicReader(email, true, api));
  revalidatePath(ADMIN_PATH);
  return outcome;
}

export async function turnCaicOffAction(email: string): Promise<InviteOutcome> {
  const outcome = await withInvites((api) => setCaicReader(email, false, api));
  revalidatePath(ADMIN_PATH);
  return outcome;
}

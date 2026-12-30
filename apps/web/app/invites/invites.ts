// The owner's invites page (MEDI-362, ADR-0149), apart from Next.js and the network: the port the
// API client implements and the sentence for each outcome. The API's routes and codes are in
// docs/features/invites.md.
import { testAccountEmail } from "../sign-in/session";

export const INVITES_PATH = "/invites";

/** The invited emails in alphabetical order, and the owner's own, which can't be removed. */
export type InvitesResult =
  | { ok: true; emails: string[]; owner: string }
  | { ok: false; failure: "not_owner" | "unavailable" };

/** What came of the welcome email. The invite stands whatever it is. */
export const WELCOMES = ["sent", "failed", "daily_limit", "off"] as const;
export type Welcome = (typeof WELCOMES)[number];

/**
 * Why a change didn't happen: the API's refusals, `unavailable` when it said the change failed, and
 * `unconfirmed` when no answer came back, so the change may have happened.
 */
export type InviteFailure =
  | "invalid_email"
  | "own_invite"
  | "invite_not_found"
  | "invite_limit"
  | "unavailable"
  | "unconfirmed";

export type InviteResult = { ok: true; welcome: Welcome } | { ok: false; failure: InviteFailure };
export type RemoveInviteResult = { ok: true } | { ok: false; failure: InviteFailure };

/** Port: the API's invite routes, which answer only the owner. */
export interface InvitesSource {
  listInvites(): Promise<InvitesResult>;
  invite(email: string): Promise<InviteResult>;
  sendWelcome(email: string): Promise<InviteResult>;
  removeInvite(email: string): Promise<RemoveInviteResult>;
}

/** What the page says after a change. */
export type InviteOutcome = { ok: boolean; message: string };

const FAILURES: Record<InviteFailure, string> = {
  invalid_email: "Enter an email address, such as friend@example.com.",
  own_invite: "You can't remove your own invite.",
  invite_not_found: "This person is no longer invited, so no email was sent.",
  invite_limit: "The list is full at 100 people. Remove someone first.",
  unavailable: "The change didn't go through. Try again in a few minutes.",
  unconfirmed:
    "Medi couldn't confirm the change. The list shows what is saved. Try again if it's wrong.",
};

const NOT_SENT: Record<Exclude<Welcome, "sent">, string> = {
  failed: "The welcome email wasn't sent. Press Send welcome again next to their address.",
  daily_limit:
    "The welcome email wasn't sent, because Medi reached its email limit for today. Send it again tomorrow.",
  off: "No welcome email was sent, because email isn't set up on this server.",
};

function failed(failure: InviteFailure): InviteOutcome {
  return { ok: false, message: FAILURES[failure] };
}

/** Invites the typed email and sends the welcome email. */
export async function invitePerson(typed: unknown, source: InvitesSource): Promise<InviteOutcome> {
  const email = testAccountEmail(typed);
  if (!email) return failed("invalid_email");
  const result = await source.invite(email);
  if (!result.ok) return failed(result.failure);
  return result.welcome === "sent"
    ? { ok: true, message: `Invited ${email} and sent them a welcome email.` }
    : { ok: true, message: `Invited ${email}. ${NOT_SENT[result.welcome]}` };
}

/** Sends the welcome email again to someone on the list. */
export async function resendWelcome(email: unknown, source: InvitesSource): Promise<InviteOutcome> {
  const to = testAccountEmail(email);
  if (!to) return failed("invalid_email");
  const result = await source.sendWelcome(to);
  if (!result.ok) return failed(result.failure);
  return result.welcome === "sent"
    ? { ok: true, message: `Sent ${to} the welcome email again.` }
    : { ok: false, message: NOT_SENT[result.welcome] };
}

/** Takes someone off the list. */
export async function removePerson(email: unknown, source: InvitesSource): Promise<InviteOutcome> {
  if (typeof email !== "string" || !email) return failed("invalid_email");
  const result = await source.removeInvite(email);
  if (!result.ok) return failed(result.failure);
  return { ok: true, message: `Removed ${email}. They lose access within a minute.` };
}

/** "1 person is invited." */
export function inviteCount(count: number): string {
  return count === 1 ? "1 person is invited." : `${count} people are invited.`;
}

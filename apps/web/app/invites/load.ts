// Entry point helper for the invite list on /admin. The API decides who the owner is on every call;
// nothing here grants access.
import { withOwnerApi } from "../admin/load";
import type { InvitesSource } from "./invites";

/** Runs one call with the session's token; a missing or refused session goes to sign-in. */
export function withInvites<T>(call: (api: InvitesSource) => Promise<T>): Promise<T> {
  return withOwnerApi("invites", call);
}

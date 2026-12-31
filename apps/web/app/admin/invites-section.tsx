// The Admin page's Invites section (MEDI-606): it reads the list itself, so it loads and fails
// apart from any other section.
import {
  inviteAction,
  removeAction,
  resendAction,
  turnCaicOffAction,
  turnCaicOnAction,
} from "../invites/actions";
import { InvitesView } from "../invites/invites-view";
import { withInvites } from "../invites/load";

export async function InvitesSection() {
  const result = await withInvites((api) => api.listInvites());
  return (
    <InvitesView
      result={result}
      actions={{
        invite: inviteAction,
        resend: resendAction,
        remove: removeAction,
        turnCaicOn: turnCaicOnAction,
        turnCaicOff: turnCaicOffAction,
      }}
    />
  );
}

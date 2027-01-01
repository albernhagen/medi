"use client";
// Allow and Cancel (MEDI-831). Allow posts the request to a server action, which answers with the client's
// address; it works without JavaScript too. A failed Allow says why. Cancel is a link to the client's own
// address. A request that has turned out to be invalid loses both.
import { useActionState } from "react";
import type { OAuthFailure, OAuthRequest } from "../../lib/oauth-client";
import { FailureMessage } from "./failure-message";

export type Approve = (before: OAuthFailure | null, form: FormData) => Promise<OAuthFailure | null>;

export function ConsentForm({
  request,
  cancel,
  approve,
}: {
  request: OAuthRequest;
  cancel: string;
  approve: Approve;
}) {
  const [failure, action, pending] = useActionState(approve, null);
  return (
    <form action={action} aria-busy={pending || undefined}>
      {failure && !pending ? <FailureMessage failure={failure} /> : null}
      {failure?.kind === "invalid" ? null : (
        <div className="connect-choice">
          {Object.entries(request).map(([name, value]) => (
            <input key={name} type="hidden" name={name} value={value} />
          ))}
          <button type="submit" disabled={pending}>
            {pending ? "Connecting…" : "Allow"}
          </button>
          <a className="button-quiet" href={cancel}>
            Cancel
          </a>
        </div>
      )}
    </form>
  );
}

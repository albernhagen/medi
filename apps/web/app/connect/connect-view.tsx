// The consent page's markup, apart from the session and the API so it renders in unit tests. What Claude
// may read and change is Andy's answer on MEDI-831, with the change accepted on MEDI-837: only the owner
// is told that Medi has an invite list, daily jobs and logs to read (MEDI-904).
import type { Consent, OAuthFailure, OAuthRequest } from "../../lib/oauth-client";
import { CONNECT_CLAUDE_PATH } from "../connect-claude/connect-claude";
import { cancelAddress, isThisComputer } from "./connect";
import { ConsentForm, type Approve } from "./consent-form";
import { FailureMessage } from "./failure-message";
import "./connect.css";

export function ConnectView({
  answer,
  email,
  owner,
  request,
  back,
  approve,
}: {
  /** What the API said about the request. Only a valid one has buttons. */
  answer: Consent | OAuthFailure;
  email: string;
  owner: boolean;
  request: OAuthRequest;
  /** This page's own address, to try again. */
  back: string;
  approve: Approve;
}) {
  if (answer.kind !== "valid") {
    return (
      <main className="connect">
        <h1>Connect Claude to Medi</h1>
        <FailureMessage failure={answer} />
        <p>
          {answer.kind === "invalid" ? (
            <a className="standalone-link" href={CONNECT_CLAUDE_PATH}>
              How to connect Claude
            </a>
          ) : (
            <a className="standalone-link" href={back}>
              Try again
            </a>
          )}
        </p>
      </main>
    );
  }
  const { clientName, redirectHost } = answer;
  return (
    <main className="connect">
      <h1>Connect Claude to Medi</h1>
      <p>Allow this only if you started it yourself in Claude.</p>
      <dl className="connect-facts">
        <dt>Your Medi account</dt>
        <dd>{email}</dd>
        <dt>Asking to connect</dt>
        <dd>{clientName}</dd>
        <dt>Your answer goes to</dt>
        <dd>{redirectHost}</dd>
      </dl>
      {isThisComputer(redirectHost) ? (
        <p className="connect-warning">
          <strong>Check this first:</strong> {redirectHost} is a program on this computer, not
          Claude&apos;s website. Press Cancel unless you just started connecting from an app here.
        </p>
      ) : null}
      <h2>Claude will be able to</h2>
      <ul>
        <li>
          Read what you see in Medi: your saved areas and alert choices, forecasts, snowpack,
          avalanche data and summaries
        </li>
        <li>Add a saved area</li>
        {owner ? <li>Read the state of Medi&apos;s daily jobs and caps, as the owner</li> : null}
        {owner ? <li>Read Medi&apos;s production logs, with emails hidden, as the owner</li> : null}
      </ul>
      <h2>Claude won&apos;t be able to</h2>
      <ul>
        <li>Rename or delete areas</li>
        <li>Change alerts</li>
        <li>See other people&apos;s areas</li>
        {owner ? <li>Read or change the invite list</li> : null}
      </ul>
      <ConsentForm request={request} cancel={cancelAddress(request)} approve={approve} />
    </main>
  );
}

"use client";
// The invite list's form and rows (MEDI-362), shown in the Admin page's Invites section. One change runs at a time. Remove asks in the row
// first, as deleting an area does. What each change came to shows in the status line above the
// list; a refused address shows under its field.
import { useEffect, useRef, useState, type FormEvent } from "react";
import { MAX_EMAIL_LENGTH } from "../sign-in/session";
import {
  inviteCount,
  lastUsedText,
  type InvitedPerson,
  type InviteOutcome,
  type InvitesResult,
} from "./invites";

/** The server actions, passed in so tests can fake them. */
export type InviteActions = {
  invite: (email: string) => Promise<InviteOutcome>;
  resend: (email: string) => Promise<InviteOutcome>;
  remove: (email: string) => Promise<InviteOutcome>;
};

const NO_ANSWER: InviteOutcome = {
  ok: false,
  message: "Medi couldn't confirm the change. Reload the page to see the list as it is now.",
};

type Busy = { what: keyof InviteActions; email: string };

function InviteRow({
  person,
  own,
  busy,
  confirming,
  onAsk,
  onCancel,
  onResend,
  onRemove,
}: {
  person: InvitedPerson;
  own: boolean;
  busy: Busy | null;
  confirming: boolean;
  onAsk: () => void;
  onCancel: () => void;
  onResend: () => void;
  onRemove: () => void;
}) {
  const { email } = person;
  const cancel = useRef<HTMLButtonElement>(null);
  const ask = useRef<HTMLButtonElement>(null);
  const wasConfirming = useRef(false);
  // Focus follows the row's buttons as they change: to Cancel when it asks, back to Remove after.
  useEffect(() => {
    if (confirming) cancel.current?.focus();
    else if (wasConfirming.current) ask.current?.focus();
    wasConfirming.current = confirming;
  }, [confirming]);

  const doing = (what: Busy["what"]) => busy?.what === what && busy.email === email;
  return (
    <li>
      <p className="invite-email">{email}</p>
      <p className="muted invite-used">{lastUsedText(person)}</p>
      {own ? (
        <p className="muted invite-own">This is you.</p>
      ) : confirming ? (
        <div
          className="area-confirm"
          role="group"
          aria-label={`Remove ${email}?`}
          onKeyDown={(event) => {
            if (event.key === "Escape" && !busy) onCancel();
          }}
        >
          <p>Remove {email}? They won&apos;t be able to sign in. Their saved areas are kept.</p>
          <div className="area-actions">
            <button type="button" disabled={busy !== null} onClick={onRemove}>
              {doing("remove") ? "Removing…" : "Remove"}
              <span className="visually-hidden"> {email}</span>
            </button>
            <button
              type="button"
              className="button-quiet"
              ref={cancel}
              disabled={busy !== null}
              onClick={onCancel}
            >
              Cancel<span className="visually-hidden"> removing {email}</span>
            </button>
          </div>
        </div>
      ) : (
        <div className="area-actions">
          <button
            type="button"
            className="button-quiet"
            disabled={busy !== null}
            onClick={onResend}
          >
            {doing("resend") ? "Sending…" : "Send welcome again"}
            <span className="visually-hidden"> to {email}</span>
          </button>
          <button
            type="button"
            className="button-quiet"
            ref={ask}
            disabled={busy !== null}
            onClick={onAsk}
          >
            Remove<span className="visually-hidden"> {email}</span>
          </button>
        </div>
      )}
    </li>
  );
}

export function InvitesView({
  result,
  actions,
}: {
  result: InvitesResult;
  actions: InviteActions;
}) {
  const [typed, setTyped] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState<Busy | null>(null);
  const [confirming, setConfirming] = useState<string | null>(null);
  const [removed, setRemoved] = useState<string | null>(null);
  const heading = useRef<HTMLHeadingElement>(null);

  // Once a removed person's row has gone, focus goes to the list's heading, not to the page's top.
  useEffect(() => {
    if (removed === null || (result.ok && result.people.some((p) => p.email === removed))) return;
    heading.current?.focus();
    setRemoved(null);
  }, [removed, result]);

  async function run(what: Busy["what"], email: string): Promise<InviteOutcome> {
    setBusy({ what, email });
    setError(null);
    setNotice("");
    // An action that threw (a dropped connection, say) is an answer that never came.
    const outcome = await actions[what](email).catch(() => NO_ANSWER);
    setBusy(null);
    return outcome;
  }

  async function invite(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    const outcome = await run("invite", typed);
    if (outcome.ok) {
      setTyped("");
      setNotice(outcome.message);
    } else {
      setError(outcome.message);
    }
  }

  async function remove(email: string) {
    const outcome = await run("remove", email);
    setConfirming(null);
    setNotice(outcome.message);
    if (outcome.ok) setRemoved(email);
  }

  return (
    <>
      <p className="muted">
        Only people on this list can sign in to Medi. Each new person gets a welcome email.
      </p>
      <form className="lookup" onSubmit={invite} noValidate aria-busy={busy?.what === "invite"}>
        <div className="field">
          <label htmlFor="invite-email">Their Google account&apos;s email</label>
          <input
            id="invite-email"
            type="email"
            inputMode="email"
            autoComplete="off"
            placeholder="friend@example.com"
            maxLength={MAX_EMAIL_LENGTH}
            value={typed}
            onChange={(event) => setTyped(event.target.value)}
            aria-invalid={error ? true : undefined}
            aria-describedby={error ? "invite-error" : undefined}
          />
          {error ? (
            <p id="invite-error" className="error" role="alert">
              {error}
            </p>
          ) : null}
        </div>
        <button type="submit" disabled={busy !== null}>
          {busy?.what === "invite" ? "Inviting…" : "Invite"}
        </button>
      </form>
      <h3 ref={heading} tabIndex={-1}>
        Invited
      </h3>
      <p className="area-notice" role="status">
        {notice}
      </p>
      {result.ok ? (
        <>
          <p className="muted">{inviteCount(result.people.length)} Days are in UTC.</p>
          <ul className="area-list" aria-label="Invited people">
            {result.people.map((person) => {
              const { email } = person;
              return (
                <InviteRow
                  key={email}
                  person={person}
                  own={email === result.owner}
                  busy={busy}
                  confirming={confirming === email}
                  onAsk={() => setConfirming(email)}
                  onCancel={() => setConfirming(null)}
                  onResend={async () => setNotice((await run("resend", email)).message)}
                  onRemove={() => remove(email)}
                />
              );
            })}
          </ul>
        </>
      ) : (
        <section className="state-message" role="alert">
          <p>The invite list didn&apos;t load. Reload the page in a few minutes.</p>
        </section>
      )}
    </>
  );
}

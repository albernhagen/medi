"use client";
// The invite list's form and rows (MEDI-362), shown in the Admin page's Invites section. One change runs at
// a time. Removing someone, and showing them what CAIC's readers see (MEDI-607), ask in the row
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
  turnCaicOn: (email: string) => Promise<InviteOutcome>;
  turnCaicOff: (email: string) => Promise<InviteOutcome>;
};

/** Everything the CAIC switch turns on for a person. */
const CAIC_SHOWS = "CAIC's full Regional Discussion and Colorado's reported avalanches";

const NO_ANSWER: InviteOutcome = {
  ok: false,
  message: "Medi couldn't confirm the change. Reload the page to see the list as it is now.",
};

type Busy = { what: keyof InviteActions; email: string };

/** What a row can ask about before it does it: the two that take something back or accept a risk. */
type Asking = { what: "remove" | "turnCaicOn"; email: string };

function InviteRow({
  person,
  own,
  busy,
  asking,
  onAsk,
  onCancel,
  onRun,
}: {
  person: InvitedPerson;
  own: boolean;
  busy: Busy | null;
  asking: Asking["what"] | null;
  onAsk: (what: Asking["what"]) => void;
  onCancel: () => void;
  onRun: (what: Exclude<Busy["what"], "invite">) => void;
}) {
  const { email, caic } = person;
  const cancel = useRef<HTMLButtonElement>(null);
  const askers = useRef<Partial<Record<Asking["what"], HTMLButtonElement | null>>>({});
  const asked = useRef<Asking["what"] | null>(null);
  // Focus follows the row's buttons as they change: to Cancel when it asks, back to the button that
  // asked after.
  useEffect(() => {
    if (asking) cancel.current?.focus();
    else if (asked.current) askers.current[asked.current]?.focus();
    asked.current = asking;
  }, [asking]);

  const doing = (what: Busy["what"]) => busy?.what === what && busy.email === email;
  const chosen = caic === "on" || caic === "over_limit";
  const question =
    asking === "remove"
      ? {
          title: `Remove ${email}?`,
          text: `Remove ${email}? They won't be able to sign in. Their saved areas are kept.`,
          yes: doing("remove") ? "Removing…" : "Remove",
          yesFor: ` ${email}`,
          cancelFor: ` removing ${email}`,
        }
      : {
          title: `Show ${CAIC_SHOWS} to ${email}?`,
          text: `CAIC's terms prohibit automated reading, so showing its full Regional Discussion and Colorado's reported avalanches to ${email} means accepting that risk for one more person.`,
          yes: doing("turnCaicOn") ? "Turning on…" : "Turn on",
          yesFor: ` ${CAIC_SHOWS} for ${email}`,
          cancelFor: ` turning on ${CAIC_SHOWS} for ${email}`,
        };
  return (
    <li>
      <p className="invite-email">{email}</p>
      <p className="muted invite-used">{lastUsedText(person)}</p>
      {asking ? (
        <div
          className="area-confirm"
          role="group"
          aria-label={question.title}
          onKeyDown={(event) => {
            if (event.key === "Escape" && !busy) onCancel();
          }}
        >
          <p>{question.text}</p>
          <div className="area-actions">
            <button type="button" disabled={busy !== null} onClick={() => onRun(asking)}>
              {question.yes}
              <span className="visually-hidden">{question.yesFor}</span>
            </button>
            <button
              type="button"
              className="button-quiet"
              ref={cancel}
              disabled={busy !== null}
              onClick={onCancel}
            >
              Cancel<span className="visually-hidden">{question.cancelFor}</span>
            </button>
          </div>
        </div>
      ) : (
        <>
          {caic === "setting" ? (
            <p className="muted invite-caic">
              {CAIC_SHOWS}: on. The server&apos;s settings decide this.
            </p>
          ) : caic ? (
            <div className="invite-caic">
              <button
                type="button"
                role="switch"
                aria-checked={chosen}
                className="button-quiet"
                ref={(node) => {
                  askers.current.turnCaicOn = node;
                }}
                disabled={busy !== null}
                onClick={() => (chosen ? onRun("turnCaicOff") : onAsk("turnCaicOn"))}
              >
                {CAIC_SHOWS}
                <span className="visually-hidden"> for {email}</span>
                <span aria-hidden="true">
                  {doing("turnCaicOff") ? ": turning off…" : chosen ? ": on" : ": off"}
                </span>
              </button>
              {caic === "over_limit" ? (
                <p className="muted">
                  They get only the link for now: 3 other people read it, which is the limit.
                </p>
              ) : null}
            </div>
          ) : null}
          {own ? (
            <p className="muted invite-own">This is you.</p>
          ) : (
            <div className="area-actions">
              <button
                type="button"
                className="button-quiet"
                disabled={busy !== null}
                onClick={() => onRun("resend")}
              >
                {doing("resend") ? "Sending…" : "Send welcome again"}
                <span className="visually-hidden"> to {email}</span>
              </button>
              <button
                type="button"
                className="button-quiet"
                ref={(node) => {
                  askers.current.remove = node;
                }}
                disabled={busy !== null}
                onClick={() => onAsk("remove")}
              >
                Remove<span className="visually-hidden"> {email}</span>
              </button>
            </div>
          )}
        </>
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
  const [asking, setAsking] = useState<Asking | null>(null);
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

  async function change(what: Exclude<Busy["what"], "invite">, email: string) {
    const outcome = await run(what, email);
    // Only the question this change answered closes; one open on another row stays, and so does focus.
    setAsking((open) => (open?.what === what && open.email === email ? null : open));
    setNotice(outcome.message);
    if (outcome.ok && what === "remove") setRemoved(email);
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
                  asking={asking?.email === email ? asking.what : null}
                  onAsk={(what) => setAsking({ what, email })}
                  onCancel={() => setAsking(null)}
                  onRun={(what) => change(what, email)}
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

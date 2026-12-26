// The sign-in page's markup, apart from cookies and actions so it renders in unit tests. It uses
// the shared form, field, button and state-message styles (design.md, Components and States).
import {
  DASHBOARD_PATH,
  returnName,
  STATUS_MESSAGES,
  type MeAnswer,
  type SignInStatus,
} from "./session";

type FormAction = string | ((formData: FormData) => void | Promise<void>);

const ALERTS: readonly SignInStatus[] = ["not-invited", "failed", "invalid-email"];

function StatusMessage({ status }: { status: SignInStatus }) {
  return (
    <section className="state-message" role={ALERTS.includes(status) ? "alert" : "status"}>
      <p>{STATUS_MESSAGES[status]}</p>
    </section>
  );
}

export function SignInView({
  me,
  status,
  emulator,
  signIn,
  signOut,
  next = null,
}: {
  me: MeAnswer;
  status: SignInStatus | null;
  /** Whether the server runs against the Auth emulator, the only sign-in set up so far. */
  emulator: boolean;
  signIn: FormAction;
  signOut: FormAction;
  /** The page to go back to after sign-in (session.ts returnPath), or null for the dashboard. */
  next?: string | null;
}) {
  if (me.kind === "signed-in") {
    return (
      <main className="sign-in">
        <h1>Signed in</h1>
        <p>
          You&apos;re signed in as <strong>{me.email}</strong>.
        </p>
        <p>
          {next && next.startsWith("/forecast?") ? (
            <a href={next}>Back to the forecast</a>
          ) : (
            <a href={next ?? DASHBOARD_PATH}>Go to your areas</a>
          )}
        </p>
        <form action={signOut} className="lookup">
          <button type="submit">Sign out</button>
        </form>
      </main>
    );
  }

  // A cookie the API no longer accepts reads as signed out; a not-invited one says why.
  const shown: SignInStatus | null =
    status ??
    (me.kind === "not-invited" ? "not-invited" : me.kind === "unavailable" ? "failed" : null);
  const invalid = shown === "invalid-email";

  return (
    <main className="sign-in">
      <h1>Sign in</h1>
      <p className="muted">
        {next
          ? `Sign in to see ${returnName(next)}. Medi is invite-only: use the Google account you were invited with.`
          : "Medi is invite-only. Sign in with the Google account you were invited with."}
      </p>
      {shown && !(invalid && emulator) && <StatusMessage status={shown} />}
      {emulator ? (
        <form action={signIn} className="lookup" noValidate>
          {next && <input type="hidden" name="next" value={next} />}
          <div className="field">
            <label htmlFor="email">Test Google account</label>
            <input
              id="email"
              name="email"
              type="email"
              inputMode="email"
              autoComplete="email"
              placeholder="friend@example.com"
              maxLength={254}
              aria-invalid={invalid ? true : undefined}
              aria-describedby={invalid ? "email-hint email-error" : "email-hint"}
            />
            <p id="email-hint" className="muted">
              This copy of Medi uses the local sign-in emulator: any email works, and no Google
              account is used.
            </p>
            {invalid && (
              <p id="email-error" className="error">
                {STATUS_MESSAGES["invalid-email"]}
              </p>
            )}
          </div>
          <button type="submit">Sign in with Google</button>
        </form>
      ) : (
        <section className="state-message">
          <p>Sign-in isn&apos;t set up on this server yet.</p>
        </section>
      )}
    </main>
  );
}

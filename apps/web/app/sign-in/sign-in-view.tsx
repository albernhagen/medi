// The sign-in page's markup, apart from cookies and actions so it renders in unit tests. It uses
// the shared form, field, button and state-message styles (design.md, Components and States).
import { LogoPlate } from "../brand/logo";
import { ForgetKeptPages } from "../shell/keep-page";
import { ReturnField } from "./return-field";
import {
  DASHBOARD_PATH,
  returnName,
  STATUS_MESSAGES,
  type MeAnswer,
  type SignInMode,
  type SignInStatus,
} from "./session";
import { SignOutForm } from "./sign-out-form";

type FormAction = string | ((formData: FormData) => void | Promise<void>);

const ALERTS: readonly SignInStatus[] = ["not-invited", "failed", "invalid-email", "google-failed"];

/** Where the Google button goes: the route that starts the code flow (google/route.ts). */
export const GOOGLE_START_PATH = "/sign-in/google";

function StatusMessage({ status }: { status: SignInStatus }) {
  return (
    <section className="state-message" role={ALERTS.includes(status) ? "alert" : "status"}>
      <p>{STATUS_MESSAGES[status]}</p>
    </section>
  );
}

export function SignInView({
  me,
  waiting = false,
  status,
  mode,
  signIn,
  signOut,
  next = null,
}: {
  me: MeAnswer;
  /** There is no session now, but the next request may renew it. */
  waiting?: boolean;
  status: SignInStatus | null;
  /** How this server signs people in (session.ts signInMode): the Auth emulator, Google, or not set up. */
  mode: SignInMode["kind"];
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
            <a href={next ?? DASHBOARD_PATH}>Go to {returnName(next ?? DASHBOARD_PATH)}</a>
          )}
        </p>
        <SignOutForm signOut={signOut} />
      </main>
    );
  }

  // A cookie the API no longer accepts reads as signed out; a not-invited one says why.
  const shown: SignInStatus | null =
    status ??
    (me.kind === "not-invited" ? "not-invited" : me.kind === "unavailable" ? "failed" : null);
  const invalid = shown === "invalid-email";

  return (
    <main className="sign-in sign-in-door">
      {/* An API or a renewal that didn't answer doesn't say the session has ended. */}
      {me.kind === "unavailable" || waiting ? null : <ForgetKeptPages />}
      <LogoPlate />
      <h1>Sign in</h1>
      <p className="muted">
        {next
          ? `Sign in to see ${returnName(next)}. Medi is invite-only: use the Google account you were invited with.`
          : "Medi is invite-only. Sign in with the Google account you were invited with."}
      </p>
      {shown && !(invalid && mode === "emulator") && <StatusMessage status={shown} />}
      {mode === "google" ? (
        <form action={GOOGLE_START_PATH} method="get" className="lookup">
          {next && <ReturnField next={next} />}
          <button type="submit">Sign in with Google</button>
        </form>
      ) : mode === "emulator" ? (
        <form action={signIn} className="lookup" noValidate>
          {next && <ReturnField next={next} />}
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

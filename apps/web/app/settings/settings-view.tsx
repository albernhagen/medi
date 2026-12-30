"use client";
// The settings page (MEDI-392): the full Medi logo switch, once the owner has uploaded it, and for
// the owner, the upload. One change runs at a time; what it came to shows in the status line.
import { useState, type FormEvent } from "react";
import type { LogoSettingsResult, SettingsOutcome } from "./logo-settings";

/** The server actions, passed in so tests can fake them. */
export type SettingsActions = {
  setFullLogo: (on: boolean) => Promise<SettingsOutcome>;
  upload: (form: FormData) => Promise<SettingsOutcome>;
};

const NO_ANSWER: SettingsOutcome = {
  ok: false,
  message: "Medi couldn't confirm the change. Reload the page to see what is saved.",
};

export function SettingsView({
  settings,
  owner,
  actions,
}: {
  settings: LogoSettingsResult;
  owner: boolean;
  actions: SettingsActions;
}) {
  const [fullLogo, setFullLogo] = useState(settings.ok && settings.fullLogo);
  const [busy, setBusy] = useState<"switch" | "upload" | null>(null);
  const [notice, setNotice] = useState("");

  async function run(what: "switch" | "upload", change: () => Promise<SettingsOutcome>) {
    setBusy(what);
    setNotice("");
    // An action that threw (a dropped connection, say) is an answer that never came.
    const outcome = await change().catch(() => NO_ANSWER);
    setBusy(null);
    setNotice(outcome.message);
    return outcome;
  }

  async function toggle(on: boolean) {
    if (busy) return;
    const outcome = await run("switch", () => actions.setFullLogo(on));
    if (outcome.ok) setFullLogo(on);
  }

  async function upload(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const form = event.currentTarget;
    const outcome = await run("upload", () => actions.upload(new FormData(form)));
    if (outcome.ok) form.reset();
  }

  return (
    <main className="areas">
      <h1>Settings</h1>
      <p className="area-notice" role="status">
        {notice}
      </p>
      {!settings.ok ? (
        <section className="state-message" role="alert">
          <p>Your settings didn&apos;t load. Reload the page in a few minutes.</p>
        </section>
      ) : settings.available ? (
        <div className="field settings-switch">
          <label>
            <input
              type="checkbox"
              checked={fullLogo}
              disabled={busy !== null}
              onChange={(event) => void toggle(event.target.checked)}
            />{" "}
            Show the full Medi logo
          </label>
          <p className="muted">It shows in the top bar on every device you sign in on.</p>
        </div>
      ) : null}
      {owner ? (
        <>
          <h2>Full logo artwork</h2>
          <p className="muted">
            Only you see this. Upload a PNG or SVG of 256 KB or less. It replaces the one stored
            now, and shows only for people who turn the full logo on.
          </p>
          <form className="lookup" onSubmit={upload} aria-busy={busy === "upload"}>
            <div className="field">
              <label htmlFor="logo-file">Logo file</label>
              <input id="logo-file" name="logo" type="file" accept="image/png,image/svg+xml" />
            </div>
            <button type="submit" disabled={busy !== null}>
              {busy === "upload" ? "Uploading…" : "Upload"}
            </button>
          </form>
        </>
      ) : null}
    </main>
  );
}

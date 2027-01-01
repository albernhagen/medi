"use client";
// Alerts, Rename and Delete on a saved area's forecast page, under its heading (MEDI-317). Alerts
// is a link to the Alerts page, open at this area (MEDI-585). Rename and Delete work as the Areas
// rows' do (MEDI-98): Rename turns into a field with Save and Cancel; Delete asks first, naming the
// area, with no browser confirm window; Escape cancels. Focus moves back to Rename after Save or
// Cancel, to Delete after a cancelled delete, and to Cancel when the confirm step opens.
// After a rename the page is read again once, in the action's answer, so the heading shows the new
// name. After a delete (or an area that was already gone) the browser goes to the Areas page, which
// announces it. A refused or unanswered rename keeps the typed name in the field with the reason;
// an unanswered delete stays on the page and says so.
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState, type FormEvent, type KeyboardEvent } from "react";
import { useOpenForm } from "../reload/open-forms";
import { alertsPath, DASHBOARD_PATH } from "../sign-in/session";
import {
  afterPageDelete,
  afterPageRename,
  checkName,
  NAME_MAX,
  renameMessage,
  type ApiArea,
  type RowOutcome,
} from "./areas";

/** The server actions the controls call, passed in from the server. */
export type AreaActions = {
  rename: (id: string, name: string) => Promise<RowOutcome>;
  remove: (id: string) => Promise<RowOutcome>;
};

/** An action that threw (a dropped connection, say) is an answer that never came. */
export async function attempt(call: () => Promise<RowOutcome>): Promise<RowOutcome> {
  try {
    return await call();
  } catch {
    return "unconfirmed";
  }
}

/** Where the forecast page leaves the sentence the Areas page announces after a delete. */
const NOTICE_KEY = "medi:areas-notice";

/** How long a left sentence stays good: long enough for a slow page change, no longer. */
export const NOTICE_MAX_AGE_MS = 30_000;

/**
 * Leaves a sentence for the Areas page to announce, with the time it was left. Storage may be off;
 * then nothing is said.
 */
export function leaveNotice(text: string, now: number = Date.now()): void {
  try {
    window.sessionStorage.setItem(NOTICE_KEY, JSON.stringify({ text, at: now }));
  } catch {
    // No storage: the Areas list still shows what is saved.
  }
}

/**
 * The sentence a forecast page left for the Areas page, once; "" when there is none. A sentence
 * older than NOTICE_MAX_AGE_MS is dropped unsaid: the move to the Areas page was interrupted (Back,
 * or a redirect to sign-in), and "Deleted X." much later would be out of place.
 */
export function takeNotice(now: number = Date.now()): string {
  try {
    const raw = window.sessionStorage.getItem(NOTICE_KEY);
    window.sessionStorage.removeItem(NOTICE_KEY);
    if (raw === null) return "";
    const left: unknown = JSON.parse(raw);
    if (typeof left !== "object" || left === null) return "";
    const { text, at } = left as { text?: unknown; at?: unknown };
    if (typeof text !== "string" || typeof at !== "number") return "";
    const age = now - at;
    return age >= 0 && age <= NOTICE_MAX_AGE_MS ? text : "";
  } catch {
    return "";
  }
}

type Mode = "view" | "edit" | "confirm";
type Focus = "rename" | "delete" | "input" | "cancel";

export function AreaControls({ area, actions }: { area: ApiArea; actions: AreaActions }) {
  const router = useRouter();
  const [mode, setMode] = useState<Mode>("view");
  const [draft, setDraft] = useState(area.name);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [focus, setFocus] = useState<Focus | null>(null);
  useOpenForm(mode === "edit");
  const targets = useRef<Record<Focus, HTMLElement | null>>({
    rename: null,
    delete: null,
    input: null,
    cancel: null,
  });
  const ref = (name: Focus) => (element: HTMLElement | null) => {
    targets.current[name] = element;
  };

  // Focus moves after the controls have drawn, since the target may not exist before.
  useEffect(() => {
    if (!focus) return;
    targets.current[focus]?.focus();
    setFocus(null);
  }, [focus, mode]);

  const name = area.name;
  const open = (next: Mode, to: Focus) => {
    setError(null);
    setMode(next);
    setFocus(to);
  };
  const close = (to: Focus) => {
    setDraft(name);
    open("view", to);
  };
  const onEscape = (event: KeyboardEvent) => {
    if (event.key !== "Escape" || busy) return;
    event.preventDefault();
    close(mode === "edit" ? "rename" : "delete");
  };
  const toAreas = (text: string) => {
    leaveNotice(text);
    router.push(DASHBOARD_PATH);
  };

  async function save(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    const next = checkName(draft);
    if (!next) {
      setError(renameMessage("refused", name, draft));
      setFocus("input");
      return;
    }
    setBusy(true);
    setError(null);
    setNotice("");
    const step = afterPageRename(await attempt(() => actions.rename(area.id, next)), name, next);
    setBusy(false);
    if (step.step === "stay") {
      setNotice(step.notice);
      setMode("view");
      setFocus("rename");
      // The page is not read again here: the action revalidates, so Next.js sends this page back
      // rendered with the new name in the heading, the title and the shell's header. Reading it
      // again as well would load every forecast request a second time (MEDI-487).
    } else if (step.step === "areas") {
      toAreas(step.notice);
    } else {
      // A refused or unconfirmed name stays in the field, with the reason.
      setError(step.message);
      setFocus("input");
    }
  }

  async function remove() {
    if (busy) return;
    setBusy(true);
    setNotice("");
    const step = afterPageDelete(await attempt(() => actions.remove(area.id)), name);
    if (step.step === "areas") {
      // Deleted, or already gone: the buttons stay disabled until the Areas page opens.
      toAreas(step.notice);
      return;
    }
    // No clear answer: the area may still be here. Stay on its Delete button, to try again.
    setBusy(false);
    setNotice(step.notice);
    setMode("view");
    setFocus("delete");
  }

  return (
    <div className="area-controls">
      {mode === "edit" ? (
        <form
          className="area-edit"
          onSubmit={save}
          onKeyDown={onEscape}
          noValidate
          aria-busy={busy || undefined}
        >
          <label htmlFor={`rename-${area.id}`}>New name for {name}</label>
          <input
            id={`rename-${area.id}`}
            ref={ref("input")}
            value={draft}
            onChange={(event) => setDraft(event.target.value)}
            maxLength={NAME_MAX}
            autoComplete="off"
            aria-invalid={error ? true : undefined}
            aria-describedby={error ? `rename-error-${area.id}` : undefined}
          />
          {error && (
            <p id={`rename-error-${area.id}`} className="error" role="alert">
              {error}
            </p>
          )}
          <div className="area-actions">
            <button type="submit" disabled={busy}>
              {busy ? "Saving…" : "Save"}
              <span className="visually-hidden"> new name for {name}</span>
            </button>
            <button
              type="button"
              className="button-quiet"
              disabled={busy}
              onClick={() => close("rename")}
            >
              Cancel<span className="visually-hidden"> renaming {name}</span>
            </button>
          </div>
        </form>
      ) : mode === "confirm" ? (
        <div
          className="area-confirm"
          role="group"
          aria-label={`Delete ${name}?`}
          onKeyDown={onEscape}
          aria-busy={busy || undefined}
        >
          <p>Delete {name}? Your notes on the models there go too. This can&apos;t be undone.</p>
          <div className="area-actions">
            <button type="button" disabled={busy} onClick={remove}>
              {busy ? "Deleting…" : "Delete"}
              <span className="visually-hidden"> {name}</span>
            </button>
            <button
              type="button"
              className="button-quiet"
              ref={ref("cancel")}
              disabled={busy}
              onClick={() => close("delete")}
            >
              Cancel<span className="visually-hidden"> deleting {name}</span>
            </button>
          </div>
        </div>
      ) : (
        <div className="area-actions">
          <a className="button-quiet" href={alertsPath(area.id)}>
            Alerts<span className="visually-hidden"> for {name}</span>
          </a>
          <button
            type="button"
            className="button-quiet"
            ref={ref("rename")}
            onClick={() => {
              setDraft(name);
              open("edit", "input");
            }}
          >
            Rename<span className="visually-hidden"> {name}</span>
          </button>
          <button
            type="button"
            className="button-quiet"
            ref={ref("delete")}
            onClick={() => open("confirm", "cancel")}
          >
            Delete<span className="visually-hidden"> {name}</span>
          </button>
        </div>
      )}
      <p className="area-notice" role="status">
        {notice}
      </p>
    </div>
  );
}

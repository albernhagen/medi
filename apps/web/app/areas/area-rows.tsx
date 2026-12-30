"use client";
// The saved areas' rows with Rename and Delete (MEDI-98). A row is a link to the forecast; the
// buttons sit beside it, never inside it. Rename turns the name into a field in the row; Delete asks
// in the row, naming the area (no browser confirm window). Everything works with the keyboard, and
// focus always moves somewhere on the list: the row's Rename button after Save or Cancel, the next
// row (or the "Areas" heading) after a delete. The outcome is announced in a status line. Each
// row's line of today's conditions (MEDI-135) comes in from the server, already rendered. A saved
// area's forecast page has the same Rename and Delete (area-controls.tsx, MEDI-317); a delete there
// comes back here, and the status line announces it.
import {
  useEffect,
  useRef,
  useState,
  type FormEvent,
  type KeyboardEvent,
  type ReactNode,
} from "react";
import {
  areaCoordinates,
  areaForecastPath,
  checkName,
  deleteMessage,
  NAME_MAX,
  renameMessage,
  type ApiArea,
} from "./areas";
import { attempt, takeNotice, type AreaActions } from "./area-controls";

/** The server actions the rows call, passed in so tests can fake them. */
export type RowActions = AreaActions;

/** The id of the page's "Areas" heading: where focus goes when no row is left. */
export const HEADING_ID = "areas-heading";

type Mode = "view" | "edit" | "confirm";
type Focus = "rename" | "delete" | "input" | "cancel";

/**
 * Ask before the server action: the refreshed list may drop the row before the action answers, and
 * a dropped row has no neighbours. Where focus goes when this row is gone: the next row's Rename, else the previous one's, else the
 * heading.
 */
function afterRow(row: HTMLElement | null): HTMLElement | null {
  for (const sibling of [row?.nextElementSibling, row?.previousElementSibling]) {
    const target =
      sibling?.querySelector<HTMLElement>("[data-rename]") ??
      sibling?.querySelector<HTMLElement>("a");
    if (target) return target;
  }
  return document.getElementById(HEADING_ID);
}

function AreaRow({
  area,
  actions,
  onNotice,
  glance,
}: {
  area: ApiArea;
  actions: RowActions;
  onNotice: (text: string) => void;
  glance?: ReactNode;
}) {
  const [mode, setMode] = useState<Mode>("view");
  const [draft, setDraft] = useState(area.name);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [focus, setFocus] = useState<Focus | null>(null);
  const row = useRef<HTMLLIElement>(null);
  const targets = useRef<Record<Focus, HTMLElement | null>>({
    rename: null,
    delete: null,
    input: null,
    cancel: null,
  });
  const ref = (name: Focus) => (element: HTMLElement | null) => {
    targets.current[name] = element;
  };

  // Focus moves after the row has drawn its new controls, which may not exist before.
  useEffect(() => {
    if (!focus) return;
    targets.current[focus]?.focus();
    setFocus(null);
  }, [focus, mode]);

  const open = (next: Mode, to: Focus) => {
    setError(null);
    setMode(next);
    setFocus(to);
  };
  const close = (to: Focus) => {
    setDraft(area.name);
    open("view", to);
  };
  const onEscape = (event: KeyboardEvent) => {
    if (event.key !== "Escape" || busy) return;
    event.preventDefault();
    close(mode === "edit" ? "rename" : "delete");
  };

  async function save(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    const name = checkName(draft);
    if (!name) {
      setError(renameMessage("refused", area.name, draft));
      setFocus("input");
      return;
    }
    setBusy(true);
    setError(null);
    const next = afterRow(row.current);
    const outcome = await attempt(() => actions.rename(area.id, name));
    setBusy(false);
    if (outcome === "done") {
      onNotice(renameMessage(outcome, area.name, name));
      setMode("view");
      setFocus("rename");
    } else if (outcome === "gone") {
      // The refreshed list no longer has this row.
      onNotice(renameMessage(outcome, area.name, name));
      next?.focus();
    } else {
      // A refused or unconfirmed name stays in the field, with the reason.
      setError(renameMessage(outcome, area.name, name));
      setFocus("input");
    }
  }

  async function remove() {
    if (busy) return;
    setBusy(true);
    const next = afterRow(row.current);
    const outcome = await attempt(() => actions.remove(area.id));
    setBusy(false);
    onNotice(deleteMessage(outcome, area.name));
    setMode("view");
    // Without a clear answer the row may still be here: stay on it, to try again.
    if (outcome === "unconfirmed" && row.current?.isConnected) setFocus("delete");
    else next?.focus();
  }

  const name = area.name;
  return (
    <li ref={row}>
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
      ) : (
        <>
          <a className="area-row" href={areaForecastPath(area)}>
            <span className="area-name">{name}</span>
            {area.placeName ? <span className="muted">{area.placeName}</span> : null}
            <span className="muted">{areaCoordinates(area)}</span>
            {glance}
          </a>
          {mode === "confirm" ? (
            <div
              className="area-confirm"
              role="group"
              aria-label={`Delete ${name}?`}
              onKeyDown={onEscape}
              aria-busy={busy || undefined}
            >
              <p>Delete {name}? This can&apos;t be undone.</p>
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
              <button
                type="button"
                className="button-quiet"
                data-rename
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
        </>
      )}
    </li>
  );
}

/**
 * One row per area, or `children` when there is none, with a status line under it that says what a
 * rename or delete did. The status line stays when the last row goes, so that delete is announced.
 * `glances` holds each area's line of today's conditions by area id, rendered on the server
 * (MEDI-135); a row without one shows none.
 */
export function AreaRows({
  areas,
  actions,
  glances = {},
  children,
}: {
  areas: readonly ApiArea[];
  actions: RowActions;
  glances?: Readonly<Record<string, ReactNode>> | undefined;
  children?: ReactNode;
}) {
  const [notice, setNotice] = useState("");
  // A delete from an area's forecast page (MEDI-317) is announced here, after the page opens.
  useEffect(() => {
    const left = takeNotice();
    if (left) setNotice(left);
  }, []);
  return (
    <>
      {areas.length === 0 ? (
        children
      ) : (
        <ul className="area-list" aria-label="Your areas">
          {areas.map((area) => (
            <AreaRow
              key={area.id}
              area={area}
              actions={actions}
              onNotice={setNotice}
              glance={glances[area.id]}
            />
          ))}
        </ul>
      )}
      <p className="area-notice" role="status">
        {notice}
      </p>
    </>
  );
}

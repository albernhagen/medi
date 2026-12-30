"use client";
// "Edit elevations" beside the forecast header's elevation switch (MEDI-350): up to three
// elevations, each a label and feet. The first is the place's own: its label can change, its feet
// can't. Save sends the whole list through a server action (the browser never calls the API,
// ADR-0032); the action revalidates, so the page comes back with the new switch. Escape or Cancel
// closes the editor without saving, and focus goes back to the button.
import { useEffect, useRef, useState, type FormEvent, type KeyboardEvent } from "react";
import type { ApiArea } from "./areas";
import {
  editorRows,
  ELEVATION_LABEL_MAX,
  ELEVATION_MESSAGES,
  feetText,
  MAX_ELEVATION_FEET,
  MAX_ELEVATION_OFFSET_FEET,
  MAX_ELEVATIONS,
  type ElevationRow,
  type ElevationsOutcome,
} from "./elevations";

/** The server action the editor calls, passed in from the server. */
export type SaveElevations = (
  id: string,
  rows: ElevationRow[],
  ownFeet: number,
) => Promise<ElevationsOutcome>;

/** A new row's suggested feet: 1,500 ft above the place, the API's own suggestion, when in range. */
export function suggestedFeet(ownFeet: number): string {
  const up = Math.round(ownFeet) + 1500;
  return up <= MAX_ELEVATION_FEET ? String(up) : "";
}

/** An action that threw (a dropped connection, say) is an answer that never came. */
async function attempt(call: () => Promise<ElevationsOutcome>): Promise<ElevationsOutcome> {
  try {
    return await call();
  } catch {
    return { status: "failed", message: ELEVATION_MESSAGES.unavailable };
  }
}

export function ElevationsEditor({
  area,
  ownFeet,
  save,
}: {
  area: ApiArea;
  ownFeet: number;
  save: SaveElevations;
}) {
  const [open, setOpen] = useState(false);
  const [rows, setRows] = useState<ElevationRow[]>(() => editorRows(area));
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [focus, setFocus] = useState<"button" | "first" | null>(null);
  const button = useRef<HTMLButtonElement | null>(null);
  const first = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    if (focus === "button") button.current?.focus();
    if (focus === "first") first.current?.focus();
    if (focus) setFocus(null);
  }, [focus, open]);

  const id = (part: string, i: number) => `elevation-${part}-${area.id}-${i}`;
  const close = () => {
    setOpen(false);
    setError(null);
    setFocus("button");
  };
  const onEscape = (event: KeyboardEvent) => {
    if (event.key !== "Escape" || busy) return;
    event.preventDefault();
    close();
  };
  const change = (i: number, part: keyof ElevationRow, value: string) =>
    setRows((before) => before.map((row, j) => (j === i ? { ...row, [part]: value } : row)));

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    setBusy(true);
    setError(null);
    setNotice("");
    const outcome = await attempt(() => save(area.id, rows, ownFeet));
    setBusy(false);
    if (outcome.status === "saved") {
      setOpen(false);
      setNotice("Saved the elevations.");
      setFocus("button");
    } else if (outcome.status === "gone") {
      setError("This area was deleted, so its elevations weren't saved.");
    } else {
      setError(outcome.message);
    }
  }

  return (
    <div className="elevations-edit">
      {open ? (
        <form
          className="area-edit elevations-form"
          onSubmit={submit}
          onKeyDown={onEscape}
          noValidate
          aria-busy={busy || undefined}
          aria-labelledby={`elevations-heading-${area.id}`}
        >
          <p id={`elevations-heading-${area.id}`} className="elevations-heading">
            Elevations for {area.name}
          </p>
          <p className="note quiet">
            Up to {MAX_ELEVATIONS}, each within {MAX_ELEVATION_OFFSET_FEET.toLocaleString("en-US")}{" "}
            ft of the place&apos;s own. The first is the place&apos;s own elevation.
          </p>
          {rows.map((row, i) => (
            <fieldset key={i} className="elevation-row">
              <legend className="visually-hidden">Elevation {i + 1}</legend>
              <div className="elevation-field">
                <label htmlFor={id("label", i)}>Label</label>
                <input
                  id={id("label", i)}
                  ref={i === 0 ? first : undefined}
                  value={row.label}
                  onChange={(event) => change(i, "label", event.target.value)}
                  maxLength={ELEVATION_LABEL_MAX}
                  autoComplete="off"
                  aria-invalid={error ? true : undefined}
                />
              </div>
              <div className="elevation-field elevation-field-feet">
                <label htmlFor={id("feet", i)}>Feet</label>
                {i === 0 ? (
                  <output id={id("feet", i)} className="elevation-own">
                    {feetText(ownFeet)}
                  </output>
                ) : (
                  <input
                    id={id("feet", i)}
                    value={row.feet}
                    onChange={(event) => change(i, "feet", event.target.value)}
                    inputMode="numeric"
                    maxLength={6}
                    autoComplete="off"
                    aria-invalid={error ? true : undefined}
                  />
                )}
              </div>
              {i > 0 ? (
                <button
                  type="button"
                  className="button-quiet elevation-remove"
                  disabled={busy}
                  onClick={() => setRows((before) => before.filter((_, j) => j !== i))}
                >
                  Remove<span className="visually-hidden"> elevation {i + 1}</span>
                </button>
              ) : null}
            </fieldset>
          ))}
          {error ? (
            <p className="error" role="alert">
              {error}
            </p>
          ) : null}
          <div className="area-actions">
            {rows.length < MAX_ELEVATIONS ? (
              <button
                type="button"
                className="button-quiet"
                disabled={busy}
                onClick={() =>
                  setRows((before) => [...before, { label: "", feet: suggestedFeet(ownFeet) }])
                }
              >
                Add an elevation
              </button>
            ) : null}
            <button type="submit" disabled={busy}>
              {busy ? "Saving…" : "Save"}
              <span className="visually-hidden"> elevations for {area.name}</span>
            </button>
            <button type="button" className="button-quiet" disabled={busy} onClick={close}>
              Cancel<span className="visually-hidden"> editing elevations</span>
            </button>
          </div>
        </form>
      ) : (
        <button
          type="button"
          className="button-quiet"
          ref={button}
          onClick={() => {
            setRows(editorRows(area));
            setNotice("");
            setOpen(true);
            setFocus("first");
          }}
        >
          Edit elevations<span className="visually-hidden"> for {area.name}</span>
        </button>
      )}
      <p className="area-notice" role="status">
        {notice}
      </p>
    </div>
  );
}

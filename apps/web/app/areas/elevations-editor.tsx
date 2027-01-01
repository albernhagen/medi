"use client";
// "Edit elevations" beside the forecast header's elevation switch (MEDI-350): up to three
// elevations, each a label and feet. The first is the place's own: its label can change, its feet
// can't. Save sends the whole list through a server action (the browser never calls the API,
// ADR-0032); the action revalidates, so the page comes back with the new switch. Escape or Cancel
// closes the editor without saving, and focus goes back to the button. In metric the fields take metres,
// and what is saved is still feet (MEDI-899).
import { useEffect, useRef, useState, type FormEvent, type KeyboardEvent, type Ref } from "react";
import { useUnits } from "../../components/account-units";
import { Measure } from "../../components/measure";
import type { UnitSystem } from "../../lib/units";
import { useOpenForm } from "../reload/open-forms";
import type { ApiArea } from "./areas";
import {
  editorRow,
  editorRows,
  ELEVATION_LABEL_MAX,
  ELEVATION_MESSAGES,
  feetText,
  MAX_ELEVATIONS,
  offsetLimitText,
  rowsInFeet,
  suggestedFeet,
  type EditorRow,
  type ElevationRow,
  type ElevationsOutcome,
} from "./elevations";

/** The server action the editor calls, passed in from the server. */
export type SaveElevations = (
  id: string,
  rows: ElevationRow[],
  ownFeet: number,
  units: UnitSystem,
) => Promise<ElevationsOutcome>;

/** An action that threw (a dropped connection, say) is an answer that never came. */
async function attempt(call: () => Promise<ElevationsOutcome>): Promise<ElevationsOutcome> {
  try {
    return await call();
  } catch {
    return { status: "failed", message: ELEVATION_MESSAGES.unavailable };
  }
}

/** A label and a height field for each elevation, the place's own first: its height is fixed. */
export function ElevationRows({
  id,
  rows,
  ownFeet,
  busy,
  invalid,
  first,
  units,
  onChange,
}: {
  /** Makes the fields' ids this form's own. */
  id: string;
  rows: readonly EditorRow[];
  ownFeet: number;
  busy: boolean;
  invalid: boolean;
  /** The first label, for a form that puts focus on it. */
  first?: Ref<HTMLInputElement>;
  /** What the heights are typed in. */
  units: UnitSystem;
  onChange: (rows: EditorRow[]) => void;
}) {
  const fieldId = (part: string, i: number) => `elevation-${part}-${id}-${i}`;
  const change = (i: number, part: "label" | "height", value: string) =>
    onChange(rows.map((row, j) => (j === i ? { ...row, [part]: value } : row)));
  return rows.map((row, i) => (
    <fieldset key={i} className="elevation-row">
      <legend className="visually-hidden">Elevation {i + 1}</legend>
      <div className="elevation-field">
        <label htmlFor={fieldId("label", i)}>Label</label>
        <input
          id={fieldId("label", i)}
          ref={i === 0 ? first : undefined}
          value={row.label}
          onChange={(event) => change(i, "label", event.target.value)}
          maxLength={ELEVATION_LABEL_MAX}
          autoComplete="off"
          aria-invalid={invalid ? true : undefined}
        />
      </div>
      <div className="elevation-field elevation-field-feet">
        <label htmlFor={fieldId("feet", i)}>{units === "metric" ? "Metres" : "Feet"}</label>
        {i === 0 ? (
          <output id={fieldId("feet", i)} className="elevation-own">
            <Measure text={feetText(ownFeet, units)} />
          </output>
        ) : (
          <input
            id={fieldId("feet", i)}
            value={row.height}
            onChange={(event) => change(i, "height", event.target.value)}
            inputMode="numeric"
            maxLength={6}
            autoComplete="off"
            aria-invalid={invalid ? true : undefined}
          />
        )}
      </div>
      {i > 0 ? (
        <button
          type="button"
          className="button-quiet elevation-remove"
          disabled={busy}
          onClick={() => onChange(rows.filter((_, j) => j !== i))}
        >
          Remove<span className="visually-hidden"> elevation {i + 1}</span>
        </button>
      ) : null}
    </fieldset>
  ));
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
  const accountReads = useUnits();
  // Kept from when the form opened: another view of the page can load with the units unread, and metres
  // already typed must not be saved as feet.
  const [units, setUnits] = useState(accountReads);
  const [open, setOpen] = useState(false);
  const [rows, setRows] = useState<EditorRow[]>(() => editorRows(area, units));
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [focus, setFocus] = useState<"button" | "first" | null>(null);
  const button = useRef<HTMLButtonElement | null>(null);
  const first = useRef<HTMLInputElement | null>(null);
  useOpenForm(open);

  useEffect(() => {
    if (focus === "button") button.current?.focus();
    if (focus === "first") first.current?.focus();
    if (focus) setFocus(null);
  }, [focus, open]);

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

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    setBusy(true);
    setError(null);
    setNotice("");
    const outcome = await attempt(() => save(area.id, rowsInFeet(rows, units), ownFeet, units));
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
            Up to {MAX_ELEVATIONS}, each within <Measure text={offsetLimitText(units)} /> of the
            place&apos;s own. The first is the place&apos;s own elevation.
          </p>
          <ElevationRows
            id={area.id}
            rows={rows}
            ownFeet={ownFeet}
            busy={busy}
            invalid={error !== null}
            first={first}
            units={units}
            onChange={setRows}
          />
          {error ? (
            <p className="error" role="alert">
              <Measure text={error} />
            </p>
          ) : null}
          <div className="area-actions">
            {rows.length < MAX_ELEVATIONS ? (
              <button
                type="button"
                className="button-quiet"
                disabled={busy}
                onClick={() =>
                  setRows((before) => [...before, editorRow("", suggestedFeet(ownFeet), units)])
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
            setUnits(accountReads);
            setRows(editorRows(area, accountReads));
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

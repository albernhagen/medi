"use client";
// The list of notes and the form that adds one (MEDI-429). An area with no notes has the form open; one
// with notes has a button that opens it. Cancel closes it, and so does Escape while no words are typed. A
// save that fails keeps what was typed, with the reason. Delete asks first. A note's text is only ever drawn as text.
import { useEffect, useState, type FormEvent, type KeyboardEvent, type ReactNode } from "react";
import { useOpenForm } from "../reload/open-forms";
import {
  dayIn,
  NOTE_MAX,
  NOTE_UNCONFIRMED,
  noteDate,
  noteLength,
  noteProblem,
  withNote,
  type AddNoteOutcome,
  type DeleteNoteOutcome,
  type ModelNote,
  type ModelNotes,
  type NoteDraft,
  type NoteField,
  type NoteProblem,
} from "./model-notes";

const HEADING_ID = "model-notes-heading";
const ADD_ID = "model-note-add";
const ERROR_ID = "model-note-error";
const COUNT_ID = "model-note-count";
const fieldId = (field: NoteField) => `model-note-${field}`;
const deleteId = (id: string) => `model-note-delete-${id}`;
const cancelId = (id: string) => `model-note-keep-${id}`;

export function ModelNotesFrame({ children }: { children: ReactNode }) {
  return (
    <section id="model-notes" className="model-notes" aria-labelledby={HEADING_ID}>
      <h2 id={HEADING_ID} tabIndex={-1}>
        Your notes on the models
      </h2>
      {children}
    </section>
  );
}

/**
 * The notes after a save or a delete, by the answer the server sent. After Back, Next.js shows that same
 * answer again without asking the server, so a list that started from it would bring a deleted note back.
 * A page loaded again sends a new answer, which starts afresh. alerts-session.ts does the same.
 */
const changed = new WeakMap<ModelNotes, readonly ModelNote[]>();

/** An action that threw (a dropped connection, say) is an answer that never came. */
async function attempt<T>(call: () => Promise<T>, unconfirmed: T): Promise<T> {
  try {
    return await call();
  } catch {
    return unconfirmed;
  }
}

/** Moves the focus once what it goes to has been drawn. */
function useFocus() {
  const [target, setTarget] = useState<string | null>(null);
  useEffect(() => {
    if (!target) return;
    document.getElementById(target)?.focus();
    setTarget(null);
  }, [target]);
  return setTarget;
}

interface Typed extends Omit<NoteDraft, "date"> {
  /** Null until the person picks a date: the form then shows today. */
  date: string | null;
}
const EMPTY: Typed = { model: "", date: null, text: "" };

export function ModelNotesView({
  answer,
  today: todayThen,
  add,
  remove,
}: {
  answer: ModelNotes;
  /** The day it was at the area when the page loaded. */
  today: string;
  add: (draft: NoteDraft) => Promise<AddNoteOutcome>;
  remove: (noteId: string) => Promise<DeleteNoteOutcome>;
}) {
  const [, redraw] = useState(0);
  const notes = changed.get(answer) ?? answer.notes;
  const show = (change: (notes: readonly ModelNote[]) => ModelNote[]) => {
    changed.set(answer, change(changed.get(answer) ?? answer.notes));
    redraw((n) => n + 1);
  };
  const [today, setToday] = useState(todayThen);
  const [opened, setOpened] = useState(false);
  const [typed, setTyped] = useState<Typed>(EMPTY);
  const [problem, setProblem] = useState<NoteProblem | null>(null);
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  /** The note whose Delete was pressed. */
  const [asking, setAsking] = useState<string | null>(null);
  const focusOn = useFocus();
  // The form of an area with no notes is always there, so only typed words hold a refresh back.
  useOpenForm(typed.text.trim() !== "" || asking !== null);

  const draft: NoteDraft = { ...typed, date: typed.date ?? today };
  /** A page left open past midnight moves on to the new day. */
  const readDay = () => setToday(dayIn(answer.timeZone, new Date()));
  const type = (part: Partial<Typed>) => {
    readDay();
    setTyped((before) => ({ ...before, ...part }));
    // The reason goes once its field is changed.
    setProblem((before) => (before?.field && before.field in part ? null : before));
  };

  const close = () => {
    setOpened(false);
    setTyped(EMPTY);
    setProblem(null);
    focusOn(ADD_ID);
  };

  async function save(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    setNotice("");
    const wrong = noteProblem(draft, dayIn(answer.timeZone, new Date()));
    if (!wrong) {
      setBusy(true);
      setProblem(null);
      const outcome = await attempt(() => add(draft), NOTE_UNCONFIRMED.add);
      setBusy(false);
      if (outcome.status === "saved") {
        show((list) => withNote(list, outcome.note));
        setNotice("Saved the note.");
        close();
        return;
      }
      setProblem(outcome);
      if (outcome.field) focusOn(fieldId(outcome.field));
      return;
    }
    setProblem(wrong);
    focusOn(fieldId(wrong.field!));
  }

  async function removeNote(id: string) {
    if (busy) return;
    setBusy(true);
    setNotice("");
    const outcome = await attempt(() => remove(id), NOTE_UNCONFIRMED.delete);
    setBusy(false);
    setAsking(null);
    if (outcome.status === "deleted") {
      show((list) => list.filter((note) => note.id !== id));
      setNotice("Deleted the note.");
      focusOn(HEADING_ID);
    } else {
      setNotice(outcome.message);
      focusOn(deleteId(id));
    }
  }

  const marks = (field: NoteField, also = "") => {
    const wrong = problem?.field === field;
    return {
      id: fieldId(field),
      "aria-invalid": wrong ? true : undefined,
      "aria-describedby": [also, wrong ? ERROR_ID : ""].filter(Boolean).join(" ") || undefined,
    };
  };
  const empty = notes.length === 0;
  const form = (
    <form
      className="model-note-form"
      onSubmit={save}
      onKeyDown={(event) => {
        // Typed words are only thrown away by Cancel.
        if (event.key !== "Escape" || busy || empty || typed.text.trim() !== "") return;
        event.preventDefault();
        close();
      }}
      noValidate
      aria-label="Add a note"
      aria-busy={busy || undefined}
    >
      <div className="model-note-fields">
        <div>
          <label htmlFor={fieldId("date")}>Date</label>
          <input
            {...marks("date")}
            type="date"
            value={draft.date}
            max={today}
            onChange={(event) => type({ date: event.target.value })}
          />
        </div>
        <div>
          <label htmlFor={fieldId("model")}>Model</label>
          <select
            {...marks("model")}
            value={draft.model}
            onChange={(event) => type({ model: event.target.value })}
          >
            <option value="">Choose a model</option>
            {answer.models.map(({ id, name }) => (
              <option key={id} value={id}>
                {name}
              </option>
            ))}
          </select>
        </div>
      </div>
      <div>
        <label htmlFor={fieldId("text")}>Note</label>
        <textarea
          {...marks("text", COUNT_ID)}
          rows={3}
          value={draft.text}
          onChange={(event) => type({ text: event.target.value })}
        />
        <p id={COUNT_ID} className="note quiet">
          {noteLength(draft.text)} of {NOTE_MAX} characters
        </p>
      </div>
      {problem ? (
        <p id={ERROR_ID} className="error" role="alert">
          {problem.message}
        </p>
      ) : null}
      <div className="area-actions">
        <button type="submit" disabled={busy}>
          {busy && asking === null ? "Saving…" : "Save note"}
        </button>
        {empty ? null : (
          <button type="button" className="button-quiet" disabled={busy} onClick={close}>
            Cancel
          </button>
        )}
      </div>
    </form>
  );

  return (
    <ModelNotesFrame>
      <p className="note quiet">
        How a model has done here, in your own words. Only you see these, and they don&apos;t change
        the forecast.
      </p>
      {empty ? <p>You have no notes for this area yet.</p> : null}
      {empty || opened ? (
        form
      ) : (
        <div className="area-actions">
          <button
            type="button"
            id={ADD_ID}
            className="button-quiet"
            onClick={() => {
              readDay();
              setNotice("");
              setOpened(true);
              focusOn(fieldId("date"));
            }}
          >
            Add a note
          </button>
        </div>
      )}
      <p className="area-notice" role="status">
        {notice}
      </p>
      {empty ? null : (
        <ul className="model-note-list">
          {notes.map((note) => {
            const about = `the ${note.modelName} note for ${noteDate(note.date)}`;
            return (
              <li key={note.id}>
                <p className="model-note-head">
                  <time dateTime={note.date}>{noteDate(note.date)}</time>{" "}
                  <strong>{note.modelName}</strong>
                </p>
                <p className="model-note-text">{note.text}</p>
                {asking === note.id ? (
                  <div
                    className="area-confirm"
                    role="group"
                    aria-label={`Delete ${about}?`}
                    onKeyDown={(event: KeyboardEvent) => {
                      if (event.key !== "Escape" || busy) return;
                      event.preventDefault();
                      setAsking(null);
                      focusOn(deleteId(note.id));
                    }}
                  >
                    <p>Delete this note? This can&apos;t be undone.</p>
                    <div className="area-actions">
                      <button type="button" disabled={busy} onClick={() => removeNote(note.id)}>
                        {busy ? "Deleting…" : "Delete"}
                        <span className="visually-hidden"> {about}</span>
                      </button>
                      <button
                        type="button"
                        id={cancelId(note.id)}
                        className="button-quiet"
                        disabled={busy}
                        onClick={() => {
                          setAsking(null);
                          focusOn(deleteId(note.id));
                        }}
                      >
                        Cancel<span className="visually-hidden"> deleting {about}</span>
                      </button>
                    </div>
                  </div>
                ) : (
                  <button
                    type="button"
                    id={deleteId(note.id)}
                    className="button-quiet"
                    disabled={busy}
                    onClick={() => {
                      setNotice("");
                      setAsking(note.id);
                      focusOn(cancelId(note.id));
                    }}
                  >
                    Delete<span className="visually-hidden"> {about}</span>
                  </button>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </ModelNotesFrame>
  );
}

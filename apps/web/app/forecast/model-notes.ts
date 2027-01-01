// Domain for a saved area's notes on the weather models (MEDI-429): what the API's
// /areas/{id}/model-notes routes answer, what a save or a delete came to, and the words the page shows
// (docs/features/model-notes.md). Pure functions only: no React, no fetch, no clock. The API checks every
// note again and is the judge.
import { tooManyRequestsText, type RateLimited } from "../../lib/rate-limit";
import { knownZone } from "./time-text";

/** The longest note the API takes, in characters, once trimmed. */
export const NOTE_MAX = 500;
/** The most notes an area can have. */
export const NOTES_MAX = 100;

export interface ModelNote {
  id: string;
  /** The API's model id, such as "EcmwIfs". */
  model: string;
  /** "ECMWF". */
  modelName: string;
  /** The day it is about, where the area is: "2026-12-29". */
  date: string;
  /** Plain text, as the person typed it. */
  text: string;
}

export interface ModelNotes {
  /** Newest date first. */
  notes: ModelNote[];
  /** The models a new note can be about, in the forecast's order. */
  models: { id: string; name: string }[];
  /** The area's. */
  timeZone: string;
}

export type ModelNotesResult = { ok: true; notes: ModelNotes } | { ok: false } | RateLimited;

/** What the add form holds. */
export interface NoteDraft {
  model: string;
  date: string;
  text: string;
}

/** Why the API refused a note. */
export const NOTE_REFUSALS = [
  "invalid_text",
  "invalid_model",
  "invalid_date",
  "future_date",
  "note_limit",
  "not_found",
] as const;
export type NoteRefusal = (typeof NOTE_REFUSALS)[number];

// "unavailable": no clear answer, so the API may or may not have done it.
export type AddNoteResult =
  { ok: true; note: ModelNote } | { ok: false; failure: NoteRefusal | "unavailable" } | RateLimited;
export type DeleteNoteResult =
  { ok: true } | { ok: false; failure: "not_found" | "unavailable" } | RateLimited;

/** Port: where the notes are. lib/medi-api-client.ts is the adapter. */
export interface ModelNotesSource {
  getModelNotes(areaId: string): Promise<ModelNotesResult>;
  addModelNote(areaId: string, draft: NoteDraft): Promise<AddNoteResult>;
  deleteModelNote(areaId: string, noteId: string): Promise<DeleteNoteResult>;
}

export type NoteField = keyof NoteDraft;

/** Why a note wasn't saved, and the field to mend, or null when it is none of them. */
export interface NoteProblem {
  message: string;
  field: NoteField | null;
}

export const NOTE_PROBLEMS: Record<NoteRefusal, NoteProblem> = {
  invalid_text: { field: "text", message: `Write a note of 1 to ${NOTE_MAX} characters.` },
  invalid_model: { field: "model", message: "Choose the model the note is about." },
  invalid_date: { field: "date", message: "Enter the day the note is about." },
  future_date: { field: "date", message: "The date can't be after today at this area." },
  note_limit: {
    field: null,
    message: `This area has ${NOTES_MAX} notes, the most it can hold. Delete one to add another.`,
  },
  not_found: { field: null, message: "This area was deleted, so the note wasn't saved." },
};

/** Characters as the API counts them, so an emoji is one and not two. */
export const noteLength = (text: string) => [...text.trim()].length;

/** What is wrong with a note before it is sent, or null. `today` is the area's. */
export function noteProblem({ model, date, text }: NoteDraft, today: string): NoteProblem | null {
  if (date === "") return NOTE_PROBLEMS.invalid_date;
  if (date > today) return NOTE_PROBLEMS.future_date;
  if (model === "") return NOTE_PROBLEMS.invalid_model;
  const length = noteLength(text);
  return length === 0 || length > NOTE_MAX ? NOTE_PROBLEMS.invalid_text : null;
}

export type AddNoteOutcome =
  { status: "saved"; note: ModelNote } | ({ status: "failed" } & NoteProblem);
export type DeleteNoteOutcome = { status: "deleted" } | { status: "failed"; message: string };

const failed = (message: string) => ({ status: "failed", field: null, message }) as const;

/** When no answer came back at all. */
export const NOTE_UNCONFIRMED = {
  add: failed("Medi couldn't confirm that the note was saved. Try again in a few minutes."),
  delete: failed("Medi couldn't confirm that the note was deleted. Try again in a few minutes."),
};

/** When the session has ended. The page stays, because leaving for sign-in would lose the typed text. */
export const NOTE_SIGNED_OUT = {
  add: failed(
    "You're signed out, so the note wasn't saved. Sign in again in another tab, then press Save.",
  ),
  delete: failed(
    "You're signed out, so the note wasn't deleted. Reload the page to sign in again.",
  ),
};

/**
 * Saves a note. When no clear answer came, it reads the notes again: one with the same words says that
 * the save worked, so the person doesn't save it twice.
 */
export async function saveNote(
  areaId: string,
  draft: NoteDraft,
  source: ModelNotesSource,
): Promise<AddNoteOutcome> {
  const result = await source.addModelNote(areaId, draft);
  if (result.ok) return { status: "saved", note: result.note };
  if (result.failure === "rate_limited") {
    return failed(`That didn't save. ${tooManyRequestsText(result.retryAfterSeconds)}`);
  }
  if (result.failure !== "unavailable") {
    return { status: "failed", ...NOTE_PROBLEMS[result.failure] };
  }
  const now = await source.getModelNotes(areaId);
  if (!now.ok) return NOTE_UNCONFIRMED.add;
  const note = now.notes.notes.find(
    ({ model, date, text }) =>
      model === draft.model && date === draft.date && text === draft.text.trim(),
  );
  return note
    ? { status: "saved", note }
    : failed("The note didn't save. Try again in a few minutes.");
}

/** Deletes a note. One that is already gone counts as deleted. */
export async function deleteNote(
  areaId: string,
  noteId: string,
  source: ModelNotesSource,
): Promise<DeleteNoteOutcome> {
  const result = await source.deleteModelNote(areaId, noteId);
  if (result.ok || result.failure === "not_found") return { status: "deleted" };
  return result.failure === "rate_limited"
    ? failed(`That wasn't deleted. ${tooManyRequestsText(result.retryAfterSeconds)}`)
    : NOTE_UNCONFIRMED.delete;
}

/** The list with a note just saved: newest date first, and on one date the newest written first. */
export function withNote(notes: readonly ModelNote[], note: ModelNote): ModelNote[] {
  const others = notes.filter(({ id }) => id !== note.id);
  const at = others.findIndex(({ date }) => date <= note.date);
  return others.toSpliced(at < 0 ? others.length : at, 0, note);
}

/** The day it is in a time zone, "2026-12-29". */
export function dayIn(zone: string, now: Date): string {
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone: knownZone(zone),
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).formatToParts(now);
  const of = (type: string) => parts.find((part) => part.type === type)!.value;
  return `${of("year")}-${of("month")}-${of("day")}`;
}

/** "Tue, Dec 29, 2026". The date has no time, so it is read and written in UTC. */
export function noteDate(date: string): string {
  return new Intl.DateTimeFormat("en-US", {
    weekday: "short",
    month: "short",
    day: "numeric",
    year: "numeric",
    timeZone: "UTC",
  }).format(new Date(`${date}T00:00:00Z`));
}

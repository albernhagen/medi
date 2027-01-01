"use server";
// Entry point: the saves and deletes of a saved area's notes on the models (MEDI-429). They run on the
// Next.js server, which passes the session's token to the API; the browser never calls the API
// (ADR-0032). Every value comes from the browser, so its type is checked here and its content by the API.
// Nothing is revalidated: the page shows what the answer says, and loading every part of the view again
// could fail and take the list away.
import { onNotes } from "./load";
import {
  deleteNote,
  NOTE_SIGNED_OUT,
  NOTE_UNCONFIRMED,
  saveNote,
  type AddNoteOutcome,
  type DeleteNoteOutcome,
  type NoteDraft,
} from "./model-notes";

export async function addModelNoteAction(
  areaId: string,
  { model, date, text }: NoteDraft,
): Promise<AddNoteOutcome> {
  if ([areaId, model, date, text].some((value) => typeof value !== "string")) {
    return NOTE_UNCONFIRMED.add;
  }
  return onNotes((api) => saveNote(areaId, { model, date, text }, api), NOTE_SIGNED_OUT.add);
}

export async function deleteModelNoteAction(
  areaId: string,
  noteId: string,
): Promise<DeleteNoteOutcome> {
  if (typeof areaId !== "string" || typeof noteId !== "string") return NOTE_UNCONFIRMED.delete;
  return onNotes((api) => deleteNote(areaId, noteId, api), NOTE_SIGNED_OUT.delete);
}

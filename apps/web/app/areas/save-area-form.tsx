"use client";
// "Save this area" on the forecast page: a press opens the add-place sheet (MEDI-349). It posts a
// form, so without JavaScript it still saves the point in one step, named after its place
// (MEDI-311); the messages below are that save's. While the API saves, the button says so and
// can't be pressed again, so one press saves one area. A failed save says why and keeps the button.
// Once saved, it links to the Areas page.
// When no clear answer came back the area may be saved, so the button goes and the Areas page link
// takes its place: a second press could save the same point twice.
// On a phone the button is in a bar fixed to the foot of the screen instead (MEDI-666): the same
// form's submit button, so both do the same thing. globals.css shows one of the two.
import { useActionState, useState, type FormEvent } from "react";
import { DASHBOARD_PATH } from "../sign-in/session";
import type { SharedPlace } from "./add-place";
import { AddPlaceSheet } from "./add-place-sheet";
import { CREATE_MESSAGES, SAVE_IDLE, type SaveAreaState } from "./areas";

type Action = (state: SaveAreaState, form: FormData) => Promise<SaveAreaState>;

/** The point as the form posts it, and the place name the area gets. */
export type SaveAreaFields = { name: string; latitude: string; longitude: string };

/**
 * For each Save button: the form's `onSubmit`, which opens the add-place sheet in place of posting,
 * and the sheet to put after the form. `picked` and `official` are the sheet's (see AddPlaceSheet).
 */
export function useAddPlaceSheet(fields: SaveAreaFields, picked = false, official?: SharedPlace) {
  const [open, setOpen] = useState(false);
  return {
    onSubmit: (event: FormEvent) => {
      event.preventDefault();
      setOpen(true);
    },
    sheet: open ? (
      <AddPlaceSheet
        fields={fields}
        picked={picked}
        official={official}
        onClose={() => setOpen(false)}
      />
    ) : null,
  };
}

export function SaveAreaFormView({
  state,
  action,
  pending,
  fields,
  onSubmit,
}: {
  state: SaveAreaState;
  action: string | ((form: FormData) => void);
  pending: boolean;
  fields: SaveAreaFields;
  onSubmit?: (event: FormEvent) => void;
}) {
  const saved = state.status === "saved";
  const unconfirmed = state.status === "unconfirmed";
  const button = (
    <button type="submit" disabled={pending}>
      {pending ? "Saving…" : "Save this area"}
    </button>
  );
  return (
    <form
      action={action}
      onSubmit={onSubmit}
      className="save-area"
      aria-busy={pending || undefined}
    >
      <input type="hidden" name="name" value={fields.name} />
      <input type="hidden" name="latitude" value={fields.latitude} />
      <input type="hidden" name="longitude" value={fields.longitude} />
      {saved || unconfirmed ? null : (
        <>
          {button}
          <div className="save-bar">
            {button}
            <p>Adds it to Areas and the morning email.</p>
          </div>
        </>
      )}
      {state.status === "failed" && !pending ? (
        <p className="error" role="alert">
          {state.message}
        </p>
      ) : null}
      {unconfirmed && !pending ? (
        <p className="error" role="alert">
          {CREATE_MESSAGES.unavailable} <a href={DASHBOARD_PATH}>Open your Areas page</a>.
        </p>
      ) : null}
      <p className="quiet" role="status">
        {pending ? "Saving. A new point can take a few seconds." : null}
        {saved && !pending ? (
          <>
            Saved as {state.name}. It is on your <a href={DASHBOARD_PATH}>Areas page</a>. Rename or
            delete it from its forecast.
          </>
        ) : null}
      </p>
    </form>
  );
}

export function SaveAreaForm({
  action,
  fields,
  picked = false,
}: {
  action: Action;
  fields: SaveAreaFields;
  picked?: boolean;
}) {
  const [state, formAction, pending] = useActionState(action, SAVE_IDLE);
  const { onSubmit, sheet } = useAddPlaceSheet(fields, picked);
  return (
    <>
      <SaveAreaFormView
        state={state}
        action={formAction}
        pending={pending}
        fields={fields}
        onSubmit={onSubmit}
      />
      {sheet}
    </>
  );
}

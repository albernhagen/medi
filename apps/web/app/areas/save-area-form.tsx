"use client";
// "Save this area" on the forecast page (MEDI-311): one button that saves the point, named after
// its place, through a server action. It posts a form, so it also works without JavaScript. While
// the API saves, the button says so and can't be pressed again, so one press saves one area. A
// failed save says why and keeps the button. Once saved, it links to the Areas page.
// When no clear answer came back the area may be saved, so the button goes and the Areas page link
// takes its place: a second press could save the same point twice.
import { useActionState } from "react";
import { DASHBOARD_PATH } from "../sign-in/session";
import { CREATE_MESSAGES, SAVE_IDLE, type SaveAreaState } from "./areas";

type Action = (state: SaveAreaState, form: FormData) => Promise<SaveAreaState>;

/** The point as the form posts it, and the place name the area gets. */
export type SaveAreaFields = { name: string; latitude: string; longitude: string };

export function SaveAreaFormView({
  state,
  action,
  pending,
  fields,
}: {
  state: SaveAreaState;
  action: string | ((form: FormData) => void);
  pending: boolean;
  fields: SaveAreaFields;
}) {
  const saved = state.status === "saved";
  const unconfirmed = state.status === "unconfirmed";
  return (
    <form action={action} className="save-area" aria-busy={pending || undefined}>
      <input type="hidden" name="name" value={fields.name} />
      <input type="hidden" name="latitude" value={fields.latitude} />
      <input type="hidden" name="longitude" value={fields.longitude} />
      {saved || unconfirmed ? null : (
        <button type="submit" disabled={pending}>
          {pending ? "Saving…" : "Save this area"}
        </button>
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

export function SaveAreaForm({ action, fields }: { action: Action; fields: SaveAreaFields }) {
  const [state, formAction, pending] = useActionState(action, SAVE_IDLE);
  return <SaveAreaFormView state={state} action={formAction} pending={pending} fields={fields} />;
}

"use client";
// The Save button of a map's card and of a place list's row. It is apart from zone-map.tsx so a page that
// lists places without a map loads no map code (MEDI-811).
import { useActionState } from "react";
import type { SharedPlace } from "./add-place";
import { CREATE_MESSAGES, SAVE_IDLE, type SaveAreaState } from "./areas";
import { useAddPlaceSheet, type SaveAreaFields } from "./save-area-form";

export type SaveAction = (state: SaveAreaState, form: FormData) => Promise<SaveAreaState>;

/**
 * A press opens the add-place sheet (MEDI-349). Without JavaScript, the place list's button posts
 * its form, which saves the place in one step, named after it.
 */
export function SaveButton({
  action,
  fields,
  picked = false,
  official,
  about,
  savedText = (name) => `Saved as ${name}.`,
}: {
  action: SaveAction;
  fields: SaveAreaFields;
  /** The user picked the place by this name (see AddPlaceSheet). */
  picked?: boolean;
  /** The official place itself, when the button is for one (see AddPlaceSheet). */
  official?: SharedPlace | undefined;
  /** What a screen reader hears for the button, where "Save" alone doesn't say what. */
  about?: string;
  savedText?: (name: string) => string;
}) {
  const [state, formAction, pending] = useActionState(action, SAVE_IDLE);
  const { onSubmit, sheet } = useAddPlaceSheet(fields, picked, official);
  const done = state.status === "saved" || state.status === "unconfirmed";
  return (
    <>
      <form
        action={formAction}
        onSubmit={onSubmit}
        className="map-save"
        aria-busy={pending || undefined}
      >
        {Object.entries(fields).map(([name, value]) => (
          <input key={name} type="hidden" name={name} value={value} />
        ))}
        {done ? null : (
          <button type="submit" disabled={pending} aria-label={pending ? undefined : about}>
            {pending ? "Saving…" : "Save"}
          </button>
        )}
        <p className="quiet" role="status">
          {state.status === "saved" && !pending ? savedText(state.name) : null}
        </p>
        {state.status === "failed" && !pending ? (
          <p className="error" role="alert">
            {state.message}
          </p>
        ) : null}
        {state.status === "unconfirmed" && !pending ? (
          <p className="error" role="alert">
            {CREATE_MESSAGES.unavailable}
          </p>
        ) : null}
      </form>
      {sheet}
    </>
  );
}

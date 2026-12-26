"use client";
// The add form (MEDI-97): a name and one point. It posts to a server action, so it also works
// without JavaScript. While the API saves, the button says so and can't be pressed again: the
// first lookup of a point can take several seconds.
import { useActionState } from "react";
import { initialAddState, NAME_MAX, type AddAreaState, type AreaInput } from "./areas";

type Action = (state: AddAreaState, form: FormData) => Promise<AddAreaState>;

export function AddAreaFormView({
  state,
  action,
  pending,
  focusName = false,
}: {
  state: AddAreaState;
  action: string | ((form: FormData) => void);
  pending: boolean;
  /** Put the cursor in the name field, when "Save this area" filled the point in. */
  focusName?: boolean;
}) {
  const { input, errors } = state;
  const described = (...ids: (string | false | undefined)[]) =>
    ids.filter(Boolean).join(" ") || undefined;
  const pointError = errors.point ? "area-point-error" : undefined;
  return (
    <form action={action} className="lookup add-area" noValidate aria-busy={pending || undefined}>
      <div className="field add-area-name">
        <label htmlFor="area-name">Name</label>
        <input
          id="area-name"
          name="name"
          autoComplete="off"
          placeholder="Mesa Lakes"
          maxLength={NAME_MAX}
          defaultValue={input.name}
          autoFocus={focusName}
          aria-invalid={errors.name ? true : undefined}
          aria-describedby={errors.name ? "area-name-error" : undefined}
        />
        {errors.name && (
          <p id="area-name-error" className="error">
            {errors.name}
          </p>
        )}
      </div>
      <div className="field">
        <label htmlFor="area-latitude">Latitude</label>
        <input
          id="area-latitude"
          name="latitude"
          inputMode="decimal"
          autoComplete="off"
          placeholder="39.115"
          defaultValue={input.latitude}
          aria-invalid={errors.latitude || errors.point ? true : undefined}
          aria-describedby={described(errors.latitude && "area-latitude-error", pointError)}
        />
        {errors.latitude && (
          <p id="area-latitude-error" className="error">
            {errors.latitude}
          </p>
        )}
      </div>
      <div className="field">
        <label htmlFor="area-longitude">Longitude</label>
        <input
          id="area-longitude"
          name="longitude"
          inputMode="decimal"
          autoComplete="off"
          placeholder="-107.658"
          defaultValue={input.longitude}
          aria-invalid={errors.longitude || errors.point ? true : undefined}
          aria-describedby={described(errors.longitude && "area-longitude-error", pointError)}
        />
        {errors.longitude && (
          <p id="area-longitude-error" className="error">
            {errors.longitude}
          </p>
        )}
      </div>
      {errors.point && (
        <p id="area-point-error" className="error add-area-wide">
          {errors.point}
        </p>
      )}
      {state.message && (
        <p className="error add-area-wide" role="alert">
          {state.message}
        </p>
      )}
      <div className="add-area-wide add-area-submit">
        <button type="submit" disabled={pending}>
          {pending ? "Saving…" : "Add area"}
        </button>
        <p className="muted" role="status">
          {pending
            ? "Saving. A new point can take a few seconds."
            : state.saved
              ? `Saved ${state.saved}.`
              : ""}
        </p>
      </div>
    </form>
  );
}

export function AddAreaForm({ action, prefill }: { action: Action; prefill: AreaInput }) {
  const [state, formAction, pending] = useActionState(action, initialAddState(prefill));
  return (
    <AddAreaFormView
      state={state}
      action={formAction}
      pending={pending}
      focusName={Boolean(prefill.latitude || prefill.longitude) && !state.saved}
    />
  );
}

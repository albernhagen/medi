"use client";

import { useActionState } from "react";
import type { LookupState } from "../lib/location-lookup";
import { lookUpLocationAction } from "./actions";
import { LookupResult } from "./lookup-result";

export const INITIAL_STATE: LookupState = {
  status: "idle",
  input: { latitude: "", longitude: "" },
};

export function LocationForm() {
  const [state, formAction, pending] = useActionState(lookUpLocationAction, INITIAL_STATE);
  return <LocationFormView state={state} formAction={formAction} pending={pending} />;
}

// The form and its result for one state; split out so tests can render each state.
export function LocationFormView({
  state,
  formAction,
  pending,
}: {
  state: LookupState;
  formAction: (formData: FormData) => void;
  pending: boolean;
}) {
  const errors = state.status === "invalid" ? state.errors : {};

  return (
    <>
      <form action={formAction} className="lookup" noValidate>
        <div className="field">
          <label htmlFor="latitude">Latitude</label>
          <input
            id="latitude"
            name="latitude"
            inputMode="decimal"
            autoComplete="off"
            placeholder="39.115"
            defaultValue={state.input.latitude}
            aria-invalid={errors.latitude ? true : undefined}
            aria-describedby={errors.latitude ? "latitude-error" : undefined}
          />
          {errors.latitude && (
            <p id="latitude-error" className="error">
              {errors.latitude}
            </p>
          )}
        </div>
        <div className="field">
          <label htmlFor="longitude">Longitude</label>
          <input
            id="longitude"
            name="longitude"
            inputMode="decimal"
            autoComplete="off"
            placeholder="-107.658"
            defaultValue={state.input.longitude}
            aria-invalid={errors.longitude ? true : undefined}
            aria-describedby={errors.longitude ? "longitude-error" : undefined}
          />
          {errors.longitude && (
            <p id="longitude-error" className="error">
              {errors.longitude}
            </p>
          )}
        </div>
        <button type="submit" disabled={pending}>
          Look up
        </button>
      </form>
      <div aria-live="polite">
        <LookupResult state={state} pending={pending} />
      </div>
    </>
  );
}

"use client";
// The footer's Inches and Metric switch (MEDI-901), drawn like the theme switch beside it. A press
// shows at once, is saved to the account through a server action, and brings the page back in the new
// units. When it doesn't save, the switch goes back to what is saved and says so.
import { unstable_rethrow } from "next/navigation";
import { useEffect, useOptimistic, useState, useTransition } from "react";
import { onPageUnits } from "../../components/account-units";
import type { UnitSystem } from "../../lib/units";
import { formIsOpen, useFormIsOpen } from "../reload/open-forms";
import { UNITS_UNCONFIRMED, type UnitsOutcome } from "./units-choice";

const OPTIONS: readonly { units: UnitSystem; label: string }[] = [
  { units: "imperial", label: "Inches" },
  { units: "metric", label: "Metric" },
];

/** As Refresh says it (reload/data-age.tsx): loading the page again could take a half-filled form away. */
const FORM_OPEN = "Save or cancel the open form first.";

export function UnitsSwitch({
  units,
  save,
}: {
  /**
   * What the account reads Medi in when the layout is drawn. A promise, so the layout doesn't wait for it:
   * neither button is pressed until it is here. It never rejects.
   */
  units: Promise<UnitSystem>;
  save: (units: UnitSystem) => Promise<UnitsOutcome>;
}) {
  const [saved, setSaved] = useState<UnitSystem | null>(null);
  const [shown, setShown] = useOptimistic(saved);
  const [saving, startSaving] = useTransition();
  const [error, setError] = useState<string | null>(null);
  const formOpen = useFormIsOpen();
  // Once the form is gone the line is too, and a form opened later doesn't bring it back.
  if (error === FORM_OPEN && !formOpen) setError(null);

  // The layout, and `units` with it, isn't drawn again on the way to another page. Each page that
  // writes in the account's units says which, so another tab's or device's choice reaches the switch.
  useEffect(() => onPageUnits(setSaved), []);

  useEffect(() => {
    let current = true;
    void units.then((read) => {
      if (current) setSaved(read);
    });
    return () => {
      current = false;
    };
  }, [units]);

  function choose(next: UnitSystem) {
    if (saving || next === shown) return;
    if (formIsOpen()) return setError(FORM_OPEN);
    setError(null);
    startSaving(async () => {
      setShown(next);
      let outcome: UnitsOutcome;
      try {
        outcome = await save(next);
      } catch (failure) {
        // Going to sign in arrives as an error Next.js handles; any other is an answer that never came.
        unstable_rethrow(failure);
        outcome = UNITS_UNCONFIRMED;
      }
      // In a transition of its own after the wait, so it shows together with the page's new numbers.
      startSaving(() => {
        if (outcome.saved) setSaved(next);
        else setError(outcome.message);
      });
    });
  }

  return (
    <>
      <div className="theme-switch" role="group" aria-label="Units" aria-busy={saving || undefined}>
        {OPTIONS.map((option) => (
          // aria-disabled, not disabled, so a keyboard press doesn't lose its place.
          <button
            key={option.units}
            type="button"
            aria-pressed={shown === option.units}
            aria-disabled={saving || undefined}
            onClick={() => choose(option.units)}
          >
            {option.label}
          </button>
        ))}
      </div>
      {error ? (
        <p className="foot-error" role="alert">
          {error}
        </p>
      ) : null}
    </>
  );
}

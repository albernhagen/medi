"use client";

// The elevation switch (MEDI-653, replacing the header's links of MEDI-350): one button per elevation,
// highest first, that moves every chart, Right now and the day cards. Charts has it in the pinned
// strip over the charts; every other view has it in the header. With one elevation nothing
// shows.
import { useId } from "react";
import { Measure } from "../../components/measure";
import "./by-elevation.css";
import { useElevationChoice } from "./elevation-choice";

export function ElevationSwitch({ label }: { label: string }) {
  const choice = useElevationChoice();
  const id = useId();
  if (!choice) return null;
  return (
    <div className="elevation-switch" role="group" aria-labelledby={id}>
      <span id={id} className="elevation-switch-label">
        {label}
      </span>
      <div className="elevation-switch-buttons">
        {choice.options.map(({ feet, text }) => (
          <button
            key={feet}
            type="button"
            aria-pressed={feet === choice.shown}
            onClick={() => choice.choose(feet)}
          >
            <Measure text={text} />
          </button>
        ))}
      </div>
    </div>
  );
}

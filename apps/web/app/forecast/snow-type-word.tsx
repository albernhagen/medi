"use client";

// The word for what kind of snow falls, and the numbers behind it on demand (MEDI-426;
// docs/features/forecast-water-and-snow-math.md). The words come from snow-math.ts; this only shows
// the line. Pressing works on phones, where there is no hover.
import { useEffect, useId, useRef, useState } from "react";
import { spokenLengths } from "../../lib/units";
import type { SnowType } from "./snow-math";

/**
 * "hover": open while the pointer is over the word or the line. "held": pressed or focused, so it
 * stays until focus leaves, a press elsewhere or Escape.
 */
type Shown = "no" | "hover" | "held";

export function SnowTypeWord({
  type,
  labelled = false,
}: {
  type: SnowType;
  /** Writes "Snow type:" before the word, where no snow number sits right above it. */
  labelled?: boolean;
}) {
  const line = useId();
  const box = useRef<HTMLSpanElement>(null);
  const [shown, setShown] = useState<Shown>("no");
  const open = shown !== "no";
  useEffect(() => {
    if (!open) return;
    const close = () => setShown("no");
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key !== "Escape") return;
      // The key is used, so it doesn't also release the charts' pinned time.
      e.preventDefault();
      close();
    };
    // A press outside: a phone's browser may never have focused the word, so blur isn't enough.
    const onPress = (e: PointerEvent) => {
      if (!box.current?.contains(e.target as Node)) close();
    };
    document.addEventListener("keydown", onKey);
    document.addEventListener("pointerdown", onPress);
    return () => {
      document.removeEventListener("keydown", onKey);
      document.removeEventListener("pointerdown", onPress);
    };
  }, [open]);
  return (
    <span
      ref={box}
      className="snow-type"
      onPointerEnter={() => setShown((s) => (s === "no" ? "hover" : s))}
      onPointerLeave={() => setShown((s) => (s === "hover" ? "no" : s))}
    >
      {labelled ? "Snow type: " : null}
      <button
        type="button"
        className="snow-type-word"
        aria-describedby={line}
        onClick={() => setShown("held")}
        onFocus={() => setShown("held")}
        onBlur={() => setShown("no")}
      >
        {labelled ? null : <span className="visually-hidden">Snow type: </span>}
        {type.word}
      </button>
      {/* The button's description, there whether or not the line shows, with the units in words. */}
      <span id={line} hidden>
        {spokenLengths(type.line)}
      </span>
      {open ? (
        <span className="snow-type-line" aria-hidden="true">
          {type.line}
        </span>
      ) : null}
    </span>
  );
}

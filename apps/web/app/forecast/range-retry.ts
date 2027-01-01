"use client";
// "Try again" for the likely range (MEDI-654): each press asks for it once, and presses while one is
// running are ignored. Nothing asks again by itself. The answer stands in for the page's own until the
// page's data is loaded again or moves to another elevation.
import { useRef, useState } from "react";
import type { ProbabilityPanel, ProbabilityResult } from "./probabilities";

const LOADING: ProbabilityPanel = { status: "loading" };

/** What the field needs to draw the button: whether a retry is running, and the press. */
export interface RangeRetry {
  running: boolean;
  press: () => void;
}

export function useRangeRetry(
  /** The page's own panel. A retry belongs to it: a new one drops what the retry brought. */
  own: ProbabilityPanel,
  load: (() => Promise<ProbabilityResult | null>) | undefined,
  toPanel: (result: ProbabilityResult | null) => ProbabilityPanel,
): { panel: ProbabilityPanel; retry: RangeRetry | undefined } {
  // `panel` is null while the retry runs.
  const [held, setHeld] = useState<{
    own: ProbabilityPanel;
    panel: ProbabilityPanel | null;
  } | null>(null);
  // A ref, so a second press in the same moment, before React draws the first, is ignored too.
  const runningFor = useRef<ProbabilityPanel | null>(null);
  const attempt = held?.own === own ? held : null;
  if (!load) return { panel: own, retry: undefined };
  const press = () => {
    if (runningFor.current === own) return;
    runningFor.current = own;
    setHeld({ own, panel: null });
    void load()
      .catch(() => null)
      .then((result) => {
        if (runningFor.current === own) runningFor.current = null;
        setHeld((now) => (now?.own === own ? { own, panel: toPanel(result) } : now));
      });
  };
  return {
    panel: attempt ? (attempt.panel ?? LOADING) : own,
    retry: { running: attempt !== null && attempt.panel === null, press },
  };
}

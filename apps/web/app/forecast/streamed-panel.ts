"use client";
// The chance bands' panel once it streams in, for the snow field and the 14-day strip. When the
// page's data is loaded again (MEDI-647) the new panel may come after the new hours. The bands are
// lists with one value an hour, so a panel made for other hours is not shown against the new ones.
import { useEffect, useState } from "react";
import type { ProbabilityPanel } from "./charts";

/**
 * The panel that belongs to `hours`: `start` until the first one is in, and "loading" while the
 * hours have moved on and their panel isn't in yet. With the same hours the last panel stays.
 */
export function useStreamedPanel(
  /** Never rejects: the server turns a failure into a panel that says so. */
  panel: Promise<ProbabilityPanel> | undefined,
  /** The page's hours or days in one string, so that equal ones match. */
  hours: string,
  start: ProbabilityPanel,
): ProbabilityPanel {
  const [held, setHeld] = useState({ hours, panel: start });
  useEffect(() => {
    if (!panel) return;
    let current = true;
    void panel.then((ready) => {
      if (current) setHeld({ hours, panel: ready });
    });
    return () => {
      current = false;
    };
  }, [panel, hours]);
  return !panel || held.hours === hours ? held.panel : { status: "loading" };
}

"use client";
// The glances that have come back so far (MEDI-318), for the Areas table's sort and the map's snow
// labels (MEDI-322). Both read the same promises from the Next.js server, so neither asks for more.
import { useEffect, useState } from "react";
import type { GlanceResult } from "./glance";

/**
 * Each area's glance by area id: a promise while it streams in, or the answer itself on
 * /areas-table, which waits for every one on the server.
 */
export type Glances = Readonly<Record<string, Promise<GlanceResult> | GlanceResult>>;

/** Whether a glance is still a promise, to be read with React's `use`. */
export function isPending(
  glance: Promise<GlanceResult> | GlanceResult,
): glance is Promise<GlanceResult> {
  return "then" in glance;
}

/** The answers so far, by area id. Each arrival renders the caller again. */
export function useLoadedGlances(glances: Glances): Readonly<Record<string, GlanceResult>> {
  const [loaded, setLoaded] = useState<Readonly<Record<string, GlanceResult>>>(() =>
    Object.fromEntries(
      Object.entries(glances).flatMap(([id, glance]) => (isPending(glance) ? [] : [[id, glance]])),
    ),
  );
  useEffect(() => {
    let live = true;
    for (const [id, glance] of Object.entries(glances)) {
      const keep = (result: GlanceResult) => {
        if (live) setLoaded((before) => ({ ...before, [id]: result }));
      };
      if (isPending(glance)) glance.then(keep, () => keep({ ok: false }));
    }
    return () => {
      live = false;
    };
  }, [glances]);
  return loaded;
}

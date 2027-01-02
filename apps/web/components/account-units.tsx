"use client";
// The units the signed-in account reads Medi in (MEDI-899). The page reads them on the server with
// `accountUnits` (app/admin/load.ts) and wraps what follows them in `AccountUnits`; a client component
// inside calls `useUnits` and passes them to the formatter (lib/units.ts). React keeps a context's
// value per render, so two people's requests never mix. Outside `AccountUnits` it is inches.
// `onPageUnits` tells the footer's switch, which is outside every page, what the one on screen is in.
import { createContext, useContext, useEffect, type ReactNode } from "react";
import { UNIT_SYSTEM, type UnitSystem } from "../lib/units";

const Units = createContext<UnitSystem>(UNIT_SYSTEM);

/** Only listeners are shared, never a value, and effects don't run on the server. */
const listeners = new Set<(units: UnitSystem) => void>();

/** Calls `listener` with the units of each page drawn in the browser; returns how to stop. */
export function onPageUnits(listener: (units: UnitSystem) => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function AccountUnits({ units, children }: { units: UnitSystem; children: ReactNode }) {
  useEffect(() => {
    for (const listener of listeners) listener(units);
  }, [units]);
  return <Units.Provider value={units}>{children}</Units.Provider>;
}

export const useUnits = (): UnitSystem => useContext(Units);

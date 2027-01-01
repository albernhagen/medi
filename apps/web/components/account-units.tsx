"use client";
// The units the signed-in account reads Medi in (MEDI-899). The page reads them on the server with
// `accountUnits` (app/admin/load.ts) and wraps what follows them in `AccountUnits`; a client component
// inside calls `useUnits` and passes them to the formatter (lib/units.ts). React keeps a context's
// value per render, so two people's requests never mix. Outside `AccountUnits` it is inches.
import { createContext, useContext, type ReactNode } from "react";
import { UNIT_SYSTEM, type UnitSystem } from "../lib/units";

const Units = createContext<UnitSystem>(UNIT_SYSTEM);

export function AccountUnits({ units, children }: { units: UnitSystem; children: ReactNode }) {
  return <Units.Provider value={units}>{children}</Units.Provider>;
}

export const useUnits = (): UnitSystem => useContext(Units);

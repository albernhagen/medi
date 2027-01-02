"use client";

// The elevation the forecast page shows and the area's default (MEDI-653), shared by the "By
// elevation" table and the switch, which sit in different parts of the page. The server works every
// chart and reading out for the elevation in the address, so choosing one changes the address and the
// new parts take the old ones' place; what the reader set on the charts stays.
import { unstable_rethrow, useRouter } from "next/navigation";
import {
  createContext,
  useContext,
  useOptimistic,
  useState,
  useTransition,
  type ReactNode,
} from "react";
import {
  defaultUnconfirmed,
  ELEVATION_PARAM,
  type DefaultOutcome,
  type ElevationOption,
} from "../areas/elevations";
import { useUnits } from "../../components/account-units";
import type { UnitSystem } from "../../lib/units";
import { forecastHref } from "./area-view";

/** The server action behind "Make default", passed in from the server. */
export type SaveDefault = (id: string, feet: number, units: UnitSystem) => Promise<DefaultOutcome>;

interface ElevationChoice {
  /** The area's elevations, highest first. */
  options: readonly ElevationOption[];
  /** The feet of the one shown, or of the one just chosen while the page loads it. */
  shown: number;
  choose: (feet: number) => void;
  makeDefault: (feet: number) => void;
  /** The feet being saved as the default, or null. */
  saving: number | null;
  /** What came of the last "Make default", for the status line. */
  message: string;
  /** The feet "Make default" put in the address to hold the page still, or null: nobody chose it. */
  held: number | null;
}

const Context = createContext<ElevationChoice | null>(null);

/** The page's address with an elevation in it and everything else kept. */
export function elevationHref(search: string, feet: number): string {
  return forecastHref(search, { [ELEVATION_PARAM]: String(feet) });
}

export function ElevationProvider({
  areaId,
  options,
  shown,
  saveDefault,
  children,
}: {
  /** The saved area's id, or null for a place that isn't saved. */
  areaId: string | null;
  /** None for a place that isn't saved, or with one elevation: then there is nothing to choose. */
  options: readonly ElevationOption[];
  /** The feet of the elevation the server worked the page out for. */
  shown: number;
  saveDefault: SaveDefault;
  children: ReactNode;
}) {
  const router = useRouter();
  const units = useUnits();
  const [, startChoosing] = useTransition();
  const [now, setNow] = useOptimistic(shown);
  const [saving, setSaving] = useState<number | null>(null);
  // The area it is about goes with it, so it never shows on another area's page, and the units it is
  // written in, so it goes when the page changes to others (MEDI-901).
  const [told, setTold] = useState<{ areaId: string; units: UnitSystem; message: string } | null>(
    null,
  );
  const [held, setHeld] = useState<{ areaId: string; feet: number } | null>(null);

  function choose(feet: number) {
    if (feet === now) return;
    setHeld(null);
    startChoosing(() => {
      setNow(feet);
      // Replaced, so Back leaves the page instead of stepping through each elevation looked at.
      router.replace(elevationHref(window.location.search, feet), { scroll: false });
    });
  }

  async function makeDefault(feet: number) {
    if (saving !== null || areaId === null) return;
    setSaving(feet);
    setTold(null);
    // An address that names none of the area's elevations follows the default, so the page would jump
    // to the new one. The one on screen goes in the address first, with no request: only the mark moves.
    const { search, hash } = window.location;
    if (new URLSearchParams(search).get(ELEVATION_PARAM) !== String(now)) {
      window.history.replaceState(null, "", elevationHref(search, now) + hash);
      setHeld({ areaId, feet: now });
    }
    let outcome: DefaultOutcome;
    try {
      outcome = await saveDefault(areaId, feet, units);
    } catch (error) {
      // Going to sign in arrives as an error Next.js handles; any other is an answer that never came.
      unstable_rethrow(error);
      outcome = { saved: false, message: defaultUnconfirmed(feet, units) };
    }
    setSaving(null);
    setTold({ areaId, units, message: outcome.message });
  }

  const choice: ElevationChoice = {
    options,
    shown: now,
    choose,
    makeDefault: (feet) => void makeDefault(feet),
    saving,
    message: told?.areaId === areaId && told.units === units ? told.message : "",
    held: held?.areaId === areaId ? held.feet : null,
  };
  return <Context.Provider value={options.length > 0 ? choice : null}>{children}</Context.Provider>;
}

/** The page's elevations, or null when there are not two or three to choose from. */
export function useElevationChoice(): ElevationChoice | null {
  return useContext(Context);
}

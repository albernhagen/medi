// The "By elevation" table, streamed in (MEDI-653): the other elevations' forecasts never hold up the
// page. Until they come the table holds its place, with its buttons working.
import { Suspense } from "react";
import type { UnitSystem } from "../../lib/units";
import { byElevation, type ElevationForecast } from "./by-elevation";
import { ByElevation } from "./by-elevation-view";

interface Props {
  /** It rejects only with the redirect to sign-in. */
  forecasts: Promise<ElevationForecast[]>;
  now: Date;
  /** Where the other elevations' numbers come from (elevationNote). */
  note: string;
  /** What the account reads Medi in. */
  units?: UnitSystem;
}

export async function LiveByElevation({ forecasts, now, note, units }: Props) {
  return <ByElevation view={byElevation(await forecasts, now, units)} note={note} />;
}

export function ByElevationSlot(props: Props) {
  const waiting = <ByElevation view={{ rows: [], wind: null }} note={props.note} loading />;
  return (
    <Suspense fallback={waiting}>
      <LiveByElevation {...props} />
    </Suspense>
  );
}

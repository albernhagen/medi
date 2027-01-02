// "Recent reports nearby" in the Avalanche view (MEDI-693, MEDI-764): what was reported to slide within 50 km,
// whether it matches the forecast's problems, and the field reports. Server component: it streams in from its
// own API call, and waits for the avalanche forecast too, for the match, and on a Canadian page for the
// public reports. recent-avalanches-view.tsx draws it.
import { Suspense } from "react";
import type { Coordinates, LookupInput } from "../../lib/coordinates";
import type { UnitSystem } from "../../lib/units";
import { recentAvalanchesAction } from "./actions";
import { AVALANCHE_ORG_URL, type AvalancheResult } from "./avalanche-forecast";
import { MIN_URL, reportsShown, type PublicReportsResult } from "./avalanche-reports";
import {
  ACTIVITY_DAYS,
  forecastProblems,
  recentShown,
  type ActivityResult,
} from "./recent-avalanches";
import { RecentAvalanches, RecentFrame, RecentLoading } from "./recent-avalanches-view";

interface SlotProps {
  result: Promise<ActivityResult | null>;
  avalanche: Promise<AvalancheResult | null>;
  /** A Canadian point's public reports, or null where the page doesn't ask for them. */
  reports: Promise<PublicReportsResult | null> | null;
  /** The address's point, to come back to after a sign-in, and where it is. */
  point: { input: LookupInput; coordinates: Coordinates };
  now: Date;
  zone: string;
  canadian: boolean;
  /** The page's address, for "See on the map". */
  query: string;
  /** What the account reads Medi in. */
  units?: UnitSystem;
}

async function LiveRecentAvalanches(props: SlotProps) {
  const { result, avalanche, reports, point, now, zone, canadian, query, units } = props;
  const [activity, forecast, published] = await Promise.all([result, avalanche, reports]);
  return (
    <RecentAvalanches
      first={recentShown(activity, ACTIVITY_DAYS[0], zone, units)}
      forecast={forecastProblems(forecast, { now, zone })}
      published={published ? reportsShown(published, units) : null}
      load={recentAvalanchesAction.bind(null, point.input, zone, units)}
      failureUrl={canadian ? MIN_URL : AVALANCHE_ORG_URL}
      query={query}
    />
  );
}

/** The block, with a loading line until the API answers. */
export function RecentAvalanchesSlot(props: SlotProps) {
  return (
    <RecentFrame>
      <Suspense fallback={<RecentLoading />}>
        <LiveRecentAvalanches {...props} />
      </Suspense>
    </RecentFrame>
  );
}

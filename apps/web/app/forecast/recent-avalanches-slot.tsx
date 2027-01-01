// "Recent avalanches nearby" in the Avalanche view (MEDI-693): what was reported to slide within 50 km and
// whether it matches the forecast's problems. Server component: it streams in from its own API call, and
// waits for the avalanche forecast too, for the match. recent-avalanches-view.tsx draws it.
import { Suspense } from "react";
import type { Coordinates, LookupInput } from "../../lib/coordinates";
import { recentAvalanchesAction } from "./actions";
import { AVALANCHE_ORG_URL, type AvalancheResult } from "./avalanche-forecast";
import { MIN_URL } from "./avalanche-reports";
import {
  ACTIVITY_DAYS,
  forecastProblems,
  mapHref,
  recentShown,
  type ActivityResult,
} from "./recent-avalanches";
import { RecentAvalanches, RecentFrame, RecentLoading } from "./recent-avalanches-view";

interface SlotProps {
  result: Promise<ActivityResult | null>;
  avalanche: Promise<AvalancheResult | null>;
  /** The address's point, to come back to after a sign-in, and where it is. */
  point: { input: LookupInput; coordinates: Coordinates };
  now: Date;
  zone: string;
  canadian: boolean;
}

async function LiveRecentAvalanches({ result, avalanche, point, now, zone, canadian }: SlotProps) {
  const [activity, forecast] = await Promise.all([result, avalanche]);
  return (
    <RecentAvalanches
      first={recentShown(activity, ACTIVITY_DAYS[0], zone)}
      forecast={forecastProblems(forecast, { now, zone })}
      load={recentAvalanchesAction.bind(null, point.input, zone)}
      failureUrl={canadian ? MIN_URL : AVALANCHE_ORG_URL}
      mapLink={mapHref(point.coordinates)}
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

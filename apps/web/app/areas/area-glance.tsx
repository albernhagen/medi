// The Areas page's one sentence when any area's snow and wind stopped at Open-Meteo's daily limit
// (MEDI-135), rendered on the Next.js server once every glance has come back. It holds up nothing
// else: the comparison table's rows stream in on their own (MEDI-318).
import { Suspense } from "react";
import { DAILY_LIMIT_MESSAGE, reachedDailyLimit, type GlanceResult } from "./glance";

/** The page's one sentence when any area's snow and wind stopped at the daily limit; else nothing. */
export async function DailyLimitNotice({ glances }: { glances: Promise<GlanceResult>[] }) {
  const results = await Promise.all(glances);
  if (!reachedDailyLimit(results)) return null;
  return <p className="glance-limit">{DAILY_LIMIT_MESSAGE}</p>;
}

/** The notice, shown once every area's glance has come back. */
export function StreamedDailyLimitNotice({ glances }: { glances: Promise<GlanceResult>[] }) {
  return (
    <Suspense fallback={null}>
      <DailyLimitNotice glances={glances} />
    </Suspense>
  );
}

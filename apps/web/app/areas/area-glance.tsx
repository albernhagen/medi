// Each area's line of today's snow, wind and avalanche danger (MEDI-135), rendered on the Next.js
// server and streamed into its row on its own, so a slow area doesn't hold up the list. The rows
// are a client component; this markup is passed into them, so the browser never calls the API
// (ADR-0032). The placeholder takes the line's space, so the rows don't jump when it arrives.
import { Suspense } from "react";
import { Measure } from "../../components/measure";
import {
  dangerLine,
  DAILY_LIMIT_MESSAGE,
  GLANCE_FAILED_MESSAGE,
  reachedDailyLimit,
  WARNING_MESSAGE,
  weatherText,
  type GlanceResult,
} from "./glance";

/** The line for one area: snow and wind, then avalanche danger, each on its own line. */
export function GlanceLine({ result }: { result: GlanceResult }) {
  if (!result.ok) {
    return (
      <span className="area-glance">
        <span className="muted">{GLANCE_FAILED_MESSAGE}</span>
      </span>
    );
  }
  const weather = weatherText(result.glance.weather);
  const danger = dangerLine(result.glance.avalanche);
  return (
    <span className="area-glance">
      <span className="glance-weather">{weather === null ? null : <Measure text={weather} />}</span>
      {result.glance.avalanche.warning ? (
        <strong className="glance-warning">{WARNING_MESSAGE}</strong>
      ) : null}
      {danger.level === null ? (
        <span className="glance-danger muted">{danger.lead}</span>
      ) : (
        <span className="glance-danger">
          {danger.lead}:{" "}
          <span className={`glance-swatch danger-swatch-${danger.level}`} aria-hidden="true" />
          <strong>{danger.rating}</strong>
          {danger.tail ? <span className="muted">. {danger.tail}</span> : null}
        </span>
      )}
    </span>
  );
}

/** Stands in for the line while it loads, at its size. */
export function GlancePlaceholder() {
  return (
    <span className="area-glance skeletons" aria-hidden="true">
      <span className="skeleton glance-skeleton" />
      <span className="skeleton glance-skeleton glance-skeleton-short" />
    </span>
  );
}

async function AwaitedGlance({ glance }: { glance: Promise<GlanceResult> }) {
  return <GlanceLine result={await glance} />;
}

/** One area's line, streamed in on its own. */
export function StreamedGlance({ glance }: { glance: Promise<GlanceResult> }) {
  return (
    <Suspense fallback={<GlancePlaceholder />}>
      <AwaitedGlance glance={glance} />
    </Suspense>
  );
}

/** The page's one sentence when any area's snow and wind stopped at the daily limit; else nothing. */
export async function DailyLimitNotice({ glances }: { glances: Promise<GlanceResult>[] }) {
  const results = await Promise.all(glances);
  if (!reachedDailyLimit(results)) return null;
  return <p className="glance-limit">{DAILY_LIMIT_MESSAGE}</p>;
}

/** The notice, shown once every area's line has come back. It holds up nothing else. */
export function StreamedDailyLimitNotice({ glances }: { glances: Promise<GlanceResult>[] }) {
  return (
    <Suspense fallback={null}>
      <DailyLimitNotice glances={glances} />
    </Suspense>
  );
}

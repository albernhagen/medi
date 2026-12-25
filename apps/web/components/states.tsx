import Link from "next/link";

/** The four screen states, each with one fixed look (docs/features/loading-empty-error-states.md). */

export const PREVIEW_STATES = ["loading", "empty", "error", "not-covered"] as const;
export type PreviewState = (typeof PREVIEW_STATES)[number];

/** The state a `?state=` value names, or null when it names none. */
export function parsePreviewState(value: string | null | undefined): PreviewState | null {
  return PREVIEW_STATES.find((state) => state === value) ?? null;
}

function Bar({ size }: { size: "title" | "line" | "short" }) {
  return <span className={`skeleton skeleton-${size}`} />;
}

/** Grey shapes in the places the forecast puts its cards and charts. */
export function LoadingState() {
  return (
    <div className="state-wrap state-loading" role="status" aria-busy="true">
      <span className="visually-hidden">Loading the forecast</span>
      <div aria-hidden="true" className="skeleton-page">
        <div className="skeleton-head">
          <Bar size="title" />
          <Bar size="line" />
          <Bar size="short" />
        </div>
        <div className="skeleton-cards">
          <span className="skeleton skeleton-card" />
          <span className="skeleton skeleton-card" />
        </div>
        <div className="skeleton-field">
          <span className="skeleton skeleton-chart" />
          <span className="skeleton skeleton-chart" />
          <span className="skeleton skeleton-chart" />
        </div>
      </div>
    </div>
  );
}

export function EmptyState() {
  return (
    <section className="state-message" aria-labelledby="state-empty-heading">
      <h2 id="state-empty-heading">No saved areas yet</h2>
      <p>
        An area is a place you want a forecast for. To add one, enter its latitude and longitude on
        the <Link href="/">home page</Link>, then save it. Its forecast will show here.
      </p>
    </section>
  );
}

export function ErrorState({ source, url }: { source: string; url: string }) {
  return (
    <section className="state-message state-error" role="alert">
      <h2>{source} could not be loaded</h2>
      <p>
        Medi could not get this from {source}, so that part of the forecast is missing. The rest is
        unaffected. Try again in a few minutes, or{" "}
        <a href={url} rel="noreferrer">
          read the original at {source}
        </a>
        .
      </p>
    </section>
  );
}

/** Information, not a failure: no alert role, no error colour. */
export function NotCoveredState({ source, place }: { source: string; place: string }) {
  return (
    <section className="state-message state-info">
      <p>
        <strong>{source}</strong> does not cover this point ({place}).
      </p>
    </section>
  );
}

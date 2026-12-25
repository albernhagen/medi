/** The four screen states, each with one fixed look (docs/features/loading-empty-error-states.md). */
import type { ReactNode } from "react";

/** Plain shapes where the forecast puts its name, summary, danger block and snow field rows. */
export function LoadingState() {
  return (
    <div role="status">
      <span className="visually-hidden">Loading the forecast</span>
      <div aria-hidden="true" className="skeletons">
        <div className="forecast-wrap forecast-top">
          <div className="skeleton-stack">
            <span className="skeleton skeleton-title" />
            <span className="skeleton skeleton-line" />
            <span className="skeleton skeleton-line skeleton-short" />
          </div>
          <span className="skeleton skeleton-danger" />
        </div>
        <div className="snow-field">
          <div className="forecast-wrap">
            {(["snow", "temperature", "water", "wind"] as const).map((row) => (
              <div key={row} className="field-row">
                <span className="skeleton skeleton-reading" />
                <span className={`skeleton skeleton-${row}`} />
              </div>
            ))}
          </div>
        </div>
      </div>
    </div>
  );
}

/** Nothing to show yet. Without props it is the "no areas" message; a page can name its own. */
export function EmptyState({
  heading = "No areas yet",
  children = (
    <>
      An area is a place you want a forecast for. To add one, look it up by latitude and longitude
      on the <a href="/">home page</a>. Medi can&apos;t save areas yet, so you look it up each time.
    </>
  ),
}: {
  heading?: string;
  children?: ReactNode;
}) {
  return (
    <section className="state-message">
      <h2>{heading}</h2>
      <p>{children}</p>
    </section>
  );
}

/**
 * `source` starts the sentences, such as "The NWS forecast discussion". `reason` replaces "Try
 * again in a few minutes" when the page knows why it failed and when to try again.
 */
export function ErrorState({
  source,
  url,
  reason = "Try again in a few minutes",
}: {
  source: string;
  url: string;
  reason?: string;
}) {
  return (
    <section className="state-message" role="alert">
      <h2>{source} didn&apos;t load</h2>
      <p>
        {reason}, or{" "}
        <a href={url} rel="noreferrer">
          read the original at its source
        </a>
        .
      </p>
    </section>
  );
}

/** Information, not a failure: no heading, no alert role. */
export function NotCoveredState({ source, covers }: { source: string; covers: string }) {
  return (
    <section className="state-message">
      <p>
        {source} doesn&apos;t cover this point. It covers {covers} only.
      </p>
    </section>
  );
}

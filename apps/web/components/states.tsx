/** The four screen states, each with one fixed look (docs/features/loading-empty-error-states.md). */

export const PREVIEW_STATES = ["loading", "empty", "error", "not-covered"] as const;
export type PreviewState = (typeof PREVIEW_STATES)[number];

/** The state a `?state=` value names, or null when it names none. */
export function parsePreviewState(value: string | null | undefined): PreviewState | null {
  return PREVIEW_STATES.find((state) => state === value) ?? null;
}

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

export function EmptyState() {
  return (
    <section className="state-message">
      <h2>No areas yet</h2>
      <p>
        An area is a place you want a forecast for. To add one, look it up by latitude and longitude
        on the <a href="/">home page</a>. Medi can&apos;t save areas yet, so you look it up each
        time.
      </p>
    </section>
  );
}

/** `source` starts the sentences, such as "The NWS forecast discussion". */
export function ErrorState({ source, url }: { source: string; url: string }) {
  return (
    <section className="state-message" role="alert">
      <h2>{source} didn&apos;t load</h2>
      <p>
        Try again in a few minutes, or{" "}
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

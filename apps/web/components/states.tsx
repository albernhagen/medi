/** The four screen states, each with one fixed look (docs/features/loading-empty-error-states.md). */
import type { ReactNode } from "react";
import { tooManyRequestsText } from "../lib/rate-limit";

/**
 * Plain shapes where the forecast puts its summary and danger block ("words"), its snow field rows
 * ("charts"), or both. Hidden from screen readers: what shows them says what is loading.
 */
export function LoadingShapes({ parts = "all" }: { parts?: "all" | "words" | "charts" }) {
  return (
    <div aria-hidden="true" className="skeletons">
      {parts === "charts" ? null : (
        <div className="forecast-wrap forecast-top">
          <div className="skeleton-stack">
            <span className="skeleton skeleton-title" />
            <span className="skeleton skeleton-line" />
            <span className="skeleton skeleton-line skeleton-short" />
          </div>
          <span className="skeleton skeleton-danger" />
        </div>
      )}
      {parts === "words" ? null : (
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
      )}
    </div>
  );
}

/** A whole page that is loading. */
export function LoadingState() {
  return (
    <div role="status">
      <span className="visually-hidden">Loading the forecast</span>
      <LoadingShapes />
    </div>
  );
}

/** Nothing to show yet: each page names its own heading and sentence. */
export function EmptyState({ heading, children }: { heading: string; children: ReactNode }) {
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

/**
 * The API's per-user limit held the data back (MEDI-487). Nothing is broken, so it says so and
 * when to try again instead of that the data didn't load. With a `url`, it links to the original,
 * as the error state does.
 */
export function TooManyRequestsState({
  retryAfterSeconds,
  url,
}: {
  retryAfterSeconds: number | null;
  url?: string;
}) {
  return (
    <section className="state-message" role="alert">
      <h2>Too many requests</h2>
      <p>
        {tooManyRequestsText(retryAfterSeconds)}
        {url ? (
          <>
            {" "}
            Or{" "}
            <a href={url} rel="noreferrer">
              read the original at its source
            </a>
            .
          </>
        ) : null}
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

/**
 * One plain sentence with no heading, for a small space such as the search box's list (MEDI-310).
 * `alert` marks a failure the user should hear at once; otherwise it is information.
 */
export function MessageState({
  children,
  alert = false,
  className,
}: {
  children: ReactNode;
  alert?: boolean;
  className?: string;
}) {
  return (
    <section
      className={className ? `state-message ${className}` : "state-message"}
      role={alert ? "alert" : undefined}
    >
      <p>{children}</p>
    </section>
  );
}

// The NWS forecast discussion, every section word for word (design.md, Forecast discussion).
// The live page streams it in on its own (MEDI-90): the forecast shows while it loads, and a
// failure shows in this section only.
import { Suspense, type ReactNode } from "react";
import { ErrorState } from "../../components/states";
import {
  discussionShown,
  type DiscussionBlock,
  type DiscussionResult,
  type DiscussionSection,
  type ForecastState,
} from "./forecast";
import { buildDiscussionView } from "./view";

export interface DiscussionView {
  /** "GJT". */
  office: string;
  /** "Thu, Feb 19, 1:25 PM MST", in the point's zone. */
  issued: string;
  url: string;
  sections: DiscussionSection[];
}

/**
 * A table keeps its rows and column spacing in its own box, which scrolls sideways when a row is
 * wider than the screen, so the page never does. The box takes keyboard focus so it can be scrolled
 * without a pointer.
 */
function Block({ block, title }: { block: DiscussionBlock; title: string }) {
  switch (block.kind) {
    case "table":
      return (
        <pre className="discussion-table" tabIndex={0} role="region" aria-label={`${title} table`}>
          {block.text}
        </pre>
      );
    case "lines":
      return <p className="discussion-lines">{block.text}</p>;
    case "paragraph":
      return <p>{block.text}</p>;
  }
}

/** The section's frame: its id is what the Discussion navigation item opens. */
export function DiscussionFrame({ children }: { children: ReactNode }) {
  return (
    <section
      id="discussion"
      className="forecast-wrap discussion"
      aria-labelledby="discussion-heading"
    >
      <h2 id="discussion-heading">Forecast discussion</h2>
      {children}
    </section>
  );
}

export function DiscussionText({ discussion }: { discussion: DiscussionView }) {
  return (
    <>
      <p className="note quiet">
        The full text, word for word, from National Weather Service {discussion.office}. Issued{" "}
        {discussion.issued}.{" "}
        <a href={discussion.url} rel="noreferrer">
          Original discussion
        </a>
      </p>
      {discussion.sections.map((section, i) => (
        <div key={i} className="discussion-part">
          <div>
            <h3>{section.title}</h3>
            {section.period ? <p className="note quiet">{section.period}</p> : null}
            {section.issued ? <p className="note quiet">{section.issued}</p> : null}
          </div>
          <div className="full-text">
            {section.blocks.map((block, k) => (
              <Block key={k} block={block} title={section.title} />
            ))}
          </div>
        </div>
      ))}
    </>
  );
}

export function Discussion({ discussion }: { discussion: DiscussionView }) {
  return (
    <DiscussionFrame>
      <DiscussionText discussion={discussion} />
    </DiscussionFrame>
  );
}

/** The NWS page for the point, which links to its office's discussion. */
function nwsPointUrl(state: ForecastState): string {
  if (state.status !== "ready") return "https://www.weather.gov/";
  const { latitude, longitude } = state.forecast.point;
  return `https://forecast.weather.gov/MapClick.php?lat=${latitude}&lon=${longitude}`;
}

/** The section once the API has answered: the text, why it didn't load, or nothing. */
export async function LiveDiscussion({
  state,
  discussion,
}: {
  state: ForecastState;
  discussion: Promise<DiscussionResult | null>;
}) {
  const result = await discussion;
  const shown = discussionShown(state, result);
  if (shown === "none") return null;
  if (!result?.ok) {
    return (
      <DiscussionFrame>
        <ErrorState
          source="The NWS forecast discussion"
          url={nwsPointUrl(state)}
          reason="Medi couldn't get it from the National Weather Service. Try again in a few minutes"
        />
      </DiscussionFrame>
    );
  }
  const zone = state.status === "ready" ? state.forecast.point.timeZone : "UTC";
  return <Discussion discussion={buildDiscussionView(result.discussion, zone)} />;
}

/**
 * The section, streamed in apart from the rest of the page. For a US forecast the section's frame
 * shows at once with a loading line; otherwise nothing shows until the text comes back.
 */
export function DiscussionSlot({
  state,
  discussion,
}: {
  state: ForecastState;
  discussion: Promise<DiscussionResult | null>;
}) {
  const waiting =
    discussionShown(state, { ok: false, failure: "unavailable" }) === "failure" ? (
      <DiscussionFrame>
        <p className="note quiet" role="status">
          Loading the forecast discussion from the National Weather Service.
        </p>
      </DiscussionFrame>
    ) : null;
  return (
    <Suspense fallback={waiting}>
      <LiveDiscussion state={state} discussion={discussion} />
    </Suspense>
  );
}

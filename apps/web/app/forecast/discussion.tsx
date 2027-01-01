// The NWS forecast discussion, every section word for word (design.md, Forecast discussion), under
// "What the weather office says" (MEDI-290). The key messages come first, or the first section when
// there are none; the rest is under "Read the full discussion", a native <details> that starts open,
// since the reader chose this view (MEDI-757). The live page streams it in on its own (MEDI-90): the forecast shows while
// it loads, and a failure shows in this section only.
import { Suspense, type ReactNode } from "react";
import { ErrorState, TooManyRequestsState } from "../../components/states";
import {
  discussionShown,
  type DiscussionBlock,
  type DiscussionResult,
  type DiscussionSection,
  type ForecastState,
} from "./forecast";
import type { Dated } from "./freshness";
import { FreshnessLine } from "./freshness-line";
import { buildDiscussionView } from "./view";

export interface DiscussionView {
  /** "NWS Grand Junction", or "NWS GJT" when the office's name isn't known. */
  office: string;
  /** When the office issued it, in the point's zone. */
  issued: Dated;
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

/**
 * The section's frame: its id is what the Discussion navigation item opens. The office that wrote
 * the discussion is under the heading once the text is here (MEDI-882).
 */
export function DiscussionFrame({ office, children }: { office?: string; children: ReactNode }) {
  return (
    <section id="discussion" className="discussion" aria-labelledby="discussion-heading">
      <hgroup>
        <h2 id="discussion-heading">What the weather office says</h2>
        {office ? <p className="row-heading">{office}</p> : null}
      </hgroup>
      {children}
    </section>
  );
}

/** The section that shows before "Read the full discussion": the key messages, else the first. */
export function leadSection(sections: DiscussionSection[]): number {
  const key = sections.findIndex((s) => s.title.trim().toLowerCase() === "key messages");
  return key === -1 ? 0 : key;
}

function Part({ section }: { section: DiscussionSection }) {
  return (
    <div className="discussion-part">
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
  );
}

export function DiscussionText({ discussion }: { discussion: DiscussionView }) {
  const lead = leadSection(discussion.sections);
  const shown = discussion.sections[lead];
  const rest = discussion.sections.filter((_, i) => i !== lead);
  return (
    <>
      <p className="note quiet">
        The full text, word for word, from the National Weather Service.{" "}
        <FreshnessLine what="Issued" at={discussion.issued} />.{" "}
        <a className="standalone-link" href={discussion.url} rel="noreferrer">
          Original discussion
        </a>
      </p>
      {shown ? <Part section={shown} /> : null}
      {rest.length > 0 ? (
        <details className="read-more" open>
          <summary>Read the full discussion</summary>
          <div className="read-more-body">
            {rest.map((section, i) => (
              <Part key={i} section={section} />
            ))}
          </div>
        </details>
      ) : null}
    </>
  );
}

export function Discussion({ discussion }: { discussion: DiscussionView }) {
  return (
    <DiscussionFrame office={discussion.office}>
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
  if (result && !result.ok && result.failure === "rate_limited") {
    return (
      <DiscussionFrame>
        <TooManyRequestsState
          retryAfterSeconds={result.retryAfterSeconds}
          url={nwsPointUrl(state)}
        />
      </DiscussionFrame>
    );
  }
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

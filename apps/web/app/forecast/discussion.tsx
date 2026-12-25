// The NWS forecast discussion, every section word for word (design.md, Forecast discussion). Not on
// the live page yet: the ticket that loads live discussions puts it back.
import type { DiscussionSection } from "./forecast";

export interface DiscussionView {
  /** "GJT". */
  office: string;
  /** "Thu, Feb 19, 1:25 PM MST", in the point's zone. */
  issued: string;
  url: string;
  sections: DiscussionSection[];
}

export function Discussion({ discussion }: { discussion: DiscussionView }) {
  return (
    <section className="forecast-wrap discussion" aria-labelledby="discussion-heading">
      <h2 id="discussion-heading">Forecast discussion</h2>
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
            {section.paragraphs.map((paragraph, k) => (
              <p key={k}>{paragraph}</p>
            ))}
          </div>
        </div>
      ))}
    </section>
  );
}

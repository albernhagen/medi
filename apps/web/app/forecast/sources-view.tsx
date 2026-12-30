// The Sources section's links (MEDI-425): one line per kind of source, each link to the exact page
// the data came from. Links open in the same tab, like the page's other outside links. A source the
// page didn't use for this point has no line. The streamed lines wait for their own API answer, so a
// slow one never holds up the rest.
import { Fragment, Suspense } from "react";
import type { SourceLink } from "./sources";

/** One line: "Avalanche forecast: <link>; <link>." Nothing when there are no links. */
export function SourceLine({ lead, links }: { lead: string; links: readonly SourceLink[] }) {
  if (links.length === 0) return null;
  return (
    <li>
      {lead}:{" "}
      {/* Two models can share one page (GFS and NBM), so a URL alone isn't a unique key. */}
      {links.map((link, i) => (
        <Fragment key={`${i}:${link.url}`}>
          {i > 0 ? "; " : null}
          <a href={link.url} rel="noreferrer">
            {link.text}
          </a>
        </Fragment>
      ))}
      .
    </li>
  );
}

async function LiveSourceLine({ lead, links }: { lead: string; links: Promise<SourceLink[]> }) {
  // A failed call has no source to credit; it never breaks the section.
  const answer = await links.catch(() => []);
  return <SourceLine lead={lead} links={answer} />;
}

/** A line streamed in once its API answer is in. */
export function SourceLineSlot({ lead, links }: { lead: string; links: Promise<SourceLink[]> }) {
  return (
    <Suspense fallback={null}>
      <LiveSourceLine lead={lead} links={links} />
    </Suspense>
  );
}

/** Outside forecasters whose region holds the point. Nothing when none do. */
export function MoreForecasts({ links }: { links: readonly SourceLink[] }) {
  if (links.length === 0) return null;
  return (
    <section className="more-forecasts" aria-labelledby="more-forecasts-heading">
      <h3 id="more-forecasts-heading">More forecasts</h3>
      <ul className="sources">
        {links.map((link, i) => (
          <li key={`${i}:${link.url}`}>
            <a href={link.url} rel="noreferrer">
              {link.text}
            </a>
          </li>
        ))}
      </ul>
    </section>
  );
}
